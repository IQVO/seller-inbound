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
	"github.com/claudioed/seller-inbound/internal/domain/inboundplan"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// optionsEnv is the ADR 0012 worked example (demand 140 at fc-a, availability
// 30/20: advice fc-a 12, fc-b 8) plus an inbound cross-dock ixd-1 in the same
// region, with the switch on. fcALimit is fc-a's declared monthly dm3.
func optionsEnv(t *testing.T, fcALimit int) *env {
	t.Helper()
	e := newEnvCfg(t, usecases.Config{PlacementOptionsEnabled: true})
	volumeNode(t, e, "ixd-1", "INBOUND_CROSS_DOCK", "reg-east", 1000)
	volumeNode(t, e, "fc-a", "FULFILLMENT_CENTER", "reg-east", fcALimit)
	volumeNode(t, e, "fc-b", "FULFILLMENT_CENTER", "reg-east", 3000)
	release(t, e, "asg-1", 1, "fc-a", "item-1", 140, t0.Add(-24*time.Hour))
	availability(t, e, "lst-a", "item-1", "fc-a", 30, t0.Add(-time.Hour))
	availability(t, e, "lst-b", "item-1", "fc-b", 20, t0.Add(-time.Hour))
	return e
}

func optPlan(t *testing.T, e *env, destination, option string) views.Plan {
	t.Helper()
	v, err := e.svc.CreateInboundPlan(context.Background(), requests.CreateInboundPlan{
		SellerID: "S-1", DestinationNodeID: destination, PackingOption: "INDIVIDUAL", PlacementOption: option,
		Lines: []requests.PlanLine{{CatalogItemID: "item-1", GTIN: gtin(t, "0614141000012"), QtyEaches: 80, UnitVolumeDm3: 2}},
	})
	if err != nil {
		t.Fatalf("create plan: %v", err)
	}
	return v
}

func optionIDs(v views.PlacementOptions) []string {
	out := make([]string, len(v.Options))
	for i, o := range v.Options {
		out[i] = o.OptionID
	}
	return out
}

func reservedAt(t *testing.T, e *env) map[string]int64 {
	t.Helper()
	v, err := e.svc.GetSellerCapacityAllocations(context.Background(), "S-1", "2026-10")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, r := range v.Items {
		out[r.NodeID] = r.ReservedDm3
	}
	return out
}

func TestPlacementOptionsAreDarkWhileTheSwitchIsOff(t *testing.T) {
	e := newEnv(t)
	volumeNode(t, e, "ixd-1", "INBOUND_CROSS_DOCK", "reg-east", 1000)
	p := optPlan(t, e, "ixd-1", "")
	if _, err := e.svc.GetPlacementOptions(context.Background(), p.PlanID); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("options err = %v, want not found", err)
	}
	_, err := e.svc.ChoosePlacement(context.Background(), requests.ChoosePlacement{PlanID: p.PlanID, OptionID: "CURRENT"})
	if !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("choose err = %v, want not found", err)
	}
	if got := len(e.store.Outbox().Events()); got != 1 { // only SellerOnboarded
		t.Fatalf("events = %d, want only the onboarding", got)
	}
}

func TestPlacementOptionsOfAPlanAtTheCrossDock(t *testing.T) {
	e := optionsEnv(t, 1000)
	p := optPlan(t, e, "ixd-1", "")
	v, err := e.svc.GetPlacementOptions(context.Background(), p.PlanID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"OPTIMIZED_SPLIT:ixd-1", "BEST_SINGLE:fc-a", "CURRENT"}; !reflect.DeepEqual(optionIDs(v), want) {
		t.Fatalf("options = %v, want %v", optionIDs(v), want)
	}
	wantOption(t, v.Options[0], views.PlacementOption{PlacementOption: "NETWORK_SPLIT", DestinationNodeID: "ixd-1", EffortBand: "MEDIUM", RecipientNodeIDs: []string{"fc-a", "fc-b"}}, 10000)
	wantOption(t, v.Options[1], views.PlacementOption{PlacementOption: "SELLER_SPLIT", DestinationNodeID: "fc-a", EffortBand: "LOW", RecipientNodeIDs: []string{"fc-a"}}, 6000)
	wantOption(t, v.Options[2], views.PlacementOption{PlacementOption: "SELLER_SPLIT", DestinationNodeID: "ixd-1", EffortBand: "LOW", RecipientNodeIDs: []string{"ixd-1"}, Current: true}, 0)
	if !reflect.DeepEqual(v.Options[1].CoveredRegions, []string{"reg-east"}) || len(v.Options[2].CoveredRegions) != 0 {
		t.Fatalf("covered regions = %v / %v", v.Options[1].CoveredRegions, v.Options[2].CoveredRegions)
	}
	if v.Basis != "demand-heat-v1" || v.PlanID != p.PlanID {
		t.Fatalf("basis/plan = %q %q", v.Basis, v.PlanID)
	}
}

