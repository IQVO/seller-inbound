package usecases_test

// The sweep outcomes of ADR 0025 beyond the happy path: a lost version race, a
// receipt landing between the list and the load, a candidate not overdue yet at
// load time (all skipped silently), and a failure behind the cursor retried.

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
)

// saveFails makes Save fail with err for the listed ids, n times each.
type saveFails struct {
	ports.ShipmentRepository
	err error
	ids map[string]int
}

func (f *saveFails) Save(ctx context.Context, sh *inboundshipment.Shipment) error {
	if n := f.ids[string(sh.ID())]; n > 0 {
		f.ids[string(sh.ID())] = n - 1
		return f.err
	}
	return f.ShipmentRepository.Save(ctx, sh)
}

// listThen runs hook after the real list and before the sweep loads the rows,
// or returns fixed when it is set.
type listThen struct {
	ports.ShipmentRepository
	hook  func()
	fixed []views.OverdueCandidate
}

func (l listThen) ListOverdueCandidates(ctx context.Context, b time.Time, a views.OverdueCandidate, n int) ([]views.OverdueCandidate, error) {
	if l.fixed != nil {
		return l.fixed, nil
	}
	out, err := l.ShipmentRepository.ListOverdueCandidates(ctx, b, a, n)
	if l.hook != nil {
		l.hook()
	}
	return out, err
}

// A replica that lost the version race skips the row: no error, no event.
func TestFlagOverdueShipmentsSkipsAConcurrentUpdate(t *testing.T) {
	cfg := usecases.Config{ArrivalGrace: testGrace}
	e := newEnvCfg(t, cfg)
	shp, _, _ := shippedShipment(t, e)
	svc := e.withShipments(&saveFails{e.store.Shipments(), ports.ErrConcurrentUpdate, map[string]int{shp: 1}}, cfg)
	e.clock.Advance(testGrace + time.Second)
	out, err := svc.FlagOverdueShipments(context.Background())
	if err != nil || out.Flagged != 0 || out.Skipped != 1 || len(overdueEvents(e)) != 0 {
		t.Fatalf("lost race: %+v %v events %d, want a silent skip", out, err, len(overdueEvents(e)))
	}
}

// The receipt lands between the list and the load: the receipt wins, the sweep
// skips without an error and raises no overdue event for a received shipment.
func TestFlagOverdueShipmentsSkipsAShipmentReceivedAfterTheList(t *testing.T) {
	cfg := usecases.Config{ArrivalGrace: testGrace}
	e := newEnvCfg(t, cfg)
	ctx := context.Background()
	shp, carton, g := shippedShipment(t, e)
	e.clock.Advance(testGrace + time.Second)
	receive := func() {
		in := requests.InboundReceipt{ShipmentID: shp, NodeID: "n-1", ReceivedAt: e.clock.Now(), Cartons: []requests.ReceiptCarton{
			{SSCC: carton, Status: "RECEIVED", Items: []requests.ReceiptItem{{GTIN: g, QtyEaches: 12}}}}}
		if err := e.svc.ApplyInboundReceipt(ctx, "rcpt-race", in); err != nil {
			t.Fatal(err)
		}
	}
	svc := e.withShipments(listThen{ShipmentRepository: e.store.Shipments(), hook: receive}, cfg)
	out, err := svc.FlagOverdueShipments(ctx)
	if err != nil || out.Flagged != 0 || out.Skipped != 1 || len(overdueEvents(e)) != 0 {
		t.Fatalf("received under the sweep: %+v %v events %d", out, err, len(overdueEvents(e)))
	}
	if v, _ := e.svc.GetInboundShipment(ctx, shp); v.State != "CLOSED" || !v.ArrivalOverdueAt.IsZero() {
		t.Fatalf("view %+v", v)
	}
}

// A candidate whose expected arrival has not passed by the load is a skip.
func TestFlagOverdueShipmentsSkipsANotYetOverdueCandidate(t *testing.T) {
	cfg := usecases.Config{ArrivalGrace: testGrace}
	e := newEnvCfg(t, cfg)
	shp, _, _ := shippedShipment(t, e)
	svc := e.withShipments(listThen{ShipmentRepository: e.store.Shipments(),
		fixed: []views.OverdueCandidate{{ShipmentID: shp, ShippedAt: e.clock.Now()}}}, cfg)
	if out, err := svc.FlagOverdueShipments(context.Background()); err != nil || out.Skipped != 1 {
		t.Fatalf("not overdue yet: %+v %v", out, err)
	}
}

// A transient failure on a row before the cursor is retried once a short page
// sends the cursor back to the start.
func TestFlagOverdueShipmentsRetriesAFailureBehindTheCursor(t *testing.T) {
	cfg := usecases.Config{ArrivalGrace: testGrace, OverdueSweepPage: 2}
	e := newEnvCfg(t, cfg)
	caseGTIN, eachGTIN := e.seed(t)
	ids := []string{shipAnother(t, e, caseGTIN, eachGTIN), shipAnother(t, e, caseGTIN, eachGTIN), shipAnother(t, e, caseGTIN, eachGTIN)}
	sort.Strings(ids)
	svc := e.withShipments(&saveFails{e.store.Shipments(), errors.New("transient"), map[string]int{ids[0]: 1}}, cfg)
	e.clock.Advance(testGrace + time.Second)
	ctx := context.Background()
	var per []int
	for range 3 {
		out, _ := svc.FlagOverdueShipments(ctx)
		per = append(per, out.Flagged)
	}
	if per[0] != 1 || per[1] != 1 || per[2] != 1 || len(overdueEvents(e)) != 3 {
		t.Fatalf("per pass %v events %d: the failed row behind the cursor was never retried", per, len(overdueEvents(e)))
	}
}
