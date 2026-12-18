package usecases_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
)

// untimedReceiving moves a shipped shipment to RECEIVING the way an image
// before ADR 0026 saves it: no lastReceiptAt.
func untimedReceiving(t *testing.T, e *env) string {
	t.Helper()
	ctx := context.Background()
	shp, _, _ := shippedShipment(t, e)
	sh, err := e.store.Shipments().Get(ctx, inboundshipment.ID(shp))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sh.RecordReceipt(inboundshipment.Receipt{NodeID: "n-1", ReceivedAt: e.clock.Now(), Cartons: []inboundshipment.ReceiptCarton{
		{SSCC: sscc(t, "9999"), Status: inboundshipment.StatusUnexpected}}}, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	snap := sh.Snapshot()
	snap.LastReceiptAt = time.Time{}
	untimed, err := inboundshipment.Restore(snap)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.Shipments().Save(ctx, untimed); err != nil {
		t.Fatal(err)
	}
	return shp
}

func TestFlagOverdueShipmentsStartsTheReceiptClockOfAnUntimedShipment(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{ArrivalGrace: 10 * testStallGrace, ReceiptStallGrace: testStallGrace})
	ctx := context.Background()
	shp := untimedReceiving(t, e)
	e.clock.Advance(100 * testStallGrace)
	started := e.clock.Now()
	if out, err := e.svc.FlagOverdueShipments(ctx); err != nil || out.Flagged != 0 {
		t.Fatalf("the pass that starts the clock flags nothing: %+v %v", out, err)
	}
	if v, _ := e.svc.GetInboundShipment(ctx, shp); !v.LastReceiptAt.Equal(started) || !v.ReceiptStalledAt.IsZero() {
		t.Fatalf("clock not started at the pass: %+v", v)
	}
	e.clock.Advance(testStallGrace)
	if out, err := e.svc.FlagOverdueShipments(ctx); err != nil || out.Flagged != 0 {
		t.Fatalf("at the grace: %+v %v", out, err)
	}
	e.clock.Advance(time.Nanosecond)
	if out, err := e.svc.FlagOverdueShipments(ctx); err != nil || out.Flagged != 1 || len(stalledEvents(e)) != 1 {
		t.Fatalf("after a full grace: %+v %v", out, err)
	}
}

// clocksFail fails the receipt clock start and counts the stalled page reads.
type clocksFail struct {
	ports.ShipmentRepository
	err   error
	limit *int
}

func (c clocksFail) StartReceiptClocks(_ context.Context, _ time.Time, limit int) (int, error) {
	*c.limit = limit
	return 0, c.err
}

func TestAFailingReceiptClockStartIsReportedAndTheSweepGoesOn(t *testing.T) {
	cfg := usecases.Config{ArrivalGrace: testGrace, ReceiptStallGrace: testStallGrace, OverdueSweepPage: 7}
	e := newEnvCfg(t, cfg)
	shippedShipment(t, e)
	e.clock.Advance(testGrace + time.Second)
	boom := errors.New("clock start down")
	var limit int
	out, err := e.withShipments(clocksFail{ShipmentRepository: e.store.Shipments(), err: boom, limit: &limit}, cfg).FlagOverdueShipments(context.Background())
	if !errors.Is(err, boom) || out.Flagged != 1 || limit != 7 {
		t.Fatalf("failing clock start: %+v %v limit %d, want the error, the in-transit flag and the page bound", out, err, limit)
	}
}
