package usecases_test

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
)

const testGrace = 120 * time.Hour

// shipAnother ships one more one-carton shipment on the seeded seller and node.
func shipAnother(t *testing.T, e *env, caseGTIN, eachGTIN string) string {
	t.Helper()
	ctx := context.Background()
	p := e.plan(t, "CASE_PACKED", 12, caseGTIN, eachGTIN)
	if _, err := e.svc.ConfirmInboundPlan(ctx, p.PlanID); err != nil {
		t.Fatal(err)
	}
	sh, _ := e.svc.CreateInboundShipment(ctx, p.PlanID)
	if _, err := e.svc.AddCarton(ctx, addCarton(sh.ShipmentID, "", caseGTIN, 12)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.LabelShipment(ctx, sh.ShipmentID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ShipInboundShipment(ctx, sh.ShipmentID); err != nil {
		t.Fatal(err)
	}
	return sh.ShipmentID
}

func overdueEvents(e *env) []inboundshipment.InboundShipmentArrivalOverdue {
	var out []inboundshipment.InboundShipmentArrivalOverdue
	for _, ev := range e.store.Outbox().Events() {
		if o, ok := ev.(inboundshipment.InboundShipmentArrivalOverdue); ok {
			out = append(out, o)
		}
	}
	return out
}

func TestFlagOverdueShipmentsBoundaryIsStrictlyAfterTheExpectedArrival(t *testing.T) {
	for _, tc := range []struct {
		name    string
		advance time.Duration
		flagged int
	}{
		{"just before", testGrace - time.Nanosecond, 0},
		{"at", testGrace, 0},
		{"just after", testGrace + time.Nanosecond, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnvCfg(t, usecases.Config{ArrivalGrace: testGrace})
			shp, _, _ := shippedShipment(t, e)
			e.clock.Advance(tc.advance)
			out, err := e.svc.FlagOverdueShipments(context.Background())
			if err != nil || out.Flagged != tc.flagged || len(overdueEvents(e)) != tc.flagged {
				t.Fatalf("flagged %+v err %v events %d, want %d", out, err, len(overdueEvents(e)), tc.flagged)
			}
			v, _ := e.svc.GetInboundShipment(context.Background(), shp)
			if v.State != "SHIPPED" || v.ArrivalOverdueAt.IsZero() != (tc.flagged == 0) {
				t.Fatalf("view %+v", v)
			}
		})
	}
}

func TestFlagOverdueShipmentsIsIdempotentAndAReceiptIsStillAccepted(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{ArrivalGrace: testGrace})
	ctx := context.Background()
	shp, carton, g := shippedShipment(t, e)
	shippedAt := e.clock.Now()
	e.clock.Advance(testGrace + time.Minute)
	if out, err := e.svc.FlagOverdueShipments(ctx); err != nil || out.Flagged != 1 {
		t.Fatalf("first pass %+v %v", out, err)
	}
	ev := overdueEvents(e)[0]
	if string(ev.ShipmentID) != shp || ev.SellerID != "S-1" || ev.NodeID != "n-1" || !ev.ShippedAt.Equal(shippedAt) ||
		!ev.ExpectedBy.Equal(shippedAt.Add(testGrace)) || !ev.OccurredAt().Equal(e.clock.Now()) {
		t.Fatalf("event %+v", ev)
	}
	e.clock.Advance(time.Hour)
	if out, err := e.svc.FlagOverdueShipments(ctx); err != nil || out.Flagged != 0 || len(overdueEvents(e)) != 1 {
		t.Fatalf("second pass %+v %v", out, err)
	}
	in := requests.InboundReceipt{ShipmentID: shp, NodeID: "n-1", ReceivedAt: e.clock.Now(), Cartons: []requests.ReceiptCarton{
		{SSCC: carton, Status: "RECEIVED", Items: []requests.ReceiptItem{{GTIN: g, QtyEaches: 12}}}}}
	if err := e.svc.ApplyInboundReceipt(ctx, "rcpt-late", in); err != nil {
		t.Fatalf("late receipt: %v", err)
	}
	v, _ := e.svc.GetInboundShipment(ctx, shp)
	if v.State != "CLOSED" || v.ArrivalOverdueAt.IsZero() {
		t.Fatalf("after the late receipt %+v", v)
	}
}

