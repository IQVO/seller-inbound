package usecases_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/fastassortment"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
	"github.com/claudioed/seller-inbound/internal/domain/network"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

var fastOn = usecases.Config{FastAssortmentEnabled: true}

// seedFast builds a region with one fast node (fc-a, volume 1000 dm3, vendor FC,
// active), a second node fc-b of the same region and a western one fc-w. Item
// volumes: a 1, b 2, c unknown. Demand over 28 days: a 280, b 140, c 56 units;
// order ord-1 holds {a, b}, ord-2 holds {a}, ord-3 spreads over both regions.
func seedFast(t *testing.T, e *env) {
	t.Helper()
	ctx := context.Background()
	for _, n := range []struct {
		id, region string
		fast       int
	}{{"fc-a", "reg-east", 1000}, {"fc-b", "reg-east", 0}, {"fc-w", "reg-west", 0}} {
		must(t, e.svc.ApplyNodeRegistered(ctx, "ev-n-"+n.id, requests.NodeRegistered{NodeID: n.id, NodeType: network.TypeFulfillmentCenter,
			Operator: network.OperatorVendor, RegionID: n.region}))
		must(t, e.svc.ApplyNodeActivated(ctx, "ev-na-"+n.id, requests.NodeLifecycle{NodeID: n.id}))
		must(t, e.svc.ApplyNodeProfileDeclared(ctx, "ev-np-"+n.id, requests.NodeProfileDeclared{NodeID: n.id, ProfileRevision: 1, FastAssortmentVolumeDm3: n.fast}))
	}
	at := t0.Add(-24 * time.Hour)
	rel := func(id, node string, lines ...requests.ReleaseLine) {
		must(t, e.svc.ApplyFulfillmentReleased(ctx, "ev-rel-"+id, requests.FulfillmentReleased{AssignmentID: id, GroupNo: 1, NodeID: node, ReleasedAt: at, Lines: lines}))
	}
	rel("as-1", "fc-a", requests.ReleaseLine{LineNo: 1, CatalogItemID: "a", Quantity: 100, OrderID: "ord-1"}, requests.ReleaseLine{LineNo: 2, CatalogItemID: "b", Quantity: 70, OrderID: "ord-1"})
	rel("as-2", "fc-b", requests.ReleaseLine{LineNo: 1, CatalogItemID: "a", Quantity: 150, OrderID: "ord-2"})
	rel("as-3", "fc-b", requests.ReleaseLine{LineNo: 1, CatalogItemID: "a", Quantity: 30, OrderID: "ord-3"}, requests.ReleaseLine{LineNo: 2, CatalogItemID: "b", Quantity: 70, OrderID: "ord-3"})
	rel("as-4", "fc-w", requests.ReleaseLine{LineNo: 1, CatalogItemID: "c", Quantity: 5, OrderID: "ord-3"})
	rel("as-5", "fc-a", requests.ReleaseLine{LineNo: 1, CatalogItemID: "c", Quantity: 56, OrderID: "ord-4"})
	for item, v := range map[string]int{"a": 1, "b": 2} {
		must(t, e.store.AssortmentFacts().SaveItemVolume(ctx, item, v, t0))
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestFastAssortmentIsOffByDefaultAndStoresNothing(t *testing.T) {
	e := newEnv(t)
	seedFast(t, e)
	before := e.store.Counts()
	_, err := e.svc.ComputeFastAssortmentPlan(context.Background(), requests.ComputeFastAssortmentPlan{NodeID: "fc-a"})
	if !errors.Is(err, ports.ErrNodeNotFast) {
		t.Fatalf("err = %v, want ErrNodeNotFast", err)
	}
	if after := e.store.Counts(); after != before {
		t.Fatalf("a refused compute changed the store: %+v -> %+v", before, after)
	}
}

func TestComputeRefusesWhatIsNotAFastNode(t *testing.T) {
	e := newEnvCfg(t, fastOn)
	seedFast(t, e)
	ctx := context.Background()
	must(t, e.svc.ApplyNodeRegistered(ctx, "ev-x", requests.NodeRegistered{NodeID: "xd-1", NodeType: "INBOUND_CROSS_DOCK", Operator: network.OperatorVendor, RegionID: "reg-east"}))
	must(t, e.svc.ApplyNodeActivated(ctx, "ev-xa", requests.NodeLifecycle{NodeID: "xd-1"}))
	must(t, e.svc.ApplyNodeProfileDeclared(ctx, "ev-xp", requests.NodeProfileDeclared{NodeID: "xd-1", ProfileRevision: 1, FastAssortmentVolumeDm3: 500}))
	must(t, e.svc.ApplyNodeRegistered(ctx, "ev-n", requests.NodeRegistered{NodeID: "fc-net", NodeType: network.TypeFulfillmentCenter, Operator: network.OperatorNetwork, RegionID: "reg-east"}))
	must(t, e.svc.ApplyNodeActivated(ctx, "ev-na", requests.NodeLifecycle{NodeID: "fc-net"}))
	must(t, e.svc.ApplyNodeProfileDeclared(ctx, "ev-np", requests.NodeProfileDeclared{NodeID: "fc-net", ProfileRevision: 1, FastAssortmentVolumeDm3: 500}))
	must(t, e.svc.ApplyNodeSuspended(ctx, "ev-ns", requests.NodeLifecycle{NodeID: "fc-w"}))
	for _, id := range []string{"fc-b" /* declares no volume */, "xd-1" /* not an FC */, "fc-net" /* not a vendor node */, "fc-w" /* suspended */} {
		if _, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: id}); !errors.Is(err, ports.ErrNodeNotFast) {
			t.Errorf("%s: err = %v, want ErrNodeNotFast", id, err)
		}
	}
	if _, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "ghost"}); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("unknown node: err = %v, want ErrNotFound", err)
	}
}

