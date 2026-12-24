package kafka

import (
	"context"
	"reflect"
	"testing"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/claudioed/seller-inbound/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

func choiceData() map[string]any {
	return map[string]any{"planId": "pln-1", "sellerId": "seller-1", "optionId": "OPTIMIZED_SPLIT:ixd-1", "kind": "OPTIMIZED_SPLIT", "effortBand": "MEDIUM",
		"forecastCoverageBps": 8750, "offeredKinds": []string{"CURRENT", "OPTIMIZED_SPLIT"}, "basis": "demand-heat-v1", "rehomed": true, "confirmedAt": businessRFC}
}

func choiceMsg(t *testing.T, subject string, data map[string]any) kafkago.Message {
	t.Helper()
	return kafkago.Message{Value: ownEvent(t, entityInboundPlan, "InboundPlacementConfirmed", cloudevents.StreamAnalytics, subject, data)}
}

func TestAnalyticsConsumerProjectsAPlacementChoice(t *testing.T) {
	p, dlq := &fakeProjection{}, &runDLQ{}
	if err := analyticsConsumer(p, dlq, nil).HandleMessage(context.Background(), choiceMsg(t, "pln-1", choiceData())); err != nil || len(dlq.msgs) != 0 || len(p.events) != 1 {
		t.Fatalf("err=%v dlq=%d applied=%d", err, len(dlq.msgs), len(p.events))
	}
	bps := 8750
	want := report.Event{Kind: report.KindInboundPlacementConfirmed, EventID: "evt-InboundPlacementConfirmed", At: eventTime, OccurredAt: businessAt,
		SubjectID: "pln-1", SellerID: "seller-1", OptionKind: "OPTIMIZED_SPLIT", EffortBand: "MEDIUM", CoverageBps: &bps, Rehomed: true}
	if !reflect.DeepEqual(p.events[0], want) {
		t.Fatalf("projected %+v\nwant %+v", p.events[0], want)
	}
}

func TestAPlacementChoiceWithoutCoverageProjectsNone(t *testing.T) {
	d := choiceData()
	delete(d, "forecastCoverageBps")
	p, dlq := &fakeProjection{}, &runDLQ{}
	if err := analyticsConsumer(p, dlq, nil).HandleMessage(context.Background(), choiceMsg(t, "pln-1", d)); err != nil || len(p.events) != 1 || p.events[0].CoverageBps != nil {
		t.Fatalf("err=%v events=%+v", err, p.events)
	}
}

func TestAnalyticsConsumerDeadLettersABadPlacementChoice(t *testing.T) {
	bad := func(mutate func(map[string]any)) kafkago.Message {
		d := choiceData()
		mutate(d)
		return choiceMsg(t, "pln-1", d)
	}
	for name, msg := range map[string]kafkago.Message{
		"no kind":                   bad(func(d map[string]any) { delete(d, "kind") }),
		"an unknown band":           bad(func(d map[string]any) { d["effortBand"] = "EXTREME" }),
		"no confirmation instant":   bad(func(d map[string]any) { delete(d, "confirmedAt") }),
		"a subject that is no plan": choiceMsg(t, "pln-2", choiceData()),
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