func TestABestSingleThatIsNoBetterThanTheCurrentPlanIsNotOffered(t *testing.T) {
	e := optionsEnv(t, 1000)
	p := optPlan(t, e, "fc-a", "")
	v, err := e.svc.GetPlacementOptions(context.Background(), p.PlanID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"OPTIMIZED_SPLIT:ixd-1", "CURRENT"}; !reflect.DeepEqual(optionIDs(v), want) {
		t.Fatalf("options = %v, want %v", optionIDs(v), want)
	}
}

func TestACandidateWithoutRoomForThePlansVolumeIsNotOffered(t *testing.T) {
	e := optionsEnv(t, 100) // fc-a: 100 dm3 x factor < the plan's 160 dm3
	p := optPlan(t, e, "ixd-1", "")
	v, err := e.svc.GetPlacementOptions(context.Background(), p.PlanID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"OPTIMIZED_SPLIT:ixd-1", "BEST_SINGLE:fc-b", "CURRENT"}; !reflect.DeepEqual(optionIDs(v), want) {
		t.Fatalf("options = %v, want %v", optionIDs(v), want)
	}
}

func TestAPlanWithNoAdviceOffersOptionsThatDifferByBandOnly(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{PlacementOptionsEnabled: true})
	volumeNode(t, e, "ixd-1", "INBOUND_CROSS_DOCK", "reg-east", 1000)
	volumeNode(t, e, "fc-a", "FULFILLMENT_CENTER", "reg-east", 1000)
	p := optPlan(t, e, "ixd-1", "")
	v, err := e.svc.GetPlacementOptions(context.Background(), p.PlanID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"CURRENT", "OPTIMIZED_SPLIT:ixd-1"}; !reflect.DeepEqual(optionIDs(v), want) {
		t.Fatalf("options = %v, want %v", optionIDs(v), want)
	}
	for _, o := range v.Options {
		if o.ForecastCoverageBps != nil || len(o.CoveredRegions) != 0 {
			t.Fatalf("coverage without advice: %+v", o)
		}
	}
}

func TestOptionsNeedADraftPlan(t *testing.T) {
	e := optionsEnv(t, 1000)
	p := optPlan(t, e, "ixd-1", "")
	if _, err := e.svc.ConfirmInboundPlan(context.Background(), p.PlanID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.GetPlacementOptions(context.Background(), p.PlanID); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("options err = %v", err)
	}
	_, err := e.svc.ChoosePlacement(context.Background(), requests.ChoosePlacement{PlanID: p.PlanID, OptionID: "CURRENT"})
	if !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("choose err = %v", err)
	}
	if _, err := e.svc.GetPlacementOptions(context.Background(), "pln-missing"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("unknown plan err = %v", err)
	}
}

func wantOption(t *testing.T, got, want views.PlacementOption, bps int) {
	t.Helper()
	if got.PlacementOption != want.PlacementOption || got.DestinationNodeID != want.DestinationNodeID || got.EffortBand != want.EffortBand ||
		!reflect.DeepEqual(got.RecipientNodeIDs, want.RecipientNodeIDs) || got.Current != want.Current ||
		got.ForecastCoverageBps == nil || *got.ForecastCoverageBps != bps {
		t.Fatalf("option = %+v (coverage %v), want %+v at %d", got, got.ForecastCoverageBps, want, bps)
	}
}