func TestComputeRanksTheRegionsItemsWithinTheNodesVolume(t *testing.T) {
	e := newEnvCfg(t, fastOn)
	seedFast(t, e)
	ctx := context.Background()
	v, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-a"})
	if err != nil {
		t.Fatal(err)
	}
	assertRankedPlan(t, v)
}

func assertRankedPlan(t *testing.T, v views.FastAssortmentPlan) {
	t.Helper()
	// 7-day cover over 28 days: a 280 -> 70 units x 1 dm3 = 70; b 140 -> 35 x 2 = 70; c has no volume.
	// ord-1 {a,b} is whole-region and completes with b; ord-2 {a} completes with a; ord-3 spreads over two regions.
	want := views.FastAssortmentPlan{PlanID: v.PlanID, NodeID: "fc-a", RegionID: "reg-east", Method: fastassortment.Method, Basis: fastassortment.BasisHeat,
		VolumeDm3: 1000, CoverDays: 7, State: "SUGGESTED", UnknownVolumeItems: 1, SpreadOrders: 1, CreatedAt: v.CreatedAt,
		Items: []views.FastAssortmentItem{
			{Rank: 1, CatalogItemID: "a", CoverUnits: 70, FootprintDm3: 70, CompletedOrders: 1, Score: 73},
			{Rank: 2, CatalogItemID: "b", CoverUnits: 35, FootprintDm3: 70, CompletedOrders: 1, Score: 38},
		}}
	if !reflect.DeepEqual(v, want) {
		t.Fatalf("plan = %+v\nwant %+v", v, want)
	}
}

func TestComputeRecordsOneEventAndTheReadBackIsIdentical(t *testing.T) {
	e := newEnvCfg(t, fastOn)
	seedFast(t, e)
	ctx := context.Background()
	v, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-a"})
	if err != nil {
		t.Fatal(err)
	}
	evs := e.store.Outbox().Events()
	if got := eventNames(evs); !reflect.DeepEqual(got, []string{"FastAssortmentSuggested"}) {
		t.Fatalf("events = %v", got)
	}
	got, err := e.svc.GetFastAssortmentPlan(ctx, v.PlanID)
	if err != nil || !reflect.DeepEqual(got, v) {
		t.Fatalf("get = %+v %v", got, err)
	}
}

func TestANewPlanSupersedesThePreviousOneOfTheNode(t *testing.T) {
	e := newEnvCfg(t, fastOn)
	seedFast(t, e)
	ctx := context.Background()
	first, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-a", CoverDays: 7})
	must(t, err)
	e.clock.Advance(time.Hour)
	second, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-a", CoverDays: 14})
	must(t, err)
	got, err := e.svc.GetFastAssortmentPlan(ctx, first.PlanID)
	if err != nil || got.State != "SUPERSEDED" || got.SupersededAt.IsZero() {
		t.Fatalf("first = %+v %v", got, err)
	}
	list, err := e.svc.ListFastAssortmentPlans(ctx, "fc-a", time.Time{}, "", 10)
	if err != nil || len(list) != 2 || list[0].PlanID != second.PlanID || second.CoverDays != 14 {
		t.Fatalf("list = %+v %v", list, err)
	}
}

func TestComputeValidatesCoverDaysAndDefaultsIt(t *testing.T) {
	e := newEnvCfg(t, fastOn)
	seedFast(t, e)
	ctx := context.Background()
	for _, days := range []int{-1, 29} {
		if _, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-a", CoverDays: days}); !errors.Is(err, shared.ErrValidation) {
			t.Errorf("coverDays %d: err = %v, want validation", days, err)
		}
	}
	for days, want := range map[int]int{0: 7, 1: 1, 28: 28} {
		v, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-a", CoverDays: days})
		if err != nil || v.CoverDays != want {
			t.Errorf("coverDays %d: %+v %v, want %d", days, v, err, want)
		}
	}
	if _, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-a", Basis: "nonsense"}); !errors.Is(err, shared.ErrValidation) {
		t.Errorf("basis: err = %v", err)
	}
}

