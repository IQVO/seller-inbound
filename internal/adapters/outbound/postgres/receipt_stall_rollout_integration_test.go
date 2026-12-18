//go:build integration

package postgres_test

// During a rolling update the previous image keeps writing shipments after
// migration 0012 ran, with its UPDATE that sets neither last_receipt_at nor
// receipt_stalled_at (ADR 0026). Such rows stay loadable and the stalled
// receipt sweep still sees them.

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	outboundkafka "github.com/claudioed/seller-inbound/internal/adapters/outbound/kafka"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/memory"
	"github.com/claudioed/seller-inbound/internal/adapters/outbound/postgres"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/domain/inboundplan"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
	"github.com/claudioed/seller-inbound/internal/domain/shared/gs1"
	"github.com/claudioed/seller-inbound/internal/testing/pgtest"
)

// legacyUpdate is the shipment UPDATE of the image before migration 0012.
const legacyUpdate = `
	UPDATE inbound_shipments SET state = $2, cartons = $3, unexpected = $4, discrepant = $5, labelled_at = $6, shipped_at = $7, received_at = $8, version = $9, arrival_overdue_at = $11
	WHERE shipment_id = $1 AND version = $10`

var rolloutT0 = time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)

// execFunc runs one statement on the test database and returns the rows it touched.
type execFunc func(sql string, args ...any) int64

func legacySave(t *testing.T, exec execFunc, sh *inboundshipment.Shipment) {
	t.Helper()
	s := sh.Snapshot()
	cartons, err := postgres.EncodeCartons(s.Cartons)
	must(t, err)
	unexpected, err := json.Marshal(append([]string{}, s.Unexpected...))
	must(t, err)
	if n := exec(legacyUpdate, string(s.ID), string(s.State), cartons, unexpected, s.Discrepant,
		nullable(s.LabelledAt), nullable(s.ShippedAt), nullable(s.ReceivedAt), s.Version, s.Version-1, nullable(s.ArrivalOverdueAt)); n != 1 {
		t.Fatalf("legacy update touched %d rows", n)
	}
}

