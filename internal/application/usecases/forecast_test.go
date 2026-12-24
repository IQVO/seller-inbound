package usecases_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
	"github.com/claudioed/seller-inbound/internal/domain/placementplan"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

// The forecast tests live in the week of Monday 2026-12-07 (cw).
var cw = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)

func fweek(n int) time.Time { return cw.AddDate(0, 0, 7*n) }

// seedForecastDemand: seller S-1, nodes fc-a (reg-east) and fc-w (reg-west), and
// eight complete weeks of demand for item-1: 10 units a week east, 5 west.
func seedForecastDemand(t *testing.T, e *env) {
	t.Helper()
	seedPlacement(t, e)
	if err := e.svc.ApplyFulfillmentCancelled(context.Background(), "ev-cancel-seed", requests.FulfillmentCancelled{AssignmentID: "asg-1", GroupNo: 1}); err != nil {
		t.Fatal(err) // the seed's heat of item-1 would be one more series
	}
	for i := 1; i <= 8; i++ {
		at := fweek(-i).Add(36 * time.Hour)
		release(t, e, "hist-e-"+time.Duration(i).String(), 1, "fc-a", "item-9", 10, at)
		release(t, e, "hist-w-"+time.Duration(i).String(), 1, "fc-w", "item-9", 5, at)
	}
	e.clock.Set(cw.Add(57 * time.Hour)) // Wednesday 2026-12-09 09:00
}

func forecastRows(t *testing.T, e *env, item, region string) map[time.Time]int {
	t.Helper()
	rows, err := e.svc.ListDemandForecasts(context.Background(), item, region, fweek(0), fweek(15))
	if err != nil {
		t.Fatal(err)
	}
	out := map[time.Time]int{}
	for _, r := range rows {
		out[r.WeekStart] = r.ForecastUnits
	}
	return out
}

func TestRefreshWritesThirteenFrozenWeeksPerItemAndRegion(t *testing.T) {
	e := newEnv(t)
	seedForecastDemand(t, e)
	ctx := context.Background()
	if _, err := e.svc.CreateCalendarEntry(ctx, requests.CreateCalendarEntry{Kind: "DEAL_EVENT", RegionID: "reg-east",
		StartDate: fweek(2).AddDate(0, 0, 1), EndDate: fweek(2).AddDate(0, 0, 2), LiftBps: 30000}); err != nil {
		t.Fatal(err)
	}
	out, err := e.svc.RefreshForecast(ctx)
	if err != nil || out.Skipped || out.Rows != 26 {
		t.Fatalf("refresh = %+v %v, want 26 rows (13 weeks x 2 regions)", out, err)
	}
	east := forecastRows(t, e, "item-9", "reg-east")
	if len(east) != 13 || east[fweek(1)] != 10 || east[fweek(2)] != 30 || east[fweek(13)] != 10 || east[fweek(0)] != 0 {
		t.Fatalf("east = %v", east)
	}
	if west := forecastRows(t, e, "item-9", "reg-west"); west[fweek(1)] != 5 || len(west) != 13 {
		t.Fatalf("west = %v", west)
	}
	if again, err := e.svc.RefreshForecast(ctx); err != nil || !again.Skipped || again.Rows != 0 {
		t.Fatalf("a second pass the same UTC day must be skipped: %+v %v", again, err)
	}
}

