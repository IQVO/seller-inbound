// Package overduecontract is THE contract of the overdue sweep's repository
// reads (ADR 0025): ShipmentRepository.ListOverdueCandidates and the
// arrivalOverdueAt round trip. One suite, run against the in-memory twin
// (memory/overdue_contract_test.go) and against real Postgres
// (postgres/overdue_integration_test.go), so the twin cannot drift.
package overduecontract

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/inboundplan"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
	"github.com/claudioed/seller-inbound/internal/domain/shared/gs1"
)

// Env is one EMPTY store behind the shipment repository.
type Env struct {
	Shipments ports.ShipmentRepository
}

var (
	ctx     = context.Background()
	created = time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	// base is a day after creation, so labelling and shipping around it keep
	// the instants in order.
	base = created.Add(24 * time.Hour)
)

// Run drives every case against a fresh Env.
func Run(t *testing.T, newEnv func(t *testing.T) Env) {
	t.Run("arrivalOverdueAt round-trips and a flagged shipment saves", func(t *testing.T) { roundTrip(t, newEnv(t).Shipments) })
	t.Run("candidates are SHIPPED, unflagged, strictly before the bound, by (shippedAt, id)", func(t *testing.T) {
		keyset(t, newEnv(t).Shipments)
	})
	t.Run("a cursor inside a shippedAt tie resumes at the next id", func(t *testing.T) { cursorInsideATie(t, newEnv(t).Shipments) })
	runStalled(t, newEnv)
	runReceiptClocks(t, newEnv)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func sscc(t *testing.T, serial string) string {
	t.Helper()
	s, err := gs1.NewSSCC("0061414100000" + serial)
	must(t, err)
	return s.String()
}

// draft saves a DRAFT shipment with one carton.
func draft(t *testing.T, repo ports.ShipmentRepository, id, serial string) *inboundshipment.Shipment {
	t.Helper()
	s, err := inboundshipment.Create(inboundshipment.NewShipment{ID: inboundshipment.ID(id), PlanID: "pln-1", SellerID: "S-1", NodeID: nodeID}, created)
	must(t, err)
	must(t, repo.Save(ctx, s))
	g, err := gs1.NewGTIN("0614141000012")
	must(t, err)
	rules := inboundshipment.CartonRules{PlanRules: inboundshipment.PlanRules{PlanQty: map[string]int{"item-1": 100}, Packing: inboundplan.Individual},
		CaseUnits: func(string, string) (int, bool) { return 0, false }}
	_, err = s.AddCarton(inboundshipment.NewCarton{SSCC: sscc(t, serial), Contents: []inboundshipment.Content{{CatalogItemID: "item-1", GTIN: g.String(), QtyEaches: 5}},
		GrossWeightG: 1000, Dims: inboundshipment.Dims{L: 10, W: 10, H: 10}}, rules)
	must(t, err)
	must(t, repo.Save(ctx, s))
	return s
}

// shipAt saves a shipment of one carton shipped at the given instant.
func shipAt(t *testing.T, repo ports.ShipmentRepository, id, serial string, at time.Time) *inboundshipment.Shipment {
	t.Helper()
	s := draft(t, repo, id, serial)
	_, err := s.Label(inboundshipment.PlanRules{}, at.Add(-time.Minute))
	must(t, err)
	must(t, repo.Save(ctx, s))
	_, err = s.Ship(at)
	must(t, err)
	must(t, repo.Save(ctx, s))
	return s
}

func ids(cs []views.OverdueCandidate) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.ShipmentID
	}
	return out
}

func wantIDs(t *testing.T, what string, got []views.OverdueCandidate, err error, want ...string) {
	t.Helper()
	g := ids(got)
	if err != nil || len(g) != len(want) {
		t.Fatalf("%s: %v (%v), want %v", what, g, err, want)
	}
	for i := range want {
		if g[i] != want[i] {
			t.Fatalf("%s: %v, want %v", what, g, want)
		}
	}
}

func roundTrip(t *testing.T, repo ports.ShipmentRepository) {
	s := shipAt(t, repo, "shp-1", "0001", base)
	got, err := repo.Get(ctx, "shp-1")
	if err != nil || !got.ArrivalOverdueAt().IsZero() {
		t.Fatalf("fresh shipment: %v %v", err, got.ArrivalOverdueAt())
	}
	detected := base.Add(121 * time.Hour)
	_, err = s.MarkArrivalOverdue(120*time.Hour, detected)
	must(t, err)
	must(t, repo.Save(ctx, s))
	got, err = repo.Get(ctx, "shp-1")
	if err != nil || !got.ArrivalOverdueAt().Equal(detected) || got.State() != inboundshipment.Shipped || got.Version() != s.Version() {
		t.Fatalf("flagged shipment: %v overdueAt %v state %s v%d", err, got.ArrivalOverdueAt(), got.State(), got.Version())
	}
}

// seed saves shp-a and shp-b shipped at base, shp-c an hour later, shp-late
// exactly at base+2h (the bound: excluded), shp-flagged already flagged, and a
// DRAFT shipment.
func seed(t *testing.T, repo ports.ShipmentRepository) {
	t.Helper()
	shipAt(t, repo, "shp-b", "0001", base)
	shipAt(t, repo, "shp-a", "0002", base)
	shipAt(t, repo, "shp-c", "0003", base.Add(time.Hour))
	shipAt(t, repo, "shp-late", "0004", base.Add(2*time.Hour))
	flagged := shipAt(t, repo, "shp-flagged", "0005", base.Add(-time.Hour))
	_, err := flagged.MarkArrivalOverdue(time.Minute, base)
	must(t, err)
	must(t, repo.Save(ctx, flagged))
	draft(t, repo, "shp-draft", "0006")
}

func keyset(t *testing.T, repo ports.ShipmentRepository) {
	seed(t, repo)
	bound := base.Add(2 * time.Hour)
	all, err := repo.ListOverdueCandidates(ctx, bound, views.OverdueCandidate{}, 10)
	wantIDs(t, "all candidates", all, err, "shp-a", "shp-b", "shp-c")
	if !all[0].Since.Equal(base) || all[0].Since.Location() != time.UTC {
		t.Fatalf("shippedAt %v", all[0].Since)
	}
	first, err := repo.ListOverdueCandidates(ctx, bound, views.OverdueCandidate{}, 2)
	wantIDs(t, "bounded page", first, err, "shp-a", "shp-b")
	next, err := repo.ListOverdueCandidates(ctx, bound, first[1], 2)
	wantIDs(t, "next page", next, err, "shp-c")
}

func cursorInsideATie(t *testing.T, repo ports.ShipmentRepository) {
	shipAt(t, repo, "shp-c", "0011", base)
	shipAt(t, repo, "shp-a", "0012", base)
	shipAt(t, repo, "shp-b", "0013", base)
	bound := base.Add(time.Hour)
	first, err := repo.ListOverdueCandidates(ctx, bound, views.OverdueCandidate{}, 1)
	wantIDs(t, "first", first, err, "shp-a")
	rest, err := repo.ListOverdueCandidates(ctx, bound, first[0], 10)
	wantIDs(t, "after shp-a in the tie", rest, err, "shp-b", "shp-c")
}
