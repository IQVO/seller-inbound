// Package fastassortmentcontract is THE contract of the fast-assortment ports
// (ADR 0020): FastAssortmentPlans and AssortmentFacts, plus the node's fast
// volume in the node view. One suite, run against the in-memory doubles
// (memory/fastassortment_contract_test.go) and against real Postgres
// (postgres/fastassortment_integration_test.go), so the doubles cannot drift.
package fastassortmentcontract

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/fastassortment"
	"github.com/claudioed/seller-inbound/internal/domain/network"
)

// Env is one EMPTY store behind the ports the suite drives.
type Env struct {
	Plans  ports.FastAssortmentPlans
	Facts  ports.AssortmentFacts
	Nodes  ports.NodeViewRepository
	Demand ports.DemandHeatView
}

const (
	fcA   = "fc-a"
	plan2 = "fap-2"
	east  = "reg-east"
	item1 = "itm-1"
	item2 = "itm-2"
	plan1 = "fap-1"
	plan4 = "fap-4"
	asg1  = "as-1"
	fcW   = "fc-w"
	ord1  = "ord-1"
)

var (
	ctx = context.Background()
	t0  = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
)

// Run runs every case against a fresh Env from newEnv.
func Run(t *testing.T, newEnv func(t *testing.T) Env) {
	t.Run("plan round-trips, supersedes and refuses a stale save", func(t *testing.T) { planLifecycle(t, newEnv(t)) })
	t.Run("latest and list are newest first, keyset paged, per node", func(t *testing.T) { planReads(t, newEnv(t)) })
	t.Run("region item demand sums per item inside the window", func(t *testing.T) { regionItemDemand(t, newEnv(t)) })
	t.Run("order lines hold every line of the orders touching the region", func(t *testing.T) { orderLines(t, newEnv(t)) })
	t.Run("a re-release replaces the order id and a cancel removes the lines", func(t *testing.T) { reRelease(t, newEnv(t)) })
	t.Run("item volumes keep the latest declaration", func(t *testing.T) { itemVolumes(t, newEnv(t)) })
	t.Run("the node view keeps the fast assortment volume", func(t *testing.T) { nodeVolume(t, newEnv(t)) })
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func plan(t *testing.T, id, node string, at time.Time) *fastassortment.Plan {
	t.Helper()
	p, _, err := fastassortment.Compute(fastassortment.NewPlan{ID: fastassortment.ID(id), NodeID: node, RegionID: east, VolumeDm3: 100,
		CoverDays: 7, Basis: fastassortment.BasisHeat, UnknownVolumeItems: 1, SpreadOrders: 2,
		Items: []fastassortment.PickedItem{{Rank: 1, CatalogItemID: item1, CoverUnits: 10, FootprintDm3: 40, CompletedOrders: 2, Score: 16},
			{Rank: 2, CatalogItemID: item2, CoverUnits: 5, FootprintDm3: 60, Score: 5}}}, at)
	must(t, err)
	return p
}

func planLifecycle(t *testing.T, env Env) {
	p := plan(t, plan1, fcA, t0)
	must(t, env.Plans.Save(ctx, p))
	got, err := env.Plans.Get(ctx, plan1)
	must(t, err)
	if !reflect.DeepEqual(got.Snapshot(), p.Snapshot()) {
		t.Fatalf("round trip: %+v != %+v", got.Snapshot(), p.Snapshot())
	}
	if _, err := env.Plans.Get(ctx, "fap-x"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("miss: %v, want ErrNotFound", err)
	}
	if err := env.Plans.Save(ctx, plan(t, plan1, fcA, t0)); !errors.Is(err, ports.ErrConcurrentUpdate) {
		t.Fatalf("a second create of the same id: %v, want ErrConcurrentUpdate", err)
	}
	stale, _ := env.Plans.Get(ctx, plan1)
	must(t, got.Supersede(t0.Add(time.Hour)))
	must(t, env.Plans.Save(ctx, got))
	must(t, stale.Supersede(t0.Add(2*time.Hour)))
	if err := env.Plans.Save(ctx, stale); !errors.Is(err, ports.ErrConcurrentUpdate) {
		t.Fatalf("a stale save: %v, want ErrConcurrentUpdate", err)
	}
	again, _ := env.Plans.Get(ctx, plan1)
	if s := again.Snapshot(); s.State != fastassortment.Superseded || s.Version != 2 || !s.SupersededAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("superseded plan = %+v", s)
	}
}

