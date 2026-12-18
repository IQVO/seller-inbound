package usecases_test

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
)

const testStallGrace = 48 * time.Hour

// receivingShipment ships a one-carton shipment and records a receipt that
// answers only a carton the manifest does not list: the shipment is RECEIVING
// and its manifest carton is still open.
func receivingShipment(t *testing.T, e *env) (shipmentID, carton, eachGTIN string) {
	t.Helper()
	shp, carton, g := shippedShipment(t, e)
	in := requests.InboundReceipt{ShipmentID: shp, NodeID: "n-1", ReceivedAt: e.clock.Now(), Cartons: []requests.ReceiptCarton{
		{SSCC: sscc(t, "9999"), Status: "UNEXPECTED"}}}
	if err := e.svc.ApplyInboundReceipt(context.Background(), "rcpt-part", in); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.svc.GetInboundShipment(context.Background(), shp); v.State != "RECEIVING" {
		t.Fatalf("state %s", v.State)
	}
	return shp, carton, g
}

func stalledEvents(e *env) []inboundshipment.InboundShipmentArrivalOverdue {
	var out []inboundshipment.InboundShipmentArrivalOverdue
	for _, o := range overdueEvents(e) {
		if o.Phase == inboundshipment.PhaseReceiving {
			out = append(out, o)
		}
	}
	return out
}

func TestFlagOverdueShipmentsFlagsAStalledReceiptStrictlyAfterTheStallGrace(t *testing.T) {
	for _, tc := range []struct {
		name    string
		advance time.Duration
		flagged int
	}{
		{"at", testStallGrace, 0},
		{"just after", testStallGrace + time.Nanosecond, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnvCfg(t, usecases.Config{ArrivalGrace: 10 * testStallGrace, ReceiptStallGrace: testStallGrace})
			shp, _, _ := receivingShipment(t, e)
			last := e.clock.Now()
			e.clock.Advance(tc.advance)
			out, err := e.svc.FlagOverdueShipments(context.Background())
			if err != nil || out.Flagged != tc.flagged || len(stalledEvents(e)) != tc.flagged {
				t.Fatalf("flagged %+v err %v events %d, want %d", out, err, len(stalledEvents(e)), tc.flagged)
			}
			v, _ := e.svc.GetInboundShipment(context.Background(), shp)
			if v.State != "RECEIVING" || !v.LastReceiptAt.Equal(last) || v.ReceiptStalledAt.IsZero() != (tc.flagged == 0) {
				t.Fatalf("view %+v", v)
			}
			if tc.flagged == 1 {
				ev := stalledEvents(e)[0]
				if !ev.LastReceiptAt.Equal(last) || !ev.ExpectedBy.Equal(last.Add(testStallGrace)) || ev.Outstanding.OpenCartons != 1 ||
					len(ev.Outstanding.Lines) != 1 || ev.Outstanding.Lines[0].ExpectedQtyEaches != 12 {
					t.Fatalf("event %+v", ev)
				}
			}
		})
	}
}

func TestAStalledReceiptIsFlaggedOnceAndClearedWhenTheShipmentCloses(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{ReceiptStallGrace: testStallGrace})
	ctx := context.Background()
	shp, carton, g := receivingShipment(t, e)
	e.clock.Advance(testStallGrace + time.Minute)
	if out, err := e.svc.FlagOverdueShipments(ctx); err != nil || out.Flagged != 1 {
		t.Fatalf("first pass %+v %v", out, err)
	}
	e.clock.Advance(testStallGrace)
	if out, err := e.svc.FlagOverdueShipments(ctx); err != nil || out.Flagged != 0 || len(stalledEvents(e)) != 1 {
		t.Fatalf("second pass %+v %v", out, err)
	}
	in := requests.InboundReceipt{ShipmentID: shp, NodeID: "n-1", ReceivedAt: e.clock.Now(), Cartons: []requests.ReceiptCarton{
		{SSCC: carton, Status: "RECEIVED", Items: []requests.ReceiptItem{{GTIN: g, QtyEaches: 12}}}}}
	if err := e.svc.ApplyInboundReceipt(ctx, "rcpt-rest", in); err != nil {
		t.Fatal(err)
	}
	v, _ := e.svc.GetInboundShipment(ctx, shp)
	if v.State != "CLOSED_WITH_DISCREPANCY" || !v.ReceiptStalledAt.IsZero() {
		t.Fatalf("after the closing receipt %+v", v)
	}
	e.clock.Advance(10 * testStallGrace)
	if out, err := e.svc.FlagOverdueShipments(ctx); err != nil || out.Flagged != 0 || len(stalledEvents(e)) != 1 {
		t.Fatalf("a closed shipment was flagged: %+v %v", out, err)
	}
}

func TestFlagOverdueShipmentsSweepsTransitAndStallsInOnePass(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{ArrivalGrace: testGrace, ReceiptStallGrace: testStallGrace})
	_, _, eachGTIN := receivingShipment(t, e)
	shipAnother(t, e, gtin(t, "0614141000036"), eachGTIN)
	e.clock.Advance(testGrace + time.Second)
	out, err := e.svc.FlagOverdueShipments(context.Background())
	if err != nil || out.Flagged != 2 || len(overdueEvents(e)) != 2 || len(stalledEvents(e)) != 1 {
		t.Fatalf("one pass %+v %v: events %d", out, err, len(overdueEvents(e)))
	}
}

func TestFlagOverdueShipmentsDefaultsTheStallGrace(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{ArrivalGrace: 10 * inboundshipment.DefaultReceiptStallGrace})
	receivingShipment(t, e)
	e.clock.Advance(inboundshipment.DefaultReceiptStallGrace)
	if out, _ := e.svc.FlagOverdueShipments(context.Background()); out.Flagged != 0 {
		t.Fatal("flagged at the default stall grace")
	}
	e.clock.Advance(time.Nanosecond)
	if out, _ := e.svc.FlagOverdueShipments(context.Background()); out.Flagged != 1 {
		t.Fatal("not flagged just after the default stall grace")
	}
}
