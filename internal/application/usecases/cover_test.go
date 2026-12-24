package usecases_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/requests"
	"github.com/claudioed/seller-inbound/internal/application/usecases"
	"github.com/claudioed/seller-inbound/internal/domain/cover"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
)

func coverEnv(t *testing.T, enabled bool) *env {
	t.Helper()
	e := newEnvCfg(t, usecases.Config{CoverEnabled: enabled})
	e.seed(t) // seller S-1, node n-1
	return e
}

func ownedRelease(t *testing.T, e *env, id, owner string, qty int, at time.Time) {
	t.Helper()
	if err := e.svc.ApplyFulfillmentReleased(context.Background(), "ev-"+id, requests.FulfillmentReleased{AssignmentID: id, GroupNo: 1,
		NodeID: "n-1", ReleasedAt: at, Lines: []requests.ReleaseLine{{LineNo: 1, CatalogItemID: "item-1", Quantity: qty, OwnerRef: owner}}}); err != nil {
		t.Fatal(err)
	}
}

func stockOf(t *testing.T, e *env, owner string, qty int, at time.Time) {
	t.Helper()
	if err := e.svc.ApplyListingAvailabilityChanged(context.Background(), "ev-st-"+owner+at.String(), requests.ListingAvailabilityChanged{
		ListingID: "lst-" + owner, CatalogItemID: "item-1", NodeID: "n-1", AvailableQty: qty, AsOf: at, OwnerRef: owner}); err != nil {
		t.Fatal(err)
	}
}

func coverEvents(e *env) []cover.SellerItemCoverChanged {
	var out []cover.SellerItemCoverChanged
	for _, ev := range e.store.Outbox().Events() {
		if c, ok := ev.(cover.SellerItemCoverChanged); ok {
			out = append(out, c)
		}
	}
	return out
}

func TestStockIsRecordedPerKnownSellerAndPlacementKeepsEveryOwnersRow(t *testing.T) {
	e := coverEnv(t, true)
	stockOf(t, e, "S-1", 5, t0)
	stockOf(t, e, "S-9", 7, t0) // not a known seller
	stockOf(t, e, "", 11, t0)   // operator stock
	ctx := context.Background()
	if got, _ := e.store.Cover().StockUnits(ctx, "S-1", "item-1"); got != 5 {
		t.Fatalf("S-1 stock = %d, want 5", got)
	}
	if got, _ := e.store.Cover().StockUnits(ctx, "S-9", "item-1"); got != 0 {
		t.Fatalf("an unknown owner kept stock: %d", got)
	}
	// the placement view keeps every owner's row (ADR 0022), the operator's too
	rows, _ := e.store.Listings().Availability(ctx, "item-1")
	if len(rows) != 3 || rows[0].OwnerRef != "" || rows[0].AvailableQty != 11 || rows[1].OwnerRef != "S-1" || rows[2].OwnerRef != "S-9" {
		t.Fatalf("listing view = %+v, want one row per owner", rows)
	}
}

func TestAnOwnerThatIsNotAValidReferenceNeverDeadLettersTheDemand(t *testing.T) {
	e := coverEnv(t, true)
	ownedRelease(t, e, "as-bad", "bad owner!", 3, t0.Add(-time.Hour))
	got, _ := e.store.Cover().SellerDemand(context.Background(), t0.AddDate(0, 0, -28), t0)
	if len(got) != 0 {
		t.Fatalf("seller demand = %+v, want none", got)
	}
	if units, _ := e.store.Cover().ReleasedUnits(context.Background(), t0.AddDate(0, 0, -28), t0); units["item-1"] != 3 {
		t.Fatalf("the release itself must still count as demand: %v", units)
	}
}

// lowCoverEnv is an enabled env whose one (S-1, item-1) pair has 20 days of
// cover (2 units a day, 40 in stock) and has had its first pass.
func lowCoverEnv(t *testing.T) *env {
	t.Helper()
	e := coverEnv(t, true)
	ownedRelease(t, e, "as-1", "S-1", 56, t0.AddDate(0, 0, -3))
	stockOf(t, e, "S-1", 40, t0.Add(-time.Hour))
	return e
}

func TestRefreshCoverFlagsAnItemOnItsFirstAssessment(t *testing.T) {
	e := lowCoverEnv(t)
	out, err := e.svc.RefreshCover(context.Background())
	if err != nil || out.Assessed != 1 || out.Changed != 1 {
		t.Fatalf("first pass = %+v %v, want one assessed and one change", out, err)
	}
	evs := coverEvents(e)
	if len(evs) != 1 || !evs[0].Low || evs[0].CoverBackDays != 20 || evs[0].ForwardBasis != cover.BasisTrailing ||
		evs[0].ThresholdDays != 28 || evs[0].SellerID != "S-1" || evs[0].CatalogItemID != "item-1" || !evs[0].AssessedAt.Equal(t0) {
		t.Fatalf("event = %+v", evs)
	}
}

func TestRefreshCoverRunsOncePerUTCDayAndRaisesNothingForAnUnchangedItem(t *testing.T) {
	e := lowCoverEnv(t)
	ctx := context.Background()
	_, _ = e.svc.RefreshCover(ctx)
	if again, _ := e.svc.RefreshCover(ctx); !again.Skipped || len(coverEvents(e)) != 1 {
		t.Fatalf("a second pass on the same UTC day must skip: %+v", again)
	}
	e.clock.Advance(24 * time.Hour) // next day, same state: reassessed, no event
	out, _ := e.svc.RefreshCover(ctx)
	if out.Skipped || out.Assessed != 1 || out.Changed != 0 || len(coverEvents(e)) != 1 {
		t.Fatalf("an unchanged item raises no event: %+v events %d", out, len(coverEvents(e)))
	}
	st, ok, _ := e.store.Cover().State(ctx, "S-1", "item-1")
	if !ok || !st.AssessedAt.Equal(t0.Add(24*time.Hour)) {
		t.Fatalf("the state must carry the new assessment instant: %+v", st)
	}
}

