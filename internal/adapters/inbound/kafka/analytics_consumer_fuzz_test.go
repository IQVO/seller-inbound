package kafka

import (
	"context"
	"slices"
	"testing"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/claudioed/seller-inbound/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

// analyticsFuzzTypes: every projected type, every acknowledged type and one this context never publishes.
func analyticsFuzzTypes() []string {
	var out []string
	for typ := range projectedKinds() {
		out = append(out, typ)
	}
	for typ := range acknowledgedTypes() {
		out = append(out, typ)
	}
	slices.Sort(out)
	return append(out, "com.retailnetwork.partner.somebody.else.Unrelated")
}

// FuzzAnalyticsConsumerEventData: a well-formed CloudEvents 1.0 envelope around ANY data payload, for any type this
// context publishes, never panics the projector and, with a projection and a dead-letter writer that never fail,
// always returns nil (applied, acknowledged, skipped or dead-lettered). A message is applied OR dead-lettered, never
// both, and every applied event passed its own validation.
func FuzzAnalyticsConsumerEventData(f *testing.F) {
	types := analyticsFuzzTypes()
	for _, seed := range []struct{ typ, data string }{
		{cloudevents.Type(entityInboundPlan, string(report.KindInboundPlanConfirmed)), `{"planId":"shp-1","sellerId":"seller-1","destinationNodeId":"node-1","confirmedAt":"2026-11-03T11:30:00Z","lines":[]}`},
		{cloudevents.Type(entityPlacementPlan, string(report.KindPlacementPlanSuggested)), `{"planId":"shp-1","sellerId":"seller-1","catalogItemId":"item-1","createdAt":"2026-11-03T11:30:00Z","suggestions":[{"nodeId":"n1","regionId":"r1","suggestedUnits":3}]}`},
		{cloudevents.Type(entityInboundShipment, string(report.KindInboundShipmentReceived)), `{"shipmentId":"shp-1","sellerId":"seller-1","nodeId":"node-1","receivedAt":"2026-11-03T11:30:00Z","received":[{"catalogItemId":"item-1","gtin":"00614141000012","qtyEaches":12}]}`},
		{cloudevents.Type(entityDemandForecast, string(report.KindDemandForecastScored)), `{"weekStart":"2026-10-26","method":"seasonal","regionId":"r1","forecastUnits":10,"actualUnits":8,"absErrorUnits":2,"itemCount":3,"scoredAt":"2026-11-03T11:30:00Z"}`},
		{cloudevents.Type(entitySeller, string(report.KindSellerItemCoverChanged)), `{"sellerId":"shp-1","catalogItemId":"item-1","low":true,"coverBackDays":1.5,"coverForwardDays":2,"forwardBasis":"FORECAST","thresholdDays":7,"assessedAt":"2026-11-03T11:30:00Z"}`},
		{cloudevents.Type(entityInboundPlan, string(report.KindInboundPlacementConfirmed)), `{"planId":"shp-1","sellerId":"seller-1","kind":"BEST_SINGLE","effortBand":"LOW","forecastCoverageBps":9000,"rehomed":false,"confirmedAt":"2026-11-03T11:30:00Z"}`},
		{cloudevents.Type(entityInboundShipment, string(report.KindInboundShipmentReceived)), `{"shipmentId":"shp-1","sellerId":"seller-1","receivedAt":"2026-11-03T11:30:00Z","received":[{"gtin":"","qtyEaches":-1}]}`},
		{cloudevents.Type(entityInboundPlan, string(report.KindInboundPlanConfirmed)), `{"planId":"shp-1","confirmedAt":"2026-11-03T11:30:00Z"}`},
		{cloudevents.Type(entityPlacementPlan, string(report.KindPlacementPlanSuggested)), `{"planId":"shp-1","sellerId":"seller-1","catalogItemId":"item-1","createdAt":"2026-11-03T11:30:00Z","suggestions":[{"nodeId":"","suggestedUnits":-5}]}`},
		{cloudevents.Type(entitySeller, string(report.KindSellerItemCoverChanged)), `{"sellerId":"shp-1","catalogItemId":"item-1","forwardBasis":"GUESS","assessedAt":"2026-11-03T11:30:00Z"}`},
		{cloudevents.Type(entitySeller, "SellerOnboarded"), `null`},
		{"com.retailnetwork.partner.somebody.else.Unrelated", `[]`},
	} {
		f.Add(uint8(slices.Index(types, seed.typ)), "e1", "shp-1", []byte(seed.data))
	}
	f.Fuzz(func(t *testing.T, typeIdx uint8, id, subject string, data []byte) {
		typ := types[int(typeIdx)%len(types)]
		raw, ok := fuzzEnvelope(typ, id, subject, data)
		if !ok {
			t.Skip()
		}
		p, dlq := &fakeProjection{}, &runDLQ{}
		c := analyticsConsumer(p, dlq, nil)
		if err := c.HandleMessage(context.Background(), kafkago.Message{Value: raw, Topic: OwnEventsTopic}); err != nil {
			t.Fatalf("HandleMessage returned %v for type %s data %q", err, typ, data)
		}
		if len(p.events)+len(dlq.msgs) > 1 {
			t.Fatalf("one message was applied %d times and dead-lettered %d times", len(p.events), len(dlq.msgs))
		}
		for _, e := range p.events {
			if err := e.Validate(); err != nil {
				t.Fatalf("an invalid event reached the projection: %v (%+v)", err, e)
			}
			if _, projected := projectedKinds()[typ]; !projected || e.Kind != projectedKinds()[typ] {
				t.Fatalf("type %s was applied as kind %s", typ, e.Kind)
			}
		}
	})
}

// FuzzAnalyticsConsumerRawMessage: any bytes on the topic never panic the projector and never return an error.
func FuzzAnalyticsConsumerRawMessage(f *testing.F) {
	for _, s := range []string{``, `{}`, `not json`, `null`, `{"specversion":"1.0"}`} {
		f.Add([]byte(s))
	}
	f.Add([]byte{0x00, 0xff, '{'})
	f.Fuzz(func(t *testing.T, raw []byte) {
		p, dlq := &fakeProjection{}, &runDLQ{}
		if err := analyticsConsumer(p, dlq, nil).HandleMessage(context.Background(), kafkago.Message{Value: raw}); err != nil {
			t.Fatalf("HandleMessage returned %v for raw %q", err, raw)
		}
		for _, e := range p.events {
			if err := e.Validate(); err != nil || e.Kind == report.Kind("") {
				t.Fatalf("an invalid event reached the projection: %v (%+v)", err, e)
			}
		}
	})
}