func TestADeclaredPerNodeSettingStandsInForTheProfileField(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{FastAssortmentEnabled: true, FastAssortmentVolumes: map[string]int{"fc-b": 400, "fc-a": 1}})
	seedFast(t, e)
	ctx := context.Background()
	v, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-b"})
	if err != nil || v.VolumeDm3 != 400 {
		t.Fatalf("fc-b = %+v %v, want the configured 400 dm3", v, err)
	}
	// the node's own declaration wins over the setting
	if v, err = e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-a"}); err != nil || v.VolumeDm3 != 1000 {
		t.Fatalf("fc-a = %+v %v, want its own 1000 dm3", v, err)
	}
}

func TestAnEmptyRegionYieldsAnEmptyLegalPlan(t *testing.T) {
	e := newEnvCfg(t, fastOn)
	seedFast(t, e)
	must(t, e.svc.ApplyNodeRegistered(context.Background(), "ev-q", requests.NodeRegistered{NodeID: "fc-q", NodeType: network.TypeFulfillmentCenter, Operator: network.OperatorVendor, RegionID: "reg-quiet"}))
	must(t, e.svc.ApplyNodeActivated(context.Background(), "ev-qa", requests.NodeLifecycle{NodeID: "fc-q"}))
	must(t, e.svc.ApplyNodeProfileDeclared(context.Background(), "ev-qp", requests.NodeProfileDeclared{NodeID: "fc-q", ProfileRevision: 1, FastAssortmentVolumeDm3: 50}))
	v, err := e.svc.ComputeFastAssortmentPlan(context.Background(), requests.ComputeFastAssortmentPlan{NodeID: "fc-q"})
	if err != nil || len(v.Items) != 0 || len(e.store.Outbox().Events()) != 1 {
		t.Fatalf("plan = %+v %v events %d", v, err, len(e.store.Outbox().Events()))
	}
}

func TestForecastBasisReplacesTheWindowByTheForecastAndFallsBack(t *testing.T) {
	e := newEnvCfg(t, fastOn)
	seedFast(t, e)
	ctx := context.Background()
	if v, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-a", Basis: fastassortment.BasisForecast}); err != nil || v.Basis != fastassortment.BasisHeat {
		t.Fatalf("no forecast row: %+v %v, want the heat basis recorded", v, err)
	}
	week := forecast.WeekStart(t0)
	rows := []forecast.StoredRow{
		{Method: forecast.Method, CatalogItemID: "b", RegionID: "reg-east", WeekStart: week, ForecastUnits: 70, ComputedAt: t0},
		{Method: forecast.Method, CatalogItemID: "b", RegionID: "reg-east", WeekStart: week.AddDate(0, 0, 7), ForecastUnits: 70, ComputedAt: t0},
	}
	if _, err := e.store.Forecasts().SaveForecasts(ctx, rows, week.AddDate(0, 0, -7)); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-a", Basis: fastassortment.BasisForecast, CoverDays: 7})
	if err != nil || v.Basis != fastassortment.BasisForecast || len(v.Items) != 1 || v.Items[0].CatalogItemID != "b" || v.Items[0].CoverUnits == 0 {
		t.Fatalf("forecast plan = %+v %v", v, err)
	}
}

func TestTheDefaultBasisOfTheServiceApplies(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{FastAssortmentEnabled: true, PlacementBasisDefault: fastassortment.BasisForecast})
	seedFast(t, e)
	if v, err := e.svc.ComputeFastAssortmentPlan(context.Background(), requests.ComputeFastAssortmentPlan{NodeID: "fc-a"}); err != nil || v.Basis != fastassortment.BasisHeat {
		t.Fatalf("with no forecast rows the plan falls back: %+v %v", v, err)
	}
}

