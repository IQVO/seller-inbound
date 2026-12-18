package usecases_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/application/views"
)

// stalledPage overrides only the stalled receipt page: a fixed page, a list
// failure, or the real page followed by hook.
type stalledPage struct {
	ports.ShipmentRepository
	fixed []views.OverdueCandidate
	err   error
	hook  func()
}

func (l stalledPage) ListStalledReceiptCandidates(ctx context.Context, b time.Time, a views.OverdueCandidate, n int) ([]views.OverdueCandidate, error) {
	if l.err != nil {
		return nil, l.err
	}
	if l.fixed != nil {
		return l.fixed, nil
	}
	out, err := l.ShipmentRepository.ListStalledReceiptCandidates(ctx, b, a, n)
	if l.hook != nil {
		l.hook()
	}
	return out, err
}

// receivingThreeCartons ships three cartons of 12 and receives the first: the
// shipment is RECEIVING with two manifest cartons open. progress answers the
// second, which is receiving progress that leaves it RECEIVING.
func receivingThreeCartons(t *testing.T, e *env) (string, func(context.Context)) {
	t.Helper()
	ctx := context.Background()
	caseGTIN, eachGTIN := e.seed(t)
	p := e.plan(t, "CASE_PACKED", 36, caseGTIN, eachGTIN)
	if _, err := e.svc.ConfirmInboundPlan(ctx, p.PlanID); err != nil {
		t.Fatal(err)
	}
	sh, _ := e.svc.CreateInboundShipment(ctx, p.PlanID)
	var cartons []string
	for range 3 {
		c, err := e.svc.AddCarton(ctx, addCarton(sh.ShipmentID, "", caseGTIN, 12))
		if err != nil {
			t.Fatal(err)
		}
		cartons = append(cartons, c.Carton.SSCC)
	}
	if _, err := e.svc.LabelShipment(ctx, sh.ShipmentID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ShipInboundShipment(ctx, sh.ShipmentID); err != nil {
		t.Fatal(err)
	}
	answer := func(ctx context.Context, id, sscc string) {
		in := requests.InboundReceipt{ShipmentID: sh.ShipmentID, NodeID: "n-1", ReceivedAt: e.clock.Now(), Cartons: []requests.ReceiptCarton{
			{SSCC: sscc, Status: "RECEIVED", Items: []requests.ReceiptItem{{GTIN: caseGTIN, QtyEaches: 12}}}}}
		if err := e.svc.ApplyInboundReceipt(ctx, id, in); err != nil {
			t.Fatal(err)
		}
	}
	answer(ctx, "rcpt-first", cartons[0])
	return sh.ShipmentID, func(ctx context.Context) { answer(ctx, "rcpt-second", cartons[1]) }
}

// A receipt that makes progress lands between the list and the load: the
// sweep skips silently (no error, Skipped 1) and raises no stall fact.
func TestFlagOverdueShipmentsSkipsAStallThatProgressedAfterTheList(t *testing.T) {
	cfg := usecases.Config{ArrivalGrace: 10 * testStallGrace, ReceiptStallGrace: testStallGrace}
	e := newEnvCfg(t, cfg)
	ctx := context.Background()
	shp, progress := receivingThreeCartons(t, e)
	e.clock.Advance(testStallGrace + time.Minute)
	svc := e.withShipments(stalledPage{ShipmentRepository: e.store.Shipments(), hook: func() { progress(ctx) }}, cfg)
	out, err := svc.FlagOverdueShipments(ctx)
	if err != nil || out.Flagged != 0 || out.Skipped != 1 || len(stalledEvents(e)) != 0 {
		t.Fatalf("progress under the sweep: %+v %v events %d, want a silent skip", out, err, len(stalledEvents(e)))
	}
	if v, _ := e.svc.GetInboundShipment(ctx, shp); v.State != "RECEIVING" || !v.ReceiptStalledAt.IsZero() {
		t.Fatalf("after the skip %+v", v)
	}
}

// A candidate not stalled at load time is a skip, counted in Skipped.
func TestFlagOverdueShipmentsSkipsANotYetStalledCandidate(t *testing.T) {
	cfg := usecases.Config{ArrivalGrace: 10 * testStallGrace, ReceiptStallGrace: testStallGrace}
	e := newEnvCfg(t, cfg)
	shp, _, _ := receivingShipment(t, e)
	svc := e.withShipments(stalledPage{ShipmentRepository: e.store.Shipments(),
		fixed: []views.OverdueCandidate{{ShipmentID: shp, Since: e.clock.Now()}}}, cfg)
	out, err := svc.FlagOverdueShipments(context.Background())
	if err != nil || out.Skipped != 1 || out.Flagged != 0 {
		t.Fatalf("not stalled yet: %+v %v", out, err)
	}
}

// A failing stalled page is reported by the pass, the in-transit page still runs.
func TestFlagOverdueShipmentsReportsAFailingStalledPage(t *testing.T) {
	cfg := usecases.Config{ArrivalGrace: testGrace, ReceiptStallGrace: testStallGrace}
	e := newEnvCfg(t, cfg)
	shippedShipment(t, e)
	e.clock.Advance(testGrace + time.Second)
	boom := errors.New("stalled page down")
	svc := e.withShipments(stalledPage{ShipmentRepository: e.store.Shipments(), err: boom}, cfg)
	out, err := svc.FlagOverdueShipments(context.Background())
	if !errors.Is(err, boom) || out.Flagged != 1 {
		t.Fatalf("failing stalled page: %+v %v, want the error and the in-transit flag", out, err)
	}
}
