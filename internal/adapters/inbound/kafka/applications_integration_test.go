//go:build integration

package kafka_test

// PartnerApplicationApproved against a real broker and real Postgres (ADR
// 0028). The broker is private and does not auto-create topics: the consumer
// starts while partner-onboarding's topic does not exist, which on an
// auto-creating broker would be masked.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"
	"github.com/testcontainers/testcontainers-go"
	tckafka "github.com/testcontainers/testcontainers-go/modules/kafka"

	kafkaconsumer "github.com/claudioed/seller-inbound/internal/adapters/inbound/kafka"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/clock"
	outboundkafka "github.com/claudioed/seller-inbound/internal/adapters/outbound/kafka"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/postgres"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/testing/pgtest"
)

// onboardingDB is a service over a fresh real database and the two ways the
// tests look into it.
type onboardingDB struct {
	svc   *usecases.Service
	count func(query string, args ...any) int
	exec  func(sql string)
}

func newOnboardingDB(t *testing.T) onboardingDB {
	t.Helper()
	pool := pgtest.NewPool(t)
	return onboardingDB{
		svc: usecases.New(usecases.Deps{
			UoW: postgres.NewUnitOfWork(pool), Sellers: postgres.NewSellerRepo(pool),
			Outbox: postgres.NewEventOutbox(postgres.NewOutboxRepo(pool), outboundkafka.NewEncoder()),
			Inbox:  postgres.NewProcessedEventRepo(pool), Clock: clock.System{},
		}, usecases.Config{Logger: testLogger()}),
		count: func(query string, args ...any) int { t.Helper(); return pgtest.Count(t, pool, query, args...) },
		exec:  func(sql string) { t.Helper(); pgtest.Exec(t, pool, sql) },
	}
}

func (d onboardingDB) consumer() *kafkaconsumer.Consumer {
	return &kafkaconsumer.Consumer{Name: "it", Topic: "src", Logger: testLogger(), Handlers: kafkaconsumer.ApplicationHandlers(d.svc, testLogger())}
}

// state counts the three writes of one approval: account, inbox claim, outbox row.
func (d onboardingDB) state(sellerID, eventID string) [3]int {
	return [3]int{
		d.count(`SELECT count(*) FROM sellers WHERE seller_id = $1`, sellerID),
		d.count(`SELECT count(*) FROM processed_events WHERE event_id = $1`, eventID),
		d.count(`SELECT count(*) FROM outbox_events WHERE subject = $1`, sellerID),
	}
}

func approval(eventID, partnerID string) []byte {
	return event(eventID, kafkaconsumer.TypeApplicationApproved, "app-"+partnerID, approvedData(partnerID, "Acme Goods", "SELLER"))
}

// The account, the inbox claim and the outbox row commit together or not at
// all: with the outbox refusing inserts, none of the three is left behind.
func TestApprovalWritesInboxAccountAndOutboxAtomically(t *testing.T) {
	ctx := context.Background()
	d := newOnboardingDB(t)
	c := d.consumer()
	d.exec(`CREATE FUNCTION refuse_outbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'outbox down'; END $$`)
	d.exec(`CREATE TRIGGER refuse_outbox BEFORE INSERT ON outbox_events FOR EACH ROW EXECUTE FUNCTION refuse_outbox()`)
	if err := c.HandleMessage(ctx, approval("e1", "P-1")); err == nil {
		t.Fatal("a failed outbox insert must fail the handling")
	}
	if got := d.state("P-1", "e1"); got != [3]int{} {
		t.Fatalf("account, claim, outbox = %v after a rollback, want none", got)
	}
	d.exec(`DROP TRIGGER refuse_outbox ON outbox_events`)
	for range 2 { // the retry applies it; the redelivery is a no-op
		if err := c.HandleMessage(ctx, approval("e1", "P-1")); err != nil {
			t.Fatal(err)
		}
	}
	if got := d.state("P-1", "e1"); got != [3]int{1, 1, 1} {
		t.Fatalf("account, claim, outbox = %v, want one of each", got)
	}
	// Another approval of the same account: processed, nothing changed.
	if err := c.HandleMessage(ctx, approval("e2", "P-1")); err != nil {
		t.Fatal(err)
	}
	if got := d.state("P-1", "e2"); got != [3]int{1, 1, 1} {
		t.Fatalf("account, claim, outbox = %v, want the claim of e2 and no second account or event", got)
	}
}

// Two events for one new account racing each other: one creates it, the loser
// of the insert re-runs, finds it and is processed too.
func TestConcurrentApprovalsOfOneAccountCreateItOnce(t *testing.T) {
	ctx := context.Background()
	d := newOnboardingDB(t)
	c := d.consumer()
	for round := range 10 {
		partner := fmt.Sprintf("P-%d", round)
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for i := range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- c.HandleMessage(ctx, approval(fmt.Sprintf("%s-%d", partner, i), partner))
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		if n := d.count(`SELECT count(*) FROM sellers WHERE seller_id = $1`, partner); n != 1 {
			t.Fatalf("%d accounts", n)
		}
		if n := d.count(`SELECT count(*) FROM outbox_events WHERE subject = $1`, partner); n != 1 {
			t.Fatalf("%d outbox rows", n)
		}
	}
}

