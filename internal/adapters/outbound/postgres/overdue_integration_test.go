//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/postgres"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
	"github.com/claudioed/seller-inbound/internal/testing/pgtest"
)

// base is a day after the shipments are created, so labelling and shipping
// around it keep the instants in order.
var base = t0.Add(24 * time.Hour)

// shipAt saves a shipment of one carton shipped at the given instant.
func shipAt(t *testing.T, repo *postgres.ShipmentRepo, id, serial string, at time.Time) *inboundshipment.Shipment {
	t.Helper()
	s := newShipment(t, repo, id, mustSSCC(t, serial))
	save := func() {
		t.Helper()
		if err := repo.Save(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	save()
	if _, err := s.Label(inboundshipment.PlanRules{}, at.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	save()
	if _, err := s.Ship(at); err != nil {
		t.Fatal(err)
	}
	save()
	return s
}

func candidateIDs(cs []views.OverdueCandidate) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.ShipmentID
	}
	return out
}

// TestShipmentRepoKeepsTheArrivalOverdueInstant: arrival_overdue_at survives
// the round trip and a flagged shipment saves under the version rule (ADR 0025).
func TestShipmentRepoKeepsTheArrivalOverdueInstant(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewShipmentRepo(pgtest.NewPool(t))
	s := shipAt(t, repo, "shp-1", "0001", base)
	got, err := repo.Get(ctx, "shp-1")
	if err != nil || !got.ArrivalOverdueAt().IsZero() {
		t.Fatalf("fresh shipment: %v %v", err, got.ArrivalOverdueAt())
	}
	detected := base.Add(121 * time.Hour)
	if _, err := s.MarkArrivalOverdue(120*time.Hour, detected); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get(ctx, "shp-1")
	if err != nil || !got.ArrivalOverdueAt().Equal(detected) || got.State() != inboundshipment.Shipped || got.Version() != s.Version() {
		t.Fatalf("flagged shipment: %v overdueAt %v state %s v%d", err, got.ArrivalOverdueAt(), got.State(), got.Version())
	}
}

// TestShipmentRepoListsOverdueCandidatesByKeyset: only SHIPPED, never-flagged
// shipments that shipped strictly before the bound, ordered by (shippedAt, id),
// paged strictly after the cursor and bounded by the limit.
func TestShipmentRepoListsOverdueCandidatesByKeyset(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewShipmentRepo(pgtest.NewPool(t))
	seedOverdueCandidates(t, repo)
	bound := base.Add(2 * time.Hour)
	all, err := repo.ListOverdueCandidates(ctx, bound, views.OverdueCandidate{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if ids := candidateIDs(all); len(ids) != 3 || ids[0] != "shp-a" || ids[1] != "shp-b" || ids[2] != "shp-c" {
		t.Fatalf("candidates %v, want [shp-a shp-b shp-c]", ids)
	}
	if !all[0].ShippedAt.Equal(base) || all[0].ShippedAt.Location() != time.UTC {
		t.Fatalf("shippedAt %v", all[0].ShippedAt)
	}
	first, err := repo.ListOverdueCandidates(ctx, bound, views.OverdueCandidate{}, 2)
	if err != nil || len(first) != 2 {
		t.Fatalf("bounded page %v %v", candidateIDs(first), err)
	}
	next, err := repo.ListOverdueCandidates(ctx, bound, first[1], 2)
	if ids := candidateIDs(next); err != nil || len(ids) != 1 || ids[0] != "shp-c" {
		t.Fatalf("next page %v %v, want [shp-c]", ids, err)
	}
}

// seedOverdueCandidates saves shp-a and shp-b shipped at base, shp-c an hour
// later, shp-late exactly at base+2h (the bound: excluded), shp-flagged already
// flagged, and a DRAFT shipment.
func seedOverdueCandidates(t *testing.T, repo *postgres.ShipmentRepo) {
	t.Helper()
	ctx := context.Background()
	shipAt(t, repo, "shp-b", "0001", base)
	shipAt(t, repo, "shp-a", "0002", base)
	shipAt(t, repo, "shp-c", "0003", base.Add(time.Hour))
	shipAt(t, repo, "shp-late", "0004", base.Add(2*time.Hour))
	flagged := shipAt(t, repo, "shp-flagged", "0005", base.Add(-time.Hour))
	if _, err := flagged.MarkArrivalOverdue(time.Minute, base); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, flagged); err != nil {
		t.Fatal(err)
	}
	draft := newShipment(t, repo, "shp-draft", mustSSCC(t, "0006"))
	if err := repo.Save(ctx, draft); err != nil {
		t.Fatal(err)
	}
}