func planReads(t *testing.T, env Env) {
	if _, err := env.Plans.LatestOf(ctx, fcA); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("no plan yet: %v, want ErrNotFound", err)
	}
	for _, p := range []*fastassortment.Plan{plan(t, plan1, fcA, t0), plan(t, plan2, fcA, t0.Add(time.Hour)),
		plan(t, "fap-3", "fc-b", t0.Add(2*time.Hour)), plan(t, plan4, fcA, t0.Add(time.Hour))} {
		must(t, env.Plans.Save(ctx, p))
	}
	latest, err := env.Plans.LatestOf(ctx, fcA)
	must(t, err)
	if latest.ID() != plan4 { // same instant as fap-2: the higher id is newer
		t.Fatalf("latest = %s, want fap-4", latest.ID())
	}
	ids := func(node string, after time.Time, afterID string, limit int) []string {
		list, err := env.Plans.List(ctx, node, after, afterID, limit)
		must(t, err)
		out := []string{}
		for _, p := range list {
			out = append(out, string(p.ID()))
		}
		return out
	}
	eq := func(got, want []string) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	eq(ids(fcA, time.Time{}, "", 10), []string{plan4, plan2, plan1})
	eq(ids("", time.Time{}, "", 10), []string{"fap-3", plan4, plan2, plan1})
	eq(ids(fcA, time.Time{}, "", 2), []string{plan4, plan2})
	eq(ids(fcA, t0.Add(time.Hour), plan2, 10), []string{plan1})
	eq(ids("fc-none", time.Time{}, "", 10), []string{})
}

func node(t *testing.T, env Env, id, region string) {
	t.Helper()
	n, err := network.Node{}.Registered(id, network.TypeFulfillmentCenter, network.OperatorVendor, region)
	must(t, err)
	must(t, env.Nodes.Save(ctx, n.Activated(id)))
}

type rel struct {
	assignment string
	group      int
	node       string
	at         time.Time
	lines      []network.ReleaseLine
}

func release(t *testing.T, env Env, r rel) {
	t.Helper()
	must(t, env.Demand.RecordDemand(ctx, network.DemandRelease{AssignmentID: r.assignment, GroupNo: r.group, NodeID: r.node,
		ReleasedAt: r.at, Lines: r.lines}))
}

func l(no int, item string, qty int, order string) network.ReleaseLine {
	return network.ReleaseLine{LineNo: no, CatalogItemID: item, Quantity: qty, OrderID: order}
}

func seedOrders(t *testing.T, env Env) {
	node(t, env, fcA, east)
	node(t, env, "fc-b", east)
	node(t, env, fcW, "reg-west")
	in := t0.Add(-24 * time.Hour)
	release(t, env, rel{asg1, 1, fcA, in, []network.ReleaseLine{l(1, item1, 5, ord1), l(2, item2, 1, ord1)}})
	release(t, env, rel{"as-2", 1, "fc-b", in, []network.ReleaseLine{l(1, item1, 7, "ord-2")}})
	release(t, env, rel{"as-3", 1, fcW, in, []network.ReleaseLine{l(1, "itm-3", 4, ord1)}})   // ord-1 spreads to the west
	release(t, env, rel{"as-4", 1, fcW, in, []network.ReleaseLine{l(1, item1, 99, "ord-9")}}) // other region only
	release(t, env, rel{"as-5", 1, fcA, in, []network.ReleaseLine{l(1, "itm-4", 3, "")}})     // no order id
	release(t, env, rel{"as-6", 1, fcA, t0.Add(-60 * 24 * time.Hour), []network.ReleaseLine{l(1, item1, 1000, "ord-old")}})
	release(t, env, rel{"as-7", 1, "fc-nope", in, []network.ReleaseLine{l(1, item1, 50, "ord-7")}}) // node the view has not seen
}