func TestCoverageMeasuresTheHitRateAndTheCompletedOrderShare(t *testing.T) {
	e := newEnvCfg(t, fastOn)
	seedFast(t, e)
	ctx := context.Background()
	v, err := e.svc.ComputeFastAssortmentPlan(ctx, requests.ComputeFastAssortmentPlan{NodeID: "fc-a"})
	must(t, err)
	c, err := e.svc.FastAssortmentCoverage(ctx, v.PlanID, t0.Add(-48*time.Hour), t0)
	if err != nil {
		t.Fatal(err)
	}
	// advised a, b. In the region: a 100+150+30, b 70+70 = 420; at fc-a: a 100, b 70 = 170.
	// Orders whole in plan: ord-1 {a,b} (at node), ord-2 {a} (fc-b), ord-3 has c (no): 2, 1 at the node.
	if c.AdvisedUnitsAtNode != 170 || c.AdvisedUnitsInRegion != 420 || c.OrdersWholeInPlan != 2 || c.OrdersWholeInPlanAtNode != 1 ||
		c.HitRate == nil || *c.HitRate != 0.4048 || c.CompletedOrderShare == nil || *c.CompletedOrderShare != 0.5 {
		t.Fatalf("coverage = %+v", c)
	}
	if _, err := e.svc.FastAssortmentCoverage(ctx, v.PlanID, t0, t0.Add(-time.Hour)); !errors.Is(err, shared.ErrValidation) {
		t.Errorf("an inverted window: err = %v", err)
	}
	if _, err := e.svc.FastAssortmentCoverage(ctx, "ghost", t0.Add(-time.Hour), t0); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("unknown plan: err = %v", err)
	}
	if _, err := e.svc.FastAssortmentCoverage(ctx, v.PlanID, t0.Add(-100*24*time.Hour), t0); !errors.Is(err, shared.ErrValidation) {
		t.Errorf("a window over 90 days: err = %v", err)
	}
}

func TestAProfileWithoutTheFieldLeavesLegacyBehaviourUntouched(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	must(t, e.svc.ApplyNodeRegistered(ctx, "ev-1", requests.NodeRegistered{NodeID: "n-1", NodeType: network.TypeFulfillmentCenter}))
	must(t, e.svc.ApplyNodeProfileDeclared(ctx, "ev-2", requests.NodeProfileDeclared{NodeID: "n-1", ProfileRevision: 1, Inbound: &requests.NodeInbound{MonthlyVolumeDm3: 900}}))
	n, err := e.store.Nodes().Get(ctx, "n-1")
	if err != nil || n.FastAssortmentVolumeDm3 != 0 || n.Limits == nil || n.Limits.MonthlyVolumeDm3 != 900 {
		t.Fatalf("node = %+v %v", n, err)
	}
	must(t, e.svc.ApplyNodeProfileDeclared(ctx, "ev-3", requests.NodeProfileDeclared{NodeID: "n-1", ProfileRevision: 2, FastAssortmentVolumeDm3: -5}))
	if n, _ = e.store.Nodes().Get(ctx, "n-1"); n.FastAssortmentVolumeDm3 != 0 {
		t.Fatalf("a negative volume is no declaration: %+v", n)
	}
}

func TestAReleaseCarriesTheOrderIdAndAnInvalidOneIsDropped(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	must(t, e.svc.ApplyNodeRegistered(ctx, "ev-1", requests.NodeRegistered{NodeID: "n-1", NodeType: network.TypeFulfillmentCenter, Operator: network.OperatorVendor, RegionID: "r1"}))
	must(t, e.svc.ApplyFulfillmentReleased(ctx, "ev-r", requests.FulfillmentReleased{AssignmentID: "as-1", GroupNo: 1, NodeID: "n-1", ReleasedAt: t0,
		Lines: []requests.ReleaseLine{{LineNo: 1, CatalogItemID: "a", Quantity: 1, OrderID: "ord-1"}, {LineNo: 2, CatalogItemID: "b", Quantity: 1, OrderID: "bad id!"}}}))
	lines, err := e.store.AssortmentFacts().OrderLines(ctx, "r1", t0.Add(-time.Hour), t0.Add(time.Hour))
	if err != nil || len(lines) != 1 || lines[0].OrderID != "ord-1" || lines[0].CatalogItemID != "a" {
		t.Fatalf("lines = %+v %v", lines, err)
	}
	if units, _ := e.store.AssortmentFacts().RegionItemDemand(ctx, "r1", t0.Add(-time.Hour)); len(units) != 2 {
		t.Fatalf("an invalid order id must not drop the demand: %+v", units)
	}
}

func TestAnInboundPlanLineWithAUnitVolumeFeedsTheItemVolumeView(t *testing.T) {
	e := newEnv(t)
	e.seed(t)
	ctx := context.Background()
	if _, err := volPlan(t, e, "n-1", 10, 0); err != nil { // undeclared: nothing recorded
		t.Fatal(err)
	}
	if got, _ := e.store.AssortmentFacts().ItemVolumes(ctx, []string{"item-1"}); len(got) != 0 {
		t.Fatalf("an undeclared volume is not recorded: %v", got)
	}
	if _, err := volPlan(t, e, "n-1", 10, 3); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.store.AssortmentFacts().ItemVolumes(ctx, []string{"item-1"}); !reflect.DeepEqual(got, map[string]int{"item-1": 3}) {
		t.Fatalf("item volumes = %v", got)
	}
}
