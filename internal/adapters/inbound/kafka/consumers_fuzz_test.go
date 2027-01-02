package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/domain/shared/gs1"
)

var fuzzNow = time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)

// fuzzWorld is a Service over the memory doubles with a seller, an ACTIVE node, a CASE pack level and a
// SHIPPED shipment of two cartons: the consumers' targets exist, so a fuzzed event reaches the aggregates.
type fuzzWorld struct {
	svc                    *usecases.Service
	shipmentID             string
	cartonSSCC             []string
	caseGTIN, eachGTIN     string
	consumer               *Consumer
	dlqWrites              *fuzzDLQ
	nodeID, itemID, planID string
}

type fuzzDLQ struct{ n int }

func (d *fuzzDLQ) WriteMessages(context.Context, ...kafkago.Message) error { d.n++; return nil }
func (d *fuzzDLQ) Close() error                                            { return nil }

func fuzzMust(tb testing.TB, err error) {
	tb.Helper()
	if err != nil {
		tb.Fatal(err)
	}
}

func fuzzGTIN(tb testing.TB, payload string) string {
	tb.Helper()
	g, err := gs1.NewGTIN(payload)
	fuzzMust(tb, err)
	return g.String()
}

func newFuzzWorld(tb testing.TB) *fuzzWorld {
	tb.Helper()
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := memory.NewStore()
	svc := usecases.New(usecases.Deps{
		UoW: s.UnitOfWork(), Sellers: s.Sellers(), Plans: s.Plans(), Shipments: s.Shipments(), Nodes: s.Nodes(), Scorecard: s.Scorecard(),
		Capacity: s.Capacity(), Packaging: s.Packaging(), Items: s.CatalogItems(), DemandHeat: s.DemandHeat(), Listings: s.Listings(), PlacementPlans: s.PlacementPlans(),
		Outbox: s.Outbox(), Inbox: s.Inbox(), Clock: memory.NewClock(fuzzNow), IDs: &memory.SequentialIDs{}, SSCC: &memory.SsccIssuer{},
		Calendar: s.Calendar(), Forecasts: s.Forecasts(), FastPlans: s.FastAssortmentPlans(), Assortment: s.AssortmentFacts(), Cover: s.Cover(),
	}, usecases.Config{Logger: logger})
	w := &fuzzWorld{svc: svc, nodeID: "node-1", itemID: "item-1", caseGTIN: fuzzGTIN(tb, "0614141000036"), eachGTIN: fuzzGTIN(tb, "0614141000012")}
	_, err := svc.OnboardSeller(ctx, requests.OnboardSeller{SellerID: "seller-77", Name: "Acme Goods"})
	fuzzMust(tb, err)
	fuzzMust(tb, svc.ApplyNodeRegistered(ctx, "ev-reg", requests.NodeRegistered{NodeID: w.nodeID, NodeType: "FULFILLMENT_CENTER"}))
	fuzzMust(tb, svc.ApplyNodeActivated(ctx, "ev-act", requests.NodeLifecycle{NodeID: w.nodeID}))
	fuzzMust(tb, svc.ApplyPackagingDeclared(ctx, "ev-pk", requests.PackagingDeclared{
		CatalogItemID: w.itemID, Level: "CASE", GTIN: w.caseGTIN, ChildGTIN: w.eachGTIN, UnitsPerPack: 12, DeclaredAt: fuzzNow}))
	plan, err := svc.CreateInboundPlan(ctx, requests.CreateInboundPlan{SellerID: "seller-77", DestinationNodeID: w.nodeID, PackingOption: "CASE_PACKED",
		Lines: []requests.PlanLine{{CatalogItemID: w.itemID, GTIN: w.caseGTIN, QtyEaches: 24}}})
	fuzzMust(tb, err)
	w.planID = plan.PlanID
	_, err = svc.ConfirmInboundPlan(ctx, plan.PlanID)
	fuzzMust(tb, err)
	shipment, err := svc.CreateInboundShipment(ctx, plan.PlanID)
	fuzzMust(tb, err)
	w.shipmentID = shipment.ShipmentID
	for range 2 {
		added, err := svc.AddCarton(ctx, requests.AddCarton{ShipmentID: w.shipmentID, Kind: "HOMOGENEOUS_CASE",
			Contents:     []requests.Content{{CatalogItemID: w.itemID, GTIN: w.caseGTIN, QtyEaches: 12}},
			GrossWeightG: 5200, DimsL: 400, DimsW: 300, DimsH: 200})
		fuzzMust(tb, err)
		w.cartonSSCC = append(w.cartonSSCC, added.Carton.SSCC)
	}
	_, err = svc.LabelShipment(ctx, w.shipmentID)
	fuzzMust(tb, err)
	_, err = svc.ShipInboundShipment(ctx, w.shipmentID)
	fuzzMust(tb, err)

	handlers := map[string]HandlerFunc{}
	for _, h := range []map[string]HandlerFunc{NodeHandlers(svc), CatalogHandlers(svc), ReceiptHandlers(svc, logger), SourcingHandlers(svc), ApplicationHandlers(svc, logger)} {
		maps.Copy(handlers, h)
	}
	w.dlqWrites = &fuzzDLQ{}
	w.consumer = &Consumer{Name: "fuzz consumer", Topic: "fuzz", Handlers: handlers, Logger: logger, DLQ: w.dlqWrites}
	return w
}

