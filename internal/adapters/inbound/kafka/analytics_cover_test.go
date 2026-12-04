package kafka

import (
	"context"
	"reflect"
	"testing"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/claudioed/seller-inbound/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

func coverData() map[string]any {
	return map[string]any{"sellerId": "seller-1", "catalogItemId": "item-1", "low": true, "coverBackDays": 20.5, "coverForwardDays": 9.33,
		"forwardBasis": "FORECAST", "thresholdDays": 28, "assessedAt": businessRFC}
}

func coverMsg(t *testing.T, subject string, data map[string]any) kafkago.Message {
	t.Helper()
	return kafkago.Message{Value: ownEvent(t, entitySeller, "SellerItemCoverChanged", cloudevents.StreamAnalytics, subject, data)}
}

func TestAnalyticsConsumerProjectsACoverChange(t *testing.T) {
	p, dlq := &fakeProjection{}, &runDLQ{}
	if err := analyticsConsumer(p, dlq, nil).HandleMessage(context.Background(), coverMsg(t, "seller-1", coverData())); err != nil || len(dlq.msgs) != 0 || len(p.events) != 1 {
		t.Fatalf("err=%v dlq=%d applied=%d", err, len(dlq.msgs), len(p.events))
	}
	want := report.Event{Kind: report.KindSellerItemCoverChanged, EventID: "evt-SellerItemCoverChanged", At: eventTime, OccurredAt: businessAt,
		SubjectID: "seller-1", SellerID: "seller-1", CatalogItemID: "item-1", Low: true, CoverBackDays: 20.5, CoverFwdDays: 9.33,
		ForwardBasis: "FORECAST", ThresholdDays: 28}
	if !reflect.DeepEqual(p.events[0], want) {
		t.Fatalf("projected %+v\nwant %+v", p.events[0], want)
	}
}

func TestAnalyticsConsumerDeadLettersABadCoverChange(t *testing.T) {
	bad := func(mutate func(map[string]any)) kafkago.Message {
		d := coverData()
		mutate(d)
		return coverMsg(t, "seller-1", d)
	}
	for name, msg := range map[string]kafkago.Message{
		"no item":                     bad(func(d map[string]any) { delete(d, "catalogItemId") }),
		"an unknown basis":            bad(func(d map[string]any) { d["forwardBasis"] = "GUESS" }),
		"no assessment instant":       bad(func(d map[string]any) { delete(d, "assessedAt") }),
		"a subject that is no seller": coverMsg(t, "seller-2", coverData()),
	} {
		p, dlq := &fakeProjection{}, &runDLQ{}
		if err := analyticsConsumer(p, dlq, nil).HandleMessage(context.Background(), msg); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(dlq.msgs) != 1 || len(p.events) != 0 {
			t.Errorf("%s: dlq=%d applied=%d, want one dead letter", name, len(dlq.msgs), len(p.events))
		}
	}
}
