package kafka

import (
	"context"
	"log/slog"
	"sync"
	"time"

	kafkago "github.com/segmentio/kafka-go"
)

// topicWait delays a consumer group join until the consumed topic exists
// (ADR 0028). kafka-go's group leader assigns NO partitions for a topic that
// is missing at join time and, with WatchPartitionChanges off, nothing
// rebalances when it appears: the consumer would stay silent until a restart.
// There is no upper bound (the producer may be deployed much later); it never
// creates the topic and never touches /readyz.
type topicWait struct {
	brokers []string
	topic   string
	logger  *slog.Logger

	// probe and sleep are test hooks; nil => the metadata round trip and the
	// ctx-cancellable sleep.
	probe func(ctx context.Context, brokers []string, topic string) (bool, error)
	sleep sleepFunc
}

const (
	// topicWaitInitial doubles on every miss, capped at topicWaitMax.
	topicWaitInitial = 250 * time.Millisecond
	topicWaitMax     = 5 * time.Second
	// topicWaitLogEvery bounds how often the still-waiting line is logged.
	topicWaitLogEvery = 10 * time.Second
	// topicWaitRequestTimeout bounds one metadata round trip.
	topicWaitRequestTimeout = 5 * time.Second
)

// await blocks until w.topic has a leader. It gives up only on a cancelled
// context, returning its error so a stop stays clean.
func (w topicWait) await(ctx context.Context) error {
	probe, sleep := w.probe, w.sleep
	if probe == nil {
		probe = topicHasLeader
	}
	if sleep == nil {
		sleep = sleepCtx
	}
	delay := topicWaitInitial
	var lastLog time.Time // zero: the first miss logs at once
	for {
		ok, err := probe(ctx, w.brokers, w.topic)
		if ok {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Since(lastLog) >= topicWaitLogEvery {
			w.logger.InfoContext(ctx, "the consumed topic does not exist yet; the consumer group has not joined",
				"topic", w.topic, "error", sanitizeErr(err))
			lastLog = time.Now()
		}
		if err := sleep(ctx, delay); err != nil {
			return err
		}
		delay = min(2*delay, topicWaitMax)
	}
}

// topicHasLeader asks for the topic's metadata over a FRESH transport: a
// shared one answers from its cached cluster layout and would keep saying the
// topic is missing. The cache is filled by a discovery of ALL topics, so the
// probe never creates one.
func topicHasLeader(ctx context.Context, brokers []string, topic string) (bool, error) {
	transport := &kafkago.Transport{}
	defer transport.CloseIdleConnections()
	client := &kafkago.Client{Addr: kafkago.TCP(brokers...), Transport: transport, Timeout: topicWaitRequestTimeout}
	resp, err := client.Metadata(ctx, &kafkago.MetadataRequest{Topics: []string{topic}})
	if err != nil {
		return false, err
	}
	for _, t := range resp.Topics {
		if t.Name != topic || t.Error != nil {
			continue
		}
		for _, p := range t.Partitions {
			if p.Leader.ID != 0 {
				return true, nil
			}
		}
	}
	return false, nil
}

// lateReader defers kafkago.NewReader, and so the group join that starts
// inside it, until the topic wait has passed. Close may race Run, hence the
// lock; after close nothing is built.
type lateReader struct {
	wait topicWait
	cfg  kafkago.ReaderConfig

	mu     sync.Mutex
	built  Reader
	closed bool
}

// open waits for the topic and builds the reader once.
func (l *lateReader) open(ctx context.Context) (Reader, error) {
	if err := l.wait.await(ctx); err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, context.Canceled
	}
	if l.built == nil {
		l.built = kafkago.NewReader(l.cfg)
	}
	return l.built, nil
}

// close releases the reader, if one was built.
func (l *lateReader) close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.built == nil {
		return nil
	}
	return l.built.Close()
}

// newLateConsumer is newConsumer for a topic that may not exist at boot: the
// reader is built by Run once it does.
func newLateConsumer(name string, brokers []string, topic, groupID string, handlers map[string]HandlerFunc, logger *slog.Logger) *Consumer {
	logger = defaultLogger(logger)
	return &Consumer{
		Name:     name,
		Topic:    topic,
		Handlers: handlers,
		Logger:   logger,
		DLQ:      newDomainDLQWriter(brokers),
		late: &lateReader{
			wait: topicWait{brokers: brokers, topic: topic, logger: logger},
			cfg:  readerConfig(brokers, topic, groupID),
		},
	}
}
