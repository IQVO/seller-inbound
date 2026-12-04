package kafka

import (
	"context"
	"reflect"
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/claudioed/seller-inbound/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

func scoredData() map[string]any {
	return map[string]any{"method": "seasonal-calendar-v1", "regionId": "reg-east", "weekStart": "2026-11-02", "forecastUnits": 140,
		"actualUnits": 152, "absErrorUnits": 18, "itemCount": 12, "scoredAt": businessRFC}
}

func scoredEvent(t *testing.T, subject string, data map[string]any) []byte {
	t.Helper()
	return ownEvent(t, entityDemandForecast, "DemandForecastScored", cloudevents.StreamAnalytics, subject, data)
}

func TestAnalyticsConsumerProjectsADemandForecastScore(t *testing.T) {
	p, dlq := &fakeProjection{}, &runDLQ{}
	msg := kafkago.Message{Value: scoredEvent(t, "seasonal-calendar-v1:reg-east:2026-11-02", scoredData())}
	if err := analyticsConsumer(p, dlq, nil).HandleMessage(context.Background(), msg); err != nil || len(dlq.msgs) != 0 || len(p.events) != 1 {
		t.Fatalf("err=%v dlq=%d applied=%d", err, len(dlq.msgs), len(p.events))
	}
	want := report.Event{Kind: report.KindDemandForecastScored, EventID: "evt-DemandForecastScored", At: eventTime, OccurredAt: businessAt,
		SubjectID: "seasonal-calendar-v1:reg-east:2026-11-02", Method: "seasonal-calendar-v1", RegionID: "reg-east",
		WeekStart: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), ForecastUnits: 140, ActualUnits: 152, AbsErrorUnits: 18, ItemCount: 12}
	if !reflect.DeepEqual(p.events[0], want) {
		t.Fatalf("projected %+v\nwant %+v", p.events[0], want)
	}
}

func TestAnalyticsConsumerKeepsTheNodesOfAnAdvisory(t *testing.T) {
	p := &fakeProjection{}
	msg := kafkago.Message{Value: ownEvent(t, entityPlacementPlan, "PlacementPlanSuggested", cloudevents.StreamEvents, "plp-1",
		map[string]any{"planId": "plp-1", "sellerId": "seller-1", "catalogItemId": "item-1", "basis": "demand-heat-v1", "createdAt": businessRFC,
			"suggestions": []map[string]any{
				{"nodeId": "fc-a", "regionId": "reg-east", "suggestedUnits": 12, "regionDemandUnits": 140, "nodeAvailabilityUnits": 30},
				{"nodeId": "fc-b", "regionId": "reg-east", "suggestedUnits": 8, "regionDemandUnits": 140, "nodeAvailabilityUnits": 20}}})}
	if err := analyticsConsumer(p, &runDLQ{}, nil).HandleMessage(context.Background(), msg); err != nil || len(p.events) != 1 {
		t.Fatalf("err=%v applied=%d", err, len(p.events))
	}
	want := []report.AdvisoryNode{{NodeID: "fc-a", RegionID: "reg-east", SuggestedUnits: 12}, {NodeID: "fc-b", RegionID: "reg-east", SuggestedUnits: 8}}
	if !reflect.DeepEqual(p.events[0].Nodes, want) {
		t.Fatalf("nodes = %+v, want %+v", p.events[0].Nodes, want)
	}
}

func TestAnalyticsConsumerDeadLettersABadScore(t *testing.T) {
	bad := func(mutate func(map[string]any)) []byte {
		d := scoredData()
		mutate(d)
		return scoredEvent(t, "seasonal-calendar-v1:reg-east:2026-11-02", d)
	}
	for name, value := range map[string][]byte{
		"a week that is not a date":          bad(func(d map[string]any) { d["weekStart"] = "last monday" }),
		"a week that is not Monday":          bad(func(d map[string]any) { d["weekStart"] = "2026-11-03" }),
		"a missing region":                   bad(func(d map[string]any) { delete(d, "regionId") }),
		"a negative count":                   bad(func(d map[string]any) { d["itemCount"] = -1 }),
		"a subject that is not the score id": scoredEvent(t, "seasonal-calendar-v1:reg-east:2026-11-09", scoredData()),
	} {
		p, dlq := &fakeProjection{}, &runDLQ{}
		if err := analyticsConsumer(p, dlq, nil).HandleMessage(context.Background(), kafkago.Message{Value: value}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(dlq.msgs) != 1 || len(p.events) != 0 {
			t.Errorf("%s: dlq=%d applied=%d, want one dead letter", name, len(dlq.msgs), len(p.events))
		}
	}
}
