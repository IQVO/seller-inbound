package kafka_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	kafkaconsumer "github.com/claudioed/seller-inbound/internal/adapters/inbound/kafka"
)

func (f *fixture) applications(logger *slog.Logger) *kafkaconsumer.Consumer {
	c := f.consumer(kafkaconsumer.ApplicationHandlers(f.svc, logger))
	c.Logger = logger
	return c
}

// approvedData is partner-onboarding's PartnerApplicationApproved `data`.
func approvedData(partnerID, name string, lanes ...string) m {
	return m{"applicationId": "app-1", "partnerId": partnerID, "legalName": name, "lanes": lanes,
		"ackWindowMinutes": 120, "approvedAt": "2026-10-24T13:00:00Z", "somethingNew": true}
}

func TestApplicationConsumerContractIsByteIdentical(t *testing.T) {
	if kafkaconsumer.PartnerOnboarding != "retailnetwork.partner-onboarding.events" ||
		kafkaconsumer.TypeApplicationApproved != "com.retailnetwork.partner.partner-onboarding.partnerapplication.PartnerApplicationApproved" {
		t.Fatalf("%q %q", kafkaconsumer.PartnerOnboarding, kafkaconsumer.TypeApplicationApproved)
	}
}

func TestApprovedApplicationOnboardsTheSeller(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	msg := event("a1", kafkaconsumer.TypeApplicationApproved, "app-1", approvedData("P-1", "Acme Goods", "SELLER", "VENDOR"))
	for range 2 { // a redelivery is a no-op
		if err := f.applications(testLogger()).HandleMessage(ctx, msg); err != nil {
			t.Fatal(err)
		}
	}
	a, err := f.store.Sellers().Get(ctx, "P-1")
	if err != nil || a.Name() != "Acme Goods" {
		t.Fatalf("%+v %v", a, err)
	}
	if evs := f.store.Outbox().Events(); len(evs) != 1 || evs[0].EventName() != "SellerOnboarded" {
		t.Fatalf("outbox = %v", evs)
	}
}

func TestOtherPartnerOnboardingTypesAreIgnored(t *testing.T) {
	f := newFixture(t)
	before := f.store.Counts()
	const prefix = "com.retailnetwork.partner.partner-onboarding.partnerapplication."
	for _, name := range []string{"PartnerApplicationSubmitted", "PartnerApplicationReviewStarted", "PartnerApplicationRejected", "PartnerApplicationWithdrawn"} {
		if err := f.applications(testLogger()).HandleMessage(context.Background(),
			event("o-"+name, prefix+name, "app-1", approvedData("P-1", "Acme Goods", "SELLER"))); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := f.applications(testLogger()).HandleMessage(context.Background(),
		event("v1", kafkaconsumer.TypeApplicationApproved, "app-1", approvedData("P-1", "Acme Goods", "VENDOR"))); err != nil {
		t.Fatal(err)
	}
	if f.store.Counts() != before {
		t.Fatalf("counts = %+v", f.store.Counts())
	}
}

func TestApprovalForAnExistingSellerWarnsAndIsProcessed(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var logs bytes.Buffer
	c := f.applications(slog.New(slog.NewJSONHandler(&logs, nil)))
	for _, id := range []string{"a1", "a2"} {
		if err := c.HandleMessage(ctx, event(id, kafkaconsumer.TypeApplicationApproved, "app-1", approvedData("P-1", "Acme Goods", "SELLER"))); err != nil {
			t.Fatal(err)
		}
	}
	out := logs.String()
	if !strings.Contains(out, `"level":"WARN"`) || !strings.Contains(out, "already exists") || !strings.Contains(out, `"event_id":"a2"`) {
		t.Fatalf("logs = %s", out)
	}
	if strings.Contains(out, "Acme Goods") {
		t.Fatalf("the legal name is in the logs: %s", out)
	}
	if len(f.store.Outbox().Events()) != 1 || len(f.dlq.published()) != 0 {
		t.Fatalf("outbox = %v, dlq = %d", f.store.Outbox().Events(), len(f.dlq.published()))
	}
}

func TestInvalidApprovalsAreDeadLettered(t *testing.T) {
	f := newFixture(t)
	bad := [][]byte{
		event("b1", kafkaconsumer.TypeApplicationApproved, "app-1", m{"partnerId": 7, "lanes": []string{"SELLER"}}),
		event("b2", kafkaconsumer.TypeApplicationApproved, "app-1", approvedData("not valid", "Acme Goods", "SELLER")),
		event("b3", kafkaconsumer.TypeApplicationApproved, "app-1", approvedData("P-1", "", "SELLER")),
		event("b4", kafkaconsumer.TypeApplicationApproved, "app-1", approvedData("P-1", "Acme Goods")),
		event("b5", kafkaconsumer.TypeApplicationApproved, "app-1", approvedData("P-1", strings.Repeat("x", 121), "SELLER")),
	}
	reader := newFakeReader(bad...)
	if err := runUntilCommits(t, f.applications(testLogger()), reader, len(bad)); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run = %v", err)
	}
	if got := len(f.dlq.published()); got != len(bad) {
		t.Fatalf("dead letters = %d, want %d", got, len(bad))
	}
	if c := f.store.Counts(); c.Sellers != 0 || c.OutboxEvents != 0 || c.Inbox != 0 {
		t.Fatalf("counts = %+v", c)
	}
}