func TestRefreshCoverRaisesTheRecovery(t *testing.T) {
	e := lowCoverEnv(t)
	ctx := context.Background()
	_, _ = e.svc.RefreshCover(ctx)
	stockOf(t, e, "S-1", 1000, t0.Add(25*time.Hour)) // restocked
	e.clock.Advance(24 * time.Hour)
	out, _ := e.svc.RefreshCover(ctx)
	evs := coverEvents(e)
	if out.Changed != 1 || len(evs) != 2 || evs[1].Low {
		t.Fatalf("recovery must raise one event with low=false: %+v %+v", out, evs)
	}
}

func TestRefreshCoverUsesTheForecastForTheForwardLook(t *testing.T) {
	e := coverEnv(t, true)
	ctx := context.Background()
	ownedRelease(t, e, "as-1", "S-1", 56, t0.AddDate(0, 0, -3))
	ownedRelease(t, e, "as-2", "", 44, t0.AddDate(0, 0, -2)) // another owner's units: A4 = 100
	stockOf(t, e, "S-1", 40, t0.Add(-time.Hour))
	mon := forecast.WeekStart(t0)
	if _, err := e.store.Forecasts().SaveForecasts(ctx, []forecast.StoredRow{
		{Method: forecast.Method, CatalogItemID: "item-1", RegionID: "reg-1", WeekStart: mon.AddDate(0, 0, 7), ForecastUnits: 200, ComputedAt: t0}}, mon); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RefreshCover(ctx); err != nil {
		t.Fatal(err)
	}
	evs := coverEvents(e)
	if len(evs) != 1 || evs[0].ForwardBasis != cover.BasisForecast || evs[0].CoverFwdDays != 10 || evs[0].CoverBackDays != 20 {
		t.Fatalf("events = %+v, want forecast basis, back 20 and forward 10", evs)
	}
}

func TestTheThresholdComesFromTheConfiguration(t *testing.T) {
	e := newEnvCfg(t, usecases.Config{CoverEnabled: true, LowCoverDays: 10})
	e.seed(t)
	ownedRelease(t, e, "as-1", "S-1", 56, t0.AddDate(0, 0, -3))
	stockOf(t, e, "S-1", 40, t0.Add(-time.Hour)) // 20 days: not low under T=10
	if _, err := e.svc.RefreshCover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if evs := coverEvents(e); len(evs) != 1 || evs[0].Low || evs[0].ThresholdDays != 10 {
		t.Fatalf("events = %+v, want one event, not low, T=10", evs)
	}
}

func TestCoverIsOffByDefaultAndStoresNothing(t *testing.T) {
	e := coverEnv(t, false)
	ownedRelease(t, e, "as-1", "S-1", 56, t0.AddDate(0, 0, -3))
	stockOf(t, e, "S-1", 1, t0)
	before := e.store.Counts()
	out, err := e.svc.RefreshCover(context.Background())
	if err != nil || !out.Skipped || out.Assessed != 0 {
		t.Fatalf("pass = %+v %v, want skipped", out, err)
	}
	if e.store.Counts() != before || len(coverEvents(e)) != 0 {
		t.Fatalf("the disabled job changed the store or raised an event")
	}
	if a, _, _ := e.store.Cover().Counts(context.Background(), "S-1"); a != 0 {
		t.Fatalf("assessed = %d, want 0", a)
	}
}

func TestScorecardCarriesTheCoverMeasureWithoutTouchingTheTier(t *testing.T) {
	e := coverEnv(t, true)
	ctx := context.Background()
	sc, _ := e.svc.GetSellerScorecard(ctx, "S-1", "")
	if sc.AssessedItems != 0 || sc.LowCoverItems != 0 || sc.LowCoverShare != nil {
		t.Fatalf("nothing assessed: %+v", sc)
	}
	ownedRelease(t, e, "as-1", "S-1", 56, t0.AddDate(0, 0, -3))
	stockOf(t, e, "S-1", 40, t0.Add(-time.Hour))
	tierBefore := sc.ComplianceTier
	if _, err := e.svc.RefreshCover(ctx); err != nil {
		t.Fatal(err)
	}
	sc, _ = e.svc.GetSellerScorecard(ctx, "S-1", "7d")
	if sc.AssessedItems != 1 || sc.LowCoverItems != 1 || sc.LowCoverShare == nil || *sc.LowCoverShare != 1 || sc.ComplianceTier != tierBefore {
		t.Fatalf("scorecard = %+v", sc)
	}
}

func TestScorecardCoverFieldsStayZeroWhenTheSwitchIsOff(t *testing.T) {
	e := coverEnv(t, false)
	if err := e.store.Cover().SaveState(context.Background(), cover.State{SellerID: "S-1", CatalogItemID: "item-1", Low: true, ForwardBasis: cover.BasisTrailing, AssessedAt: t0}); err != nil {
		t.Fatal(err)
	}
	sc, _ := e.svc.GetSellerScorecard(context.Background(), "S-1", "")
	if !reflect.DeepEqual([]int{sc.AssessedItems, sc.LowCoverItems}, []int{0, 0}) || sc.LowCoverShare != nil {
		t.Fatalf("scorecard = %+v, want the cover fields at zero", sc)
	}
}