func TestApplicationConsumerPicksUpATopicCreatedAfterStartAndDeadLettersBadData(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	brokers := brokerWithoutAutoCreate(ctx, t)
	d := newOnboardingDB(t)

	c := kafkaconsumer.NewApplicationConsumer(brokers, "seller-inbound-application-itest", d.svc, slog.New(slog.DiscardHandler))
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- c.Run(runCtx) }()
	t.Cleanup(func() {
		stop()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("consumer stopped with %v", err)
			}
		case <-time.After(30 * time.Second):
			t.Error("consumer did not stop")
		}
		_ = c.Close()
	})

	time.Sleep(3 * time.Second) // the topic is missing while the consumer runs
	select {
	case err := <-done:
		t.Fatalf("the consumer returned while its topic was missing: %v", err)
	default:
	}
	dlq := kafkaconsumer.PartnerOnboarding + kafkaconsumer.DLQSuffix
	createOnboardingTopic(t, brokers[0], kafkaconsumer.PartnerOnboarding)
	createOnboardingTopic(t, brokers[0], dlq)

	w := &kafkago.Writer{Addr: kafkago.TCP(brokers...), Topic: kafkaconsumer.PartnerOnboarding, RequiredAcks: kafkago.RequireAll, BatchTimeout: 10 * time.Millisecond}
	defer func() { _ = w.Close() }()
	bad := event("bad", kafkaconsumer.TypeApplicationApproved, "app-x", approvedData("not valid", "Acme Goods", "SELLER"))
	var err error
	for attempt := 0; attempt < 50; attempt++ {
		if err = w.WriteMessages(ctx, kafkago.Message{Key: []byte("app-x"), Value: bad}, kafkago.Message{Key: []byte("app-P-9"), Value: approval("late", "P-9")}); !errors.Is(err, kafkago.UnknownTopicOrPartition) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("produce: %v", err)
	}

	for deadline := time.Now().Add(90 * time.Second); d.state("P-9", "late") != [3]int{1, 1, 1}; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the approval was never applied: %v", d.state("P-9", "late"))
		}
	}
	r := kafkago.NewReader(kafkago.ReaderConfig{Brokers: brokers, Topic: dlq, Partition: 0, MaxWait: 200 * time.Millisecond})
	defer func() { _ = r.Close() }()
	msg, err := r.ReadMessage(ctx)
	if err != nil || string(msg.Key) != "app-x" {
		t.Fatalf("dead letter = %q %v", msg.Key, err)
	}
}

func brokerWithoutAutoCreate(ctx context.Context, t *testing.T) []string {
	t.Helper()
	container, err := tckafka.Run(ctx, "confluentinc/confluent-local:7.6.1",
		tckafka.WithClusterID("seller-inbound-onboarding-itest"),
		testcontainers.WithEnv(map[string]string{"KAFKA_AUTO_CREATE_TOPICS_ENABLE": "false"}))
	if err != nil {
		t.Fatalf("start Kafka container: %v", err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(container) })
	brokers, err := container.Brokers(ctx)
	if err != nil {
		t.Fatalf("resolve Kafka brokers: %v", err)
	}
	bootstrapGroupCoordinator(ctx, t, brokers)
	return brokers
}

// bootstrapGroupCoordinator joins a throwaway group first. On a fresh broker
// the first join fails for several seconds while the offsets topic is built,
// long enough for a late topic to appear before any join and mask the defect.
func bootstrapGroupCoordinator(ctx context.Context, t *testing.T, brokers []string) {
	t.Helper()
	const topic = "bootstrap.itest"
	createOnboardingTopic(t, brokers[0], topic)
	w := &kafkago.Writer{Addr: kafkago.TCP(brokers...), Topic: topic, RequiredAcks: kafkago.RequireAll, BatchTimeout: 10 * time.Millisecond}
	defer func() { _ = w.Close() }()
	var err error
	for attempt := 0; attempt < 50; attempt++ {
		if err = w.WriteMessages(ctx, kafkago.Message{Value: []byte("x")}); !errors.Is(err, kafkago.UnknownTopicOrPartition) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("bootstrap produce: %v", err)
	}
	r := kafkago.NewReader(kafkago.ReaderConfig{Brokers: brokers, Topic: topic, GroupID: topic + "-group", StartOffset: kafkago.FirstOffset})
	defer func() { _ = r.Close() }()
	m, err := r.FetchMessage(ctx)
	if err != nil {
		t.Fatalf("bootstrap reader: %v", err)
	}
	if err := r.CommitMessages(ctx, m); err != nil {
		t.Fatalf("bootstrap commit: %v", err)
	}
}

func createOnboardingTopic(t *testing.T, broker, topic string) {
	t.Helper()
	conn, err := kafkago.Dial("tcp", broker)
	if err != nil {
		t.Fatalf("dial broker: %v", err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.CreateTopics(kafkago.TopicConfig{Topic: topic, NumPartitions: 1, ReplicationFactor: 1}); err != nil {
		t.Fatalf("create topic %s: %v", topic, err)
	}
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		if parts, err := conn.ReadPartitions(topic); err == nil && len(parts) == 1 && parts[0].Leader.ID != 0 {
			return
		}
	}
	t.Fatalf("topic %s never got a leader", topic)
}