func regionItemDemand(t *testing.T, env Env) {
	seedOrders(t, env)
	got, err := env.Facts.RegionItemDemand(ctx, east, t0.Add(-28*24*time.Hour))
	must(t, err)
	want := []fastassortment.ItemUnits{{CatalogItemID: item1, Units: 12}, {CatalogItemID: "itm-4", Units: 3}, {CatalogItemID: item2, Units: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v (units desc, id asc; other regions, old releases and unknown nodes out)", got, want)
	}
}

func orderLines(t *testing.T, env Env) {
	seedOrders(t, env)
	got, err := env.Facts.OrderLines(ctx, east, t0.Add(-28*24*time.Hour), t0)
	must(t, err)
	want := []fastassortment.OrderLine{
		{OrderID: ord1, CatalogItemID: item1, NodeID: fcA, RegionID: east, Quantity: 5},
		{OrderID: ord1, CatalogItemID: item2, NodeID: fcA, RegionID: east, Quantity: 1},
		{OrderID: ord1, CatalogItemID: "itm-3", NodeID: fcW, RegionID: "reg-west", Quantity: 4},
		{OrderID: "ord-2", CatalogItemID: item1, NodeID: "fc-b", RegionID: east, Quantity: 7},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if none, err := env.Facts.OrderLines(ctx, east, t0.Add(time.Hour), t0.Add(2*time.Hour)); err != nil || len(none) != 0 {
		t.Fatalf("an empty window: %+v %v", none, err)
	}
	edge, err := env.Facts.OrderLines(ctx, east, t0.Add(-24*time.Hour), t0.Add(-24*time.Hour))
	must(t, err)
	if len(edge) != 4 {
		t.Fatalf("both ends of the window are inclusive: %d lines", len(edge))
	}
}

func reRelease(t *testing.T, env Env) {
	node(t, env, fcA, east)
	in := t0.Add(-time.Hour)
	release(t, env, rel{asg1, 1, fcA, in, []network.ReleaseLine{l(1, item1, 5, ord1)}})
	release(t, env, rel{asg1, 1, fcA, in, []network.ReleaseLine{l(1, item1, 5, "ord-2")}})
	got, err := env.Facts.OrderLines(ctx, east, in.Add(-time.Hour), t0)
	must(t, err)
	if len(got) != 1 || got[0].OrderID != "ord-2" {
		t.Fatalf("a re-release replaces the lines: %+v", got)
	}
	must(t, env.Demand.CancelDemand(ctx, asg1, 1))
	if got, _ = env.Facts.OrderLines(ctx, east, in.Add(-time.Hour), t0); len(got) != 0 {
		t.Fatalf("a cancel removes the lines: %+v", got)
	}
}

func itemVolumes(t *testing.T, env Env) {
	must(t, env.Facts.SaveItemVolume(ctx, item1, 3, t0))
	must(t, env.Facts.SaveItemVolume(ctx, item2, 8, t0))
	must(t, env.Facts.SaveItemVolume(ctx, item1, 4, t0.Add(time.Hour)))
	must(t, env.Facts.SaveItemVolume(ctx, item2, 9, t0.Add(-time.Hour))) // older: ignored
	got, err := env.Facts.ItemVolumes(ctx, []string{item1, item2, "itm-none"})
	must(t, err)
	if want := map[string]int{item1: 4, item2: 8}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got, err := env.Facts.ItemVolumes(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("no items: %v %v", got, err)
	}
}

func nodeVolume(t *testing.T, env Env) {
	n, err := network.Node{}.Registered(fcA, network.TypeFulfillmentCenter, network.OperatorVendor, east)
	must(t, err)
	n = n.Activated(fcA).ProfileDeclaredFast(fcA, 1, nil, 4200)
	must(t, env.Nodes.Save(ctx, n))
	got, err := env.Nodes.Get(ctx, fcA)
	must(t, err)
	if got.FastAssortmentVolumeDm3 != 4200 {
		t.Fatalf("fast volume = %d, want 4200", got.FastAssortmentVolumeDm3)
	}
	must(t, env.Nodes.Save(ctx, got.ProfileDeclared(fcA, 2, nil)))
	if got, _ = env.Nodes.Get(ctx, fcA); got.FastAssortmentVolumeDm3 != 0 {
		t.Fatalf("a profile without the field declares none: %d", got.FastAssortmentVolumeDm3)
	}
}
