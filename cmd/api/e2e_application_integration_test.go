//go:build integration

package main

import (
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"
)

const (
	topicOnboarding         = "retailnetwork.partner-onboarding.events"
	typeApplicationApproved = "com.retailnetwork.partner.partner-onboarding.partnerapplication.PartnerApplicationApproved"
)

// Phase 5d: partner-onboarding's approval, read from its topic by the fifth
// consumer, onboards the seller and the relay publishes SellerOnboarded (ADR
// 0028).
func phaseApplication(t *testing.T, w *world) {
	t.Helper()
	produce(t, w.brokers, topicOnboarding, kafkago.Message{Key: []byte("app-1"), Value: inputEvent(t, "evt-a1",
		"/retailnetwork/partner-onboarding", typeApplicationApproved, "app-1",
		`{"applicationId":"app-1","partnerId":"partner-1","legalName":"Acme Goods","lanes":["SELLER"],"approvedAt":"2026-10-24T13:00:00Z"}`)})
	waitFor(t, 60*time.Second, "the approved seller to be onboarded", func() bool {
		return w.db.count(`SELECT count(*) FROM sellers WHERE seller_id = 'partner-1' AND state = 'ACTIVE' AND name = 'Acme Goods'`) == 1
	})
	if n := processed(w, "evt-a1"); n != 1 {
		t.Fatalf("processed_events holds %d rows for the approval, want 1", n)
	}
	waitFor(t, 60*time.Second, "SellerOnboarded to leave the outbox", func() bool {
		return w.db.count(`SELECT count(*) FROM outbox_events WHERE subject = 'partner-1' AND published_at IS NOT NULL`) == 1
	})
}