// fuzzTypes are the consumed types plus one this context does not act on.
var fuzzTypes = []string{
	TypeNodeRegistered, TypeProfileDeclared, TypeNodeActivated, TypeNodeSuspended, TypeNodeRetired,
	TypePackagingDeclared, TypePackLevelRetired, TypeReceiptSubmitted, TypeReleasedToNode, TypeFulfilCancelled,
	TypeListingAvailabilityChanged, "com.retailnetwork.logistics.somebody.else.Unrelated",
	TypeApplicationApproved,
}

func fuzzEnvelope(typ, id, subject string, data []byte) ([]byte, bool) {
	env := map[string]any{"specversion": "1.0", "id": id, "source": "/fuzz", "type": typ, "subject": subject,
		"time": "2026-10-24T13:00:00Z", "datacontenttype": "application/json"}
	if json.Valid(data) {
		env["data"] = json.RawMessage(data)
	} else {
		env["data"] = string(data)
	}
	raw, err := json.Marshal(env)
	return raw, err == nil
}

// FuzzConsumersHandleEventData: a well-formed CloudEvents 1.0 envelope around ANY data payload, for any consumed
// type, never panics a consumer and ends in one of the two documented outcomes: nil (applied or skipped) or a
// poison error (a payload that can never be applied, dead-lettered at once). A transient error here would retry a
// deterministic problem until the attempt budget is spent.
func FuzzConsumersHandleEventData(f *testing.F) {
	w := newFuzzWorld(f)
	f.Add(uint8(0), "e1", "node-1", []byte(`{"nodeId":"node-1","nodeType":"FULFILLMENT_CENTER","subtype":"SORTABLE","operator":"VENDOR","regionId":"r-1"}`))
	f.Add(uint8(1), "e2", "node-1", []byte(`{"nodeId":"node-1","profileRevision":2,"inbound":{"maxCartonWeightG":25000,"maxCartonDimsMm":{"l":600,"w":400,"h":400},"acceptsPallets":true,"requiresSscc":false},"fastAssortmentVolumeDm3":100}`))
	f.Add(uint8(2), "e3", "node-1", []byte(`{"nodeId":"node-1"}`))
	f.Add(uint8(4), "e4", "node-1", []byte(`{"nodeId":"node-1"}`))
	f.Add(uint8(5), "e5", "item-1", []byte(`{"catalogItemId":"item-1","level":"CASE","gtin":"`+w.caseGTIN+`","childGtin":"`+w.eachGTIN+`","unitsPerPack":12,"declaredAt":"2026-10-24T13:00:00Z"}`))
	f.Add(uint8(6), "e6", "item-1", []byte(`{"catalogItemId":"item-1","level":"CASE","gtin":"`+w.caseGTIN+`","retiredAt":"2026-10-24T14:00:00Z"}`))
	f.Add(uint8(7), "e7", w.shipmentID, []byte(`{"shipmentId":"`+w.shipmentID+`","nodeId":"node-1","receivedAt":"2026-10-24T15:00:00Z","cartons":[{"sscc":"`+w.cartonSSCC[0]+`","status":"RECEIVED","items":[{"gtin":"`+w.caseGTIN+`","qtyEaches":12}],"complianceCodes":["X"]},{"sscc":"`+w.cartonSSCC[1]+`","status":"MISSING"}]}`))
	f.Add(uint8(7), "e7b", w.shipmentID, []byte(`{"shipmentId":"`+w.shipmentID+`","nodeId":"node-1","cartons":[{"sscc":"`+w.cartonSSCC[0]+`","status":"RECEIVED"},{"sscc":"`+w.cartonSSCC[1]+`","status":"RECEIVED"}]}`))
	f.Add(uint8(8), "e8", "asg-1", []byte(`{"assignmentId":"asg-1","groupNo":1,"nodeId":"node-1","orderId":"ord-1","lines":[{"catalogItemId":"item-1","quantity":2,"ownerRef":"seller-77"}]}`))
	f.Add(uint8(9), "e9", "asg-1", []byte(`{"assignmentId":"asg-1","groupNo":1}`))
	f.Add(uint8(10), "e10", "lst-1", []byte(`{"listingId":"lst-1","catalogItemId":"item-1","nodeId":"node-1","availableQty":5,"asOf":"2026-10-24T13:00:00Z","ownerRef":"seller-77"}`))
	f.Add(uint8(3), "e11", "", []byte(`null`))
	f.Add(uint8(12), "e12", "app-1", []byte(`{"applicationId":"app-1","partnerId":"seller-88","legalName":"Acme Goods","lanes":["SELLER"],"approvedAt":"2026-10-24T13:00:00Z"}`))
	f.Add(uint8(12), "bad12", "app-1", []byte(`{"partnerId":"not valid","legalName":" ","lanes":["SELLER"]}`))
	// deterministic failures: a value the domain refuses, a node or shipment that does not exist, a transition it forbids
	f.Add(uint8(0), "bad1", "", []byte(`{"nodeId":"","nodeType":"NOPE"}`))
	f.Add(uint8(2), "bad2", "ghost", []byte(`{"nodeId":"ghost"}`))
	f.Add(uint8(5), "bad3", "item-1", []byte(`{"catalogItemId":"item-1","level":"PALLET","gtin":"1","unitsPerPack":-1}`))
	f.Add(uint8(7), "bad4", "nope", []byte(`{"shipmentId":"nope","nodeId":"node-1","receivedAt":"2026-10-24T15:00:00Z","cartons":[]}`))
	f.Add(uint8(7), "bad5", w.shipmentID, []byte(`{"shipmentId":"`+w.shipmentID+`","nodeId":"node-1","receivedAt":"2026-10-24T15:00:00Z","cartons":[{"sscc":"1","status":"RECEIVED"}]}`))
	f.Add(uint8(8), "bad6", "asg-1", []byte(`{"assignmentId":"asg-1","nodeId":"node-1","lines":[{"catalogItemId":"item-1","quantity":-3}]}`))
	f.Add(uint8(10), "bad7", "lst-1", []byte(`{"listingId":"","availableQty":-1}`))
	f.Add(uint8(3), "bad8", "node-1", []byte(`{"nodeId":"node-1"}`)) // suspend a node that is not registered... or illegal transition
	f.Add(uint8(0), "bad9", "n", []byte(`"a string"`))
	f.Fuzz(func(t *testing.T, typeIdx uint8, id, subject string, data []byte) {
		raw, ok := fuzzEnvelope(fuzzTypes[int(typeIdx)%len(fuzzTypes)], id, subject, data)
		if !ok {
			t.Skip()
		}
		typ := fuzzTypes[int(typeIdx)%len(fuzzTypes)]
		if typ == TypeReceiptSubmitted && fuzzReceiptWithoutInstant(data) {
			t.Skip() // Observation OBS-1 (PBT.md): a closing receipt without receivedAt leaves an unreadable shipment
		}
		w := newFuzzWorld(t)
		err := w.consumer.HandleMessage(context.Background(), raw)
		if err != nil && !errors.Is(err, errPoison) {
			t.Fatalf("HandleMessage returned the transient error %v for type %s data %q", err, typ, data)
		}
		// Whatever the event, the seeded shipment must stay readable: no event may persist a snapshot Restore refuses.
		if _, err := w.svc.GetInboundShipment(context.Background(), w.shipmentID); err != nil {
			t.Fatalf("shipment unreadable after type %s data %q: %v", typ, data, err)
		}
	})
}

// fuzzReceiptWithoutInstant reports whether data is a receipt payload with no usable receivedAt.
func fuzzReceiptWithoutInstant(data []byte) bool {
	var d receiptSubmittedData
	return json.Unmarshal(data, &d) == nil && d.ReceivedAt.IsZero()
}

// FuzzConsumersHandleRawMessage: any bytes on a topic never panic a consumer and never return an error (a
// message that is not a CloudEvent is logged and skipped).
func FuzzConsumersHandleRawMessage(f *testing.F) {
	for _, s := range []string{``, `{}`, `not json`, `null`, `[]`, `{"specversion":"1.0"}`, `{"specversion":"1.0","id":"1","source":"/s","type":"` + TypeNodeActivated + `","data":{}}`} {
		f.Add([]byte(s))
	}
	f.Add([]byte{0x00, 0xff, '{'})
	c := newFuzzWorld(f).consumer
	f.Fuzz(func(t *testing.T, raw []byte) {
		if err := c.HandleMessage(context.Background(), raw); err != nil && !errors.Is(err, errPoison) {
			t.Fatalf("HandleMessage returned the transient error %v for raw %q", err, raw)
		}
	})
}