func nullable(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func rolloutSSCC(t *testing.T, serial string) string {
	t.Helper()
	s, err := gs1.NewSSCC("0061414100000" + serial)
	must(t, err)
	return s.String()
}

// shippedTwoCartons saves, with this image, a SHIPPED shipment of two cartons.
func shippedTwoCartons(t *testing.T, repo *postgres.ShipmentRepo) *inboundshipment.Shipment {
	t.Helper()
	ctx := context.Background()
	s, err := inboundshipment.Create(inboundshipment.NewShipment{ID: "shp-roll", PlanID: "pln-1", SellerID: "S-1", NodeID: "n-1"}, rolloutT0)
	must(t, err)
	must(t, repo.Save(ctx, s))
	g, err := gs1.NewGTIN("0614141000012")
	must(t, err)
	rules := inboundshipment.CartonRules{PlanRules: inboundshipment.PlanRules{PlanQty: map[string]int{"item-1": 100}, Packing: inboundplan.Individual},
		CaseUnits: func(string, string) (int, bool) { return 0, false }}
	for _, serial := range []string{"7001", "7002"} {
		_, err = s.AddCarton(inboundshipment.NewCarton{SSCC: rolloutSSCC(t, serial), Contents: []inboundshipment.Content{{CatalogItemID: "item-1", GTIN: g.String(), QtyEaches: 5}},
			GrossWeightG: 1000, Dims: inboundshipment.Dims{L: 10, W: 10, H: 10}}, rules)
		must(t, err)
		must(t, repo.Save(ctx, s))
	}
	_, err = s.Label(inboundshipment.PlanRules{}, rolloutT0)
	must(t, err)
	must(t, repo.Save(ctx, s))
	_, err = s.Ship(rolloutT0.Add(time.Hour))
	must(t, err)
	must(t, repo.Save(ctx, s))
	return s
}

func receipt(t *testing.T, serial string, at time.Time) inboundshipment.Receipt {
	t.Helper()
	return inboundshipment.Receipt{NodeID: "n-1", ReceivedAt: at, Cartons: []inboundshipment.ReceiptCarton{
		{SSCC: rolloutSSCC(t, serial), Status: inboundshipment.StatusReceived}}}
}

// A shipment the previous image moved to RECEIVING has no lastReceiptAt: it
// loads, and the stalled receipt sweep starts its clock and flags it after a
// full grace.
func TestAShipmentTheOldImageMovedToReceivingLoadsAndIsSwept(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	exec := func(sql string, args ...any) int64 {
		tag, err := pool.Exec(ctx, sql, args...)
		must(t, err)
		return tag.RowsAffected()
	}
	repo := postgres.NewShipmentRepo(pool)
	s := shippedTwoCartons(t, repo)
	_, err := s.RecordReceipt(receipt(t, "7001", rolloutT0.Add(2*time.Hour)), rolloutT0.Add(2*time.Hour))
	must(t, err)
	legacySave(t, exec, s)

	got, err := repo.Get(ctx, "shp-roll")
	if err != nil || got.State() != inboundshipment.Receiving || !got.LastReceiptAt().IsZero() {
		t.Fatalf("legacy RECEIVING row: %v", err)
	}
	const grace = 48 * time.Hour
	clock := memory.NewClock(rolloutT0.Add(3 * time.Hour))
	svc := usecases.New(usecases.Deps{UoW: postgres.NewUnitOfWork(pool), Shipments: repo, Clock: clock,
		Outbox: postgres.NewEventOutbox(postgres.NewOutboxRepo(pool), outboundkafka.NewEncoder())},
		usecases.Config{Logger: slog.New(slog.DiscardHandler), ArrivalGrace: 10 * grace, ReceiptStallGrace: grace})
	if out, err := svc.FlagOverdueShipments(ctx); err != nil || out.Flagged != 0 {
		t.Fatalf("first pass starts the clock, flags nothing: %+v %v", out, err)
	}
	healed, err := repo.Get(ctx, "shp-roll")
	if err != nil || !healed.LastReceiptAt().Equal(clock.Now()) {
		t.Fatalf("the first pass did not start the receipt clock: %v %v", err, healed.LastReceiptAt())
	}
	clock.Advance(grace + time.Second)
	if out, err := svc.FlagOverdueShipments(ctx); err != nil || out.Flagged != 1 {
		t.Fatalf("after the grace: %+v %v", out, err)
	}
	if stalled, err := repo.Get(ctx, "shp-roll"); err != nil || stalled.ReceiptStalledAt().IsZero() {
		t.Fatalf("not flagged stalled: %v", err)
	}
}

// A stalled shipment the previous image closed keeps receipt_stalled_at: it
// loads as a closed shipment that is not stalled.
func TestAStalledShipmentTheOldImageClosedLoads(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	exec := func(sql string, args ...any) int64 {
		tag, err := pool.Exec(ctx, sql, args...)
		must(t, err)
		return tag.RowsAffected()
	}
	repo := postgres.NewShipmentRepo(pool)
	s := shippedTwoCartons(t, repo)
	_, err := s.RecordReceipt(receipt(t, "7001", rolloutT0.Add(2*time.Hour)), rolloutT0.Add(2*time.Hour))
	must(t, err)
	must(t, repo.Save(ctx, s))
	_, err = s.MarkReceiptStalled(time.Hour, rolloutT0.Add(4*time.Hour))
	must(t, err)
	must(t, repo.Save(ctx, s))
	_, err = s.RecordReceipt(receipt(t, "7002", rolloutT0.Add(5*time.Hour)), rolloutT0.Add(5*time.Hour))
	must(t, err)
	if s.State() != inboundshipment.Closed {
		t.Fatalf("state %s", s.State())
	}
	legacySave(t, exec, s)
	var stalledInDB bool
	must(t, pool.QueryRow(ctx, `SELECT receipt_stalled_at IS NOT NULL FROM inbound_shipments WHERE shipment_id = 'shp-roll'`).Scan(&stalledInDB))
	if !stalledInDB {
		t.Fatal("the legacy write was expected to leave receipt_stalled_at set")
	}
	got, err := repo.Get(ctx, "shp-roll")
	if err != nil || got.State() != inboundshipment.Closed || !got.ReceiptStalledAt().IsZero() {
		t.Fatalf("legacy CLOSED row with a stall: %v", err)
	}
}

// A receipt whose shipment was loaded before the sweep started its clock, and
// that only repeats an answer, still saves after the clock start (it bumps no
// version, so no concurrency conflict) and leaves the row with a clock.
func TestAReceiptLoadedBeforeTheClockStartSavesAndKeepsAClock(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	exec := func(sql string, args ...any) int64 {
		tag, err := pool.Exec(ctx, sql, args...)
		must(t, err)
		return tag.RowsAffected()
	}
	repo := postgres.NewShipmentRepo(pool)
	s := shippedTwoCartons(t, repo)
	_, err := s.RecordReceipt(receipt(t, "7001", rolloutT0.Add(2*time.Hour)), rolloutT0.Add(2*time.Hour))
	must(t, err)
	legacySave(t, exec, s)

	loaded, err := repo.Get(ctx, "shp-roll")
	must(t, err)
	startAt := rolloutT0.Add(3 * time.Hour)
	if n, err := repo.StartReceiptClocks(ctx, startAt, 10); err != nil || n != 1 {
		t.Fatalf("clock start: %d %v", n, err)
	}
	repeatAt := rolloutT0.Add(4 * time.Hour)
	_, err = loaded.RecordReceipt(receipt(t, "7001", repeatAt), repeatAt)
	must(t, err)
	if err := repo.Save(ctx, loaded); err != nil {
		t.Fatalf("a receipt loaded before the clock start does not save: %v", err)
	}
	got, err := repo.Get(ctx, "shp-roll")
	must(t, err)
	if !got.LastReceiptAt().Equal(repeatAt) {
		t.Fatalf("last receipt %v, want %v", got.LastReceiptAt(), repeatAt)
	}
	if n, err := repo.StartReceiptClocks(ctx, startAt.Add(time.Hour), 10); err != nil || n != 0 {
		t.Fatalf("a second clock start touched %d rows (%v)", n, err)
	}
}