func lastChoice(t *testing.T, e *env) inboundplan.InboundPlacementConfirmed {
	t.Helper()
	evs := e.store.Outbox().Events()
	ev, ok := evs[len(evs)-1].(inboundplan.InboundPlacementConfirmed)
	if !ok {
		t.Fatalf("last event = %T", evs[len(evs)-1])
	}
	return ev
}

func TestChoosingTheOptimizedSplitRehomesTheDraftPlan(t *testing.T) {
	e := optionsEnv(t, 1000)
	p := optPlan(t, e, "ixd-1", "")
	got, err := e.svc.ChoosePlacement(context.Background(), requests.ChoosePlacement{PlanID: p.PlanID, OptionID: "OPTIMIZED_SPLIT:ixd-1"})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Rehomed || got.Kind != "OPTIMIZED_SPLIT" || got.EffortBand != "MEDIUM" {
		t.Fatalf("choice = %+v", got)
	}
	if got.Plan.State != "DRAFT" || got.Plan.PlacementOption != "NETWORK_SPLIT" || len(got.Plan.Redistribution) != 2 || got.Plan.PlacementFeeBasis == nil {
		t.Fatalf("plan = %+v", got.Plan)
	}
	if r := reservedAt(t, e); r["ixd-1"] != 160 || len(r) != 1 {
		t.Fatalf("reserved = %v, want 160 at the cross-dock only", r)
	}
	wantSplitEvent(t, lastChoice(t, e), p.PlanID)
	for _, n := range eventNames(e.store.Outbox().Events()) {
		if n == "InboundPlanConfirmed" {
			t.Fatal("a placement choice must not confirm the plan")
		}
	}
}

func wantSplitEvent(t *testing.T, ev inboundplan.InboundPlacementConfirmed, planID string) {
	t.Helper()
	if !ev.Rehomed || ev.OptionID != "OPTIMIZED_SPLIT:ixd-1" || ev.CoverageBps == nil || *ev.CoverageBps != 10000 || ev.PlanID != inboundplan.ID(planID) {
		t.Fatalf("event = %+v", ev)
	}
	if want := []string{"BEST_SINGLE", "CURRENT", "OPTIMIZED_SPLIT"}; !reflect.DeepEqual(ev.OfferedKinds, want) {
		t.Fatalf("offered kinds = %v, want %v", ev.OfferedKinds, want)
	}
}