func TestFlagOverdueShipmentsTakesABoundedPage(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{ArrivalGrace: testGrace, OverdueSweepPage: 2})
	caseGTIN, eachGTIN := e.seed(t)
	for range 5 {
		shipAnother(t, e, caseGTIN, eachGTIN)
	}
	e.clock.Advance(testGrace + time.Second)
	ctx := context.Background()
	var per []int
	for range 4 {
		out, err := e.svc.FlagOverdueShipments(ctx)
		if err != nil {
			t.Fatal(err)
		}
		per = append(per, out.Flagged)
	}
	if per[0] != 2 || per[1] != 2 || per[2] != 1 || per[3] != 0 || len(overdueEvents(e)) != 5 {
		t.Fatalf("per pass %v, events %d", per, len(overdueEvents(e)))
	}
}

func TestFlagOverdueShipmentsIgnoresShipmentsNotInTransit(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{ArrivalGrace: testGrace})
	ctx := context.Background()
	caseGTIN, eachGTIN := e.seed(t)
	p := e.plan(t, "CASE_PACKED", 12, caseGTIN, eachGTIN)
	_, _ = e.svc.ConfirmInboundPlan(ctx, p.PlanID)
	sh, _ := e.svc.CreateInboundShipment(ctx, p.PlanID)
	_, _ = e.svc.AddCarton(ctx, addCarton(sh.ShipmentID, "", caseGTIN, 12))
	_, _ = e.svc.LabelShipment(ctx, sh.ShipmentID)
	e.clock.Advance(10 * testGrace)
	if out, err := e.svc.FlagOverdueShipments(ctx); err != nil || out.Flagged != 0 || len(overdueEvents(e)) != 0 {
		t.Fatalf("a labelled shipment was flagged: %+v %v", out, err)
	}
}

// ghostFirst lists a shipment that cannot be loaded ahead of the real ones on
// a pass from the start: a candidate that always fails must not starve the rest.
type ghostFirst struct{ ports.ShipmentRepository }

func (g ghostFirst) ListOverdueCandidates(ctx context.Context, before time.Time, after views.OverdueCandidate, limit int) ([]views.OverdueCandidate, error) {
	if after.ShipmentID == "" {
		return []views.OverdueCandidate{{ShipmentID: "ghost", ShippedAt: time.Unix(0, 0).UTC()}}, nil
	}
	return g.ShipmentRepository.ListOverdueCandidates(ctx, before, after, limit)
}

func TestFlagOverdueShipmentsRotatesPastAFailingCandidate(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{ArrivalGrace: testGrace, OverdueSweepPage: 1})
	shippedShipment(t, e)
	svc := e.withShipments(ghostFirst{e.store.Shipments()}, usecases.Config{ArrivalGrace: testGrace, OverdueSweepPage: 1})
	e.clock.Advance(testGrace + time.Second)
	ctx := context.Background()
	first, err := svc.FlagOverdueShipments(ctx)
	if err != nil || first.Flagged != 0 || first.Skipped != 1 {
		t.Fatalf("first pass %+v %v", first, err)
	}
	second, err := svc.FlagOverdueShipments(ctx)
	if err != nil || second.Flagged != 1 {
		t.Fatalf("second pass %+v %v: the failing candidate starved the page", second, err)
	}
}

func TestFlagOverdueShipmentsDefaultsTheGrace(t *testing.T) {
	e := newEnv(t)
	shippedShipment(t, e)
	e.clock.Advance(inboundshipment.DefaultArrivalGrace)
	if out, _ := e.svc.FlagOverdueShipments(context.Background()); out.Flagged != 0 {
		t.Fatal("flagged at the default grace")
	}
	e.clock.Advance(time.Nanosecond)
	if out, _ := e.svc.FlagOverdueShipments(context.Background()); out.Flagged != 1 {
		t.Fatal("not flagged just after the default grace")
	}
}