func TestARefreshNeverRewritesTheCurrentOrAnEarlierWeek(t *testing.T) {
	e := newEnv(t)
	seedForecastDemand(t, e)
	ctx := context.Background()
	if _, err := e.svc.RefreshForecast(ctx); err != nil {
		t.Fatal(err)
	}
	e.clock.Set(fweek(1).Add(9 * time.Hour)) // the next Monday: week 1 is now the current week
	for _, w := range []int{1, 3} {
		if _, err := e.svc.CreateCalendarEntry(ctx, requests.CreateCalendarEntry{Kind: "HOLIDAY",
			StartDate: fweek(w), EndDate: fweek(w), LiftBps: 20000}); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := e.svc.RefreshForecast(ctx); err != nil || out.Skipped {
		t.Fatalf("refresh = %+v %v", out, err)
	}
	east := forecastRows(t, e, "item-9", "reg-east")
	if east[fweek(1)] != 10 {
		t.Fatalf("week 1 started: its row is frozen at 10, got %d", east[fweek(1)])
	}
	// The base moved with the history: weeks -7..0 now, week 0 had no demand: 70/8 -> 9 (x2 on the holiday week).
	if east[fweek(3)] != 18 || east[fweek(14)] != 9 {
		t.Fatalf("weeks after the current one follow the calendar and the horizon moves: %v", east)
	}
}

func TestScoringTwiceYieldsOneRowAndOneEventPerRegion(t *testing.T) {
	e := newEnv(t)
	seedForecastDemand(t, e)
	ctx := context.Background()
	if _, err := e.svc.RefreshForecast(ctx); err != nil {
		t.Fatal(err)
	}
	release(t, e, "wk1-e", 1, "fc-a", "item-9", 12, fweek(1).Add(30*time.Hour)) // week 1 actuals: east 12 vs 10
	release(t, e, "wk1-w", 1, "fc-w", "item-9", 3, fweek(1).Add(30*time.Hour))  // west 3 vs 5
	before := len(e.store.Outbox().Events())
	e.clock.Set(fweek(2).Add(2 * time.Hour)) // week 1 is complete
	out, err := e.svc.RefreshForecast(ctx)
	if err != nil || out.Scores != 2 {
		t.Fatalf("refresh = %+v %v, want 2 scores", out, err)
	}
	e.clock.Set(fweek(2).Add(30 * time.Hour)) // the next UTC day: another pass
	if out, err = e.svc.RefreshForecast(ctx); err != nil || out.Skipped || out.Scores != 0 {
		t.Fatalf("the second pass must score nothing new: %+v %v", out, err)
	}
	scored := scoredEvents(e, before)
	if len(scored) != 2 {
		t.Fatalf("events = %d, want 2", len(scored))
	}
	checkScore(t, scored[0], forecast.ScoreRow{Method: forecast.Method, RegionID: "reg-east", WeekStart: fweek(1), ForecastUnits: 10,
		ActualUnits: 12, AbsErrorUnits: 2, ItemCount: 1, ScoredAt: fweek(2).Add(2 * time.Hour)})
	if scored[0].SubjectID() != "seasonal-calendar-v1:reg-east:2026-12-14" {
		t.Fatalf("subject = %q", scored[0].SubjectID())
	}
	checkScore(t, scored[1], forecast.ScoreRow{Method: forecast.Method, RegionID: "reg-west", WeekStart: fweek(1), ForecastUnits: 5,
		ActualUnits: 3, AbsErrorUnits: 2, ItemCount: 1, ScoredAt: fweek(2).Add(2 * time.Hour)})
}

// scoredEvents are the DemandForecastScored events in the outbox after the first `from`.
func scoredEvents(e *env, from int) []forecast.DemandForecastScored {
	var out []forecast.DemandForecastScored
	for _, ev := range e.store.Outbox().Events()[from:] {
		if s, ok := ev.(forecast.DemandForecastScored); ok {
			out = append(out, s)
		}
	}
	return out
}

func checkScore(t *testing.T, got forecast.DemandForecastScored, want forecast.ScoreRow) {
	t.Helper()
	if got.Score != want {
		t.Fatalf("score = %+v, want %+v", got.Score, want)
	}
}

func TestAnItemWithDemandAndNoForecastCountsForecastZero(t *testing.T) {
	e := newEnv(t)
	seedForecastDemand(t, e)
	ctx := context.Background()
	if _, err := e.svc.RefreshForecast(ctx); err != nil {
		t.Fatal(err)
	}
	release(t, e, "new-e", 1, "fc-a", "item-new", 7, fweek(1).Add(30*time.Hour))
	e.clock.Set(fweek(2).Add(2 * time.Hour))
	if _, err := e.svc.RefreshForecast(ctx); err != nil {
		t.Fatal(err)
	}
	var east forecast.ScoreRow
	for _, ev := range e.store.Outbox().Events() {
		if s, ok := ev.(forecast.DemandForecastScored); ok && s.Score.RegionID == "reg-east" {
			east = s.Score
		}
	}
	if east.ForecastUnits != 10 || east.ActualUnits != 7 || east.AbsErrorUnits != 10+7 || east.ItemCount != 2 {
		t.Fatalf("score = %+v: item-9 forecast 10 actual 0, item-new forecast 0 actual 7", east)
	}
}

func TestCalendarEntriesAreCreatedAndRetired(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	in := requests.CreateCalendarEntry{Kind: "DEAL_EVENT", RegionID: "reg-east", StartDate: fweek(1), EndDate: fweek(1).AddDate(0, 0, 3), LiftBps: 25000}
	v, err := e.svc.CreateCalendarEntry(ctx, in)
	if err != nil || v.State != "ACTIVE" || v.Revision != 1 || v.EntryID == "" || v.LiftBps != 25000 {
		t.Fatalf("create = %+v %v", v, err)
	}
	in.LiftBps = 0
	if _, err := e.svc.CreateCalendarEntry(ctx, in); !errors.Is(err, shared.ErrValidation) {
		t.Fatalf("a zero lift: %v, want validation", err)
	}
	r, err := e.svc.RetireCalendarEntry(ctx, v.EntryID)
	if err != nil || r.State != "RETIRED" || r.Revision != 2 {
		t.Fatalf("retire = %+v %v", r, err)
	}
	if _, err := e.svc.RetireCalendarEntry(ctx, v.EntryID); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("second retire: %v", err)
	}
	if _, err := e.svc.RetireCalendarEntry(ctx, "dce-nope"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestCalendarEntriesAreListedByStateAndRegion(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	v, _ := e.svc.CreateCalendarEntry(ctx, requests.CreateCalendarEntry{Kind: "HOLIDAY", RegionID: "reg-east", StartDate: fweek(1), EndDate: fweek(1), LiftBps: 15000})
	if _, err := e.svc.RetireCalendarEntry(ctx, v.EntryID); err != nil {
		t.Fatal(err)
	}
	if list, err := e.svc.ListCalendarEntries(ctx, "", "ACTIVE"); err != nil || len(list) != 0 {
		t.Fatalf("active = %+v %v", list, err)
	}
	if _, err := e.svc.ListCalendarEntries(ctx, "", "BOGUS"); !errors.Is(err, shared.ErrValidation) {
		t.Fatalf("a bad state filter: %v, want validation", err)
	}
	if list, err := e.svc.ListCalendarEntries(ctx, "reg-east", ""); err != nil || len(list) != 1 {
		t.Fatalf("all = %+v %v", list, err)
	}
}

func TestAnEntryThatIsRetiredNoLongerShapesTheForecast(t *testing.T) {
	e := newEnv(t)
	seedForecastDemand(t, e)
	ctx := context.Background()
	v, _ := e.svc.CreateCalendarEntry(ctx, requests.CreateCalendarEntry{Kind: "HOLIDAY", StartDate: fweek(2), EndDate: fweek(2), LiftBps: 50000})
	if _, err := e.svc.RetireCalendarEntry(ctx, v.EntryID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RefreshForecast(ctx); err != nil {
		t.Fatal(err)
	}
	if got := forecastRows(t, e, "item-9", "reg-east")[fweek(2)]; got != 10 {
		t.Fatalf("a retired entry must not lift: got %d", got)
	}
}

func TestListDemandForecastsValidatesTheRange(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, c := range []struct {
		item     string
		from, to time.Time
	}{
		{"", fweek(0), fweek(2)},
		{"item-1", fweek(2), fweek(0)},
		{"item-1", fweek(0), fweek(40)},
	} {
		if _, err := e.svc.ListDemandForecasts(ctx, c.item, "", c.from, c.to); !errors.Is(err, shared.ErrValidation) {
			t.Errorf("%+v: %v, want validation", c, err)
		}
	}
}

func TestPlacementOnTheForecastBasis(t *testing.T) {
	e := newEnv(t)
	seedForecastDemand(t, e)
	ctx := context.Background()
	if _, err := e.svc.RefreshForecast(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.ComputePlacementPlan(ctx, requests.ComputePlacementPlan{SellerID: "S-1", CatalogItemID: "item-9", CoverDays: 14, Basis: placementplan.BasisForecast})
	if err != nil {
		t.Fatal(err)
	}
	// Two nodes split the east target evenly. 14 days from Wednesday: 5 days of week 0 (no row yet: the first known week, 10/wk), 7 of week 1, 2 of week 2 = 14 days x 10/7 = 20.
	if got.Basis != placementplan.BasisForecast || got.WindowDays != 14 || len(got.Suggestions) != 3 {
		t.Fatalf("plan = %+v", got)
	}
	want := []views.PlacementSuggestion{
		{NodeID: "fc-a", RegionID: "reg-east", SuggestedUnits: 10, RegionDemandUnits: 20, NodeAvailabilityUnits: 0, CoverDays: 14},
		{NodeID: "fc-b", RegionID: "reg-east", SuggestedUnits: 10, RegionDemandUnits: 20, NodeAvailabilityUnits: 0, CoverDays: 14},
		{NodeID: "fc-w", RegionID: "reg-west", SuggestedUnits: 10, RegionDemandUnits: 10, NodeAvailabilityUnits: 0, CoverDays: 14},
	}
	for i := range want {
		if got.Suggestions[i] != want[i] {
			t.Fatalf("suggestion %d = %+v, want %+v", i, got.Suggestions[i], want[i])
		}
	}
}

func TestAnItemWithNoForecastFallsBackToDemandHeatAndRecordsIt(t *testing.T) {
	e := newEnv(t)
	seedPlacement(t, e) // item-1: 140 units of heat, no forecast row
	got, err := e.svc.ComputePlacementPlan(context.Background(), requests.ComputePlacementPlan{SellerID: "S-1", CatalogItemID: "item-1", CoverDays: 14, Basis: placementplan.BasisForecast})
	if err != nil {
		t.Fatal(err)
	}
	checkWorkedExamplePlan(t, got) // the ADR 0012 golden, basis demand-heat-v1
}

func TestPlacementBasisDefaultAndValidation(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{PlacementBasisDefault: placementplan.BasisForecast})
	seedPlacement(t, e)
	ctx := context.Background()
	if got, err := e.svc.ComputePlacementPlan(ctx, requests.ComputePlacementPlan{SellerID: "S-1", CatalogItemID: "item-1"}); err != nil || got.Basis != placementplan.Basis {
		t.Fatalf("no forecast rows: the plan must record demand-heat-v1, got %+v %v", got, err)
	}
	if _, err := e.svc.ComputePlacementPlan(ctx, requests.ComputePlacementPlan{SellerID: "S-1", CatalogItemID: "item-1", Basis: "magic-v9"}); !errors.Is(err, shared.ErrValidation) {
		t.Fatalf("an unknown basis: %v, want validation", err)
	}
}

func TestTheLegacyPathIsUntouched(t *testing.T) {
	e := newEnv(t) // neither switch set, no basis in the request
	seedPlacement(t, e)
	got, err := e.svc.ComputePlacementPlan(context.Background(), requests.ComputePlacementPlan{SellerID: "S-1", CatalogItemID: "item-1", CoverDays: 14})
	if err != nil {
		t.Fatal(err)
	}
	checkWorkedExamplePlan(t, got)
}