func TestChoosingASingleNodeMovesTheReservationExactlyOnce(t *testing.T) {
	e := optionsEnv(t, 1000)
	p := optPlan(t, e, "ixd-1", "")
	got, err := e.svc.ChoosePlacement(context.Background(), requests.ChoosePlacement{PlanID: p.PlanID, OptionID: "BEST_SINGLE:fc-a"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Plan.DestinationNodeID != "fc-a" || got.Plan.PlacementOption != "SELLER_SPLIT" || len(got.Plan.Redistribution) != 0 {
		t.Fatalf("plan = %+v", got.Plan)
	}
	if r := reservedAt(t, e); r["ixd-1"] != 0 || r["fc-a"] != 160 {
		t.Fatalf("reserved = %v, want the volume moved to fc-a", r)
	}
	// cancelling releases where the plan now sits, in the creation month
	if _, err := e.svc.CancelInboundPlan(context.Background(), p.PlanID); err != nil {
		t.Fatal(err)
	}
	if r := reservedAt(t, e); r["fc-a"] != 0 || r["ixd-1"] != 0 {
		t.Fatalf("after cancel reserved = %v", r)
	}
}

func TestChoosingTheCurrentOptionIsARecordedNoOp(t *testing.T) {
	e := optionsEnv(t, 1000)
	p := optPlan(t, e, "ixd-1", "")
	got, err := e.svc.ChoosePlacement(context.Background(), requests.ChoosePlacement{PlanID: p.PlanID, OptionID: "CURRENT"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Rehomed || got.Plan.DestinationNodeID != "ixd-1" {
		t.Fatalf("choice = %+v", got)
	}
	if r := reservedAt(t, e); r["ixd-1"] != 160 {
		t.Fatalf("reserved = %v", r)
	}
	again, err := e.svc.ChoosePlacement(context.Background(), requests.ChoosePlacement{PlanID: p.PlanID, OptionID: "CURRENT"})
	if err != nil || again.Plan.DestinationNodeID != "ixd-1" {
		t.Fatalf("repeat = %+v %v", again, err)
	}
	if ev := lastChoice(t, e); ev.Rehomed {
		t.Fatalf("event = %+v", ev)
	}
}

func TestAStaleOptionIsRefusedAndChangesNothing(t *testing.T) {
	e := optionsEnv(t, 1000)
	p := optPlan(t, e, "ixd-1", "")
	before := len(e.store.Outbox().Events())
	for _, id := range []string{"BEST_SINGLE:fc-zzz", "OPTIMIZED_SPLIT:ixd-9"} {
		_, err := e.svc.ChoosePlacement(context.Background(), requests.ChoosePlacement{PlanID: p.PlanID, OptionID: id})
		if !errors.Is(err, ports.ErrPlacementOptionStale) {
			t.Fatalf("%s err = %v, want stale", id, err)
		}
	}
	if _, err := e.svc.ChoosePlacement(context.Background(), requests.ChoosePlacement{PlanID: p.PlanID, OptionID: "nonsense"}); !errors.Is(err, shared.ErrValidation) {
		t.Fatalf("malformed id err = %v, want validation", err)
	}
	if len(e.store.Outbox().Events()) != before || reservedAt(t, e)["ixd-1"] != 160 {
		t.Fatal("a refused choice changed state")
	}
}

func TestAChosenPlanConfirmsThroughTheNormalDoor(t *testing.T) {
	e := optionsEnv(t, 1000)
	p := optPlan(t, e, "ixd-1", "")
	if _, err := e.svc.ChoosePlacement(context.Background(), requests.ChoosePlacement{PlanID: p.PlanID, OptionID: "BEST_SINGLE:fc-a"}); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.ConfirmInboundPlan(context.Background(), p.PlanID)
	if err != nil || v.State != "CONFIRMED" || v.DestinationNodeID != "fc-a" {
		t.Fatalf("confirm = %+v %v", v, err)
	}
	evs := e.store.Outbox().Events()
	if last, ok := evs[len(evs)-1].(inboundplan.InboundPlanConfirmed); !ok || last.DestinationNodeID != "fc-a" {
		t.Fatalf("last event = %#v", evs[len(evs)-1])
	}
}

// ADR 0024: BEST_SINGLE never offers a RESERVE fulfilment centre.
func TestBestSingleNeverOffersAReserveNode(t *testing.T) {
	e := optionsEnv(t, 1000)
	ctx := context.Background()
	must(t, e.svc.ApplyNodeRegistered(ctx, "ev-reg-fc-r", requests.NodeRegistered{NodeID: "fc-r", NodeType: "FULFILLMENT_CENTER",
		Subtype: "RESERVE", Operator: "VENDOR", RegionID: "reg-east"}))
	must(t, e.svc.ApplyNodeProfileDeclared(ctx, "ev-prof-fc-r", requests.NodeProfileDeclared{NodeID: "fc-r", ProfileRevision: 1,
		Inbound: &requests.NodeInbound{MonthlyVolumeDm3: 9000}}))
	must(t, e.svc.ApplyNodeActivated(ctx, "ev-act-fc-r", requests.NodeLifecycle{NodeID: "fc-r"}))
	availability(t, e, "lst-r", "item-1", "fc-r", 1, t0.Add(-time.Hour))
	p := optPlan(t, e, "ixd-1", "")
	v, err := e.svc.GetPlacementOptions(ctx, p.PlanID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"OPTIMIZED_SPLIT:ixd-1", "BEST_SINGLE:fc-a", "CURRENT"}; !reflect.DeepEqual(optionIDs(v), want) {
		t.Fatalf("options = %v, want the unchanged %v", optionIDs(v), want)
	}
}
