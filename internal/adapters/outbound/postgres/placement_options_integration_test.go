//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/claudioed/seller-inbound/internal/adapters/outbound/postgres"
	"github.com/claudioed/seller-inbound/internal/domain/inboundplan"
	"github.com/claudioed/seller-inbound/internal/domain/network"
	"github.com/claudioed/seller-inbound/internal/testing/pgtest"
)

func splitDraft(t *testing.T, id string) *inboundplan.Plan {
	t.Helper()
	p, err := inboundplan.Create(inboundplan.NewPlan{ID: inboundplan.ID(id), SellerID: "S-1", DestinationID: "ixd-1", Packing: inboundplan.Individual,
		Lines:           []inboundplan.Line{{CatalogItemID: "item-1", GTIN: mustGTIN(t), QtyEaches: 80, UnitVolumeDm3: 2}},
		PlacementOption: inboundplan.NetworkSplit,
		Redistribution:  []inboundplan.RedistributionLine{{NodeID: "fc-a", LineNo: 1, QtyEaches: 20}, {NodeID: "fc-b", LineNo: 1, QtyEaches: 60}},
		SplitLimitKnown: true, CapacityEnforced: true,
		PlacementFeeBasis: &inboundplan.FeeBasis{Basis: "NETWORK_SPLIT", Month: "2026-10", Dm3: 160, NodeIDs: []string{"fc-a", "fc-b"}}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPlanRepoPersistsAReHome: the UPDATE path carries the destination and
// every ADR 0015 fact since ADR 0023, both ways (split -> single -> split).
func TestPlanRepoPersistsAReHome(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewPlanRepo(pgtest.NewPool(t))
	p := splitDraft(t, "pln-rh")
	if err := repo.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := p.ChoosePlacement(inboundplan.Placement{DestinationID: "fc-c", Option: inboundplan.SellerSplit, CapacityEnforced: false}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(ctx, "pln-rh")
	if err != nil {
		t.Fatal(err)
	}
	if sn := got.Snapshot(); sn.DestinationID != "fc-c" || sn.PlacementOption != inboundplan.SellerSplit || len(sn.Redistribution) != 0 ||
		sn.PlacementFeeBasis != nil || sn.SplitLimitKnown || sn.CapacityEnforced || sn.Version != 2 {
		t.Fatalf("single placement not persisted: %+v", sn)
	}
	back := splitDraft(t, "other").Snapshot()
	if err := got.ChoosePlacement(inboundplan.Placement{DestinationID: "ixd-2", Option: inboundplan.NetworkSplit, Redistribution: back.Redistribution,
		SplitLimitKnown: true, FeeBasis: back.PlacementFeeBasis, CapacityEnforced: true}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, got); err != nil {
		t.Fatal(err)
	}
	again, err := repo.Get(ctx, "pln-rh")
	if err != nil || again.DestinationNodeID() != "ixd-2" || !reflect.DeepEqual(again.Redistribution(), back.Redistribution) ||
		again.PlacementFeeBasis() == nil || again.Version() != 3 {
		t.Fatalf("split placement not persisted: %v %+v", err, again.Snapshot())
	}
}

// TestReHomeTransactionRollsBackAsOne: the plan row and the reservation move
// together; a failure after both writes leaves both untouched.
func TestReHomeTransactionRollsBackAsOne(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	plans, capacity, uow := postgres.NewPlanRepo(pool), postgres.NewCapacityRepo(pool), postgres.NewUnitOfWork(pool)
	p := splitDraft(t, "pln-tx")
	if err := plans.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := capacity.Reserve(ctx, "S-1", "2026-10", "ixd-1", 160, t0); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err := uow.Do(ctx, func(ctx context.Context) error {
		if err := capacity.Release(ctx, "S-1", "2026-10", "ixd-1", 160); err != nil {
			return err
		}
		if err := p.ChoosePlacement(inboundplan.Placement{DestinationID: "fc-c", Option: inboundplan.SellerSplit}); err != nil {
			return err
		}
		if err := plans.Save(ctx, p); err != nil {
			return err
		}
		if err := capacity.Reserve(ctx, "S-1", "2026-10", "fc-c", 160, t0); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	got, err := plans.Get(ctx, "pln-tx")
	if err != nil || got.DestinationNodeID() != "ixd-1" || got.Version() != 1 {
		t.Fatalf("the plan moved despite the rollback: %v %+v", err, got.Snapshot())
	}
	if r, _ := capacity.Reserved(ctx, "S-1", "2026-10", "ixd-1"); r != 160 {
		t.Fatalf("old reservation = %d, want 160", r)
	}
	if r, _ := capacity.Reserved(ctx, "S-1", "2026-10", "fc-c"); r != 0 {
		t.Fatalf("new reservation = %d, want 0", r)
	}
}

// TestNodeViewListsOnlyActiveCrossDocks backs the optimized split candidates.
func TestNodeViewListsOnlyActiveCrossDocks(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewNodeViewRepo(pgtest.NewPool(t))
	for _, n := range []network.Node{
		{ID: "ixd-b", Type: network.TypeInboundCrossDock, Status: network.NodeActive, RegionID: "reg-1"},
		{ID: "ixd-a", Type: network.TypeInboundCrossDock, Status: network.NodeActive, RegionID: "reg-1"},
		{ID: "ixd-s", Type: network.TypeInboundCrossDock, Status: network.NodeSuspended, RegionID: "reg-1"},
		{ID: "fc-a", Type: network.TypeFulfillmentCenter, Status: network.NodeActive, RegionID: "reg-1"},
	} {
		if err := repo.Save(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.ActiveCrossDocks(ctx)
	if err != nil || len(got) != 2 || got[0].ID != "ixd-a" || got[1].ID != "ixd-b" {
		t.Fatalf("cross-docks = %+v %v", got, err)
	}
}

// TestNodeViewKeepsSubtypeAndExcludesReserve backs ADR 0024: the subtype
// column round-trips, and neither vendor nor region listings return a RESERVE node.
func TestNodeViewKeepsSubtypeAndExcludesReserve(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewNodeViewRepo(pgtest.NewPool(t))
	for _, n := range []network.Node{
		{ID: "fc-a", Type: network.TypeFulfillmentCenter, Subtype: "SORTABLE", Status: network.NodeActive, Operator: network.OperatorVendor, RegionID: "reg-1"},
		{ID: "fc-r", Type: network.TypeFulfillmentCenter, Subtype: network.SubtypeReserve, Status: network.NodeActive, Operator: network.OperatorVendor, RegionID: "reg-1"},
		{ID: "fc-n", Type: network.TypeFulfillmentCenter, Status: network.NodeActive, Operator: network.OperatorVendor, RegionID: "reg-1"},
	} {
		if err := repo.Save(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.Get(ctx, "fc-r")
	if err != nil || got.Subtype != network.SubtypeReserve {
		t.Fatalf("fc-r = %+v %v", got, err)
	}
	for name, list := range map[string]func() ([]network.Node, error){
		"vendor": func() ([]network.Node, error) { return repo.VendorFulfillmentCenters(ctx) },
		"region": func() ([]network.Node, error) { return repo.RegionFulfillmentCenters(ctx, "reg-1") },
	} {
		nodes, err := list()
		if err != nil || len(nodes) != 2 || nodes[0].ID != "fc-a" || nodes[1].ID != "fc-n" {
			t.Fatalf("%s FCs = %+v %v, want fc-a and fc-n", name, nodes, err)
		}
	}
}
