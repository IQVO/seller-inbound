package cover_test

import (
	"testing"
	"time"

	"github.com/claudioed/seller-inbound/internal/domain/cover"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

func TestAssess(t *testing.T) {
	// 56 units over 28 days = 2 a day.
	base := cover.Input{SellerUnits28: 56}
	cases := map[string]struct {
		in         cover.Input
		assessed   bool
		low        bool
		back, fwd  float64
		forwardFor string
	}{
		"low on both looks, forecast doubles the demand": {
			in:       cover.Input{SellerUnits28: 56, StockUnits: 40, ForecastUnits4w: 200, ReleasedUnits4w: 100},
			assessed: true, low: true, back: 20, fwd: 10, forwardFor: cover.BasisForecast},
		"low on the back look only: the forecast halves the demand": {
			in:       cover.Input{SellerUnits28: 56, StockUnits: 40, ForecastUnits4w: 50, ReleasedUnits4w: 100},
			assessed: true, low: false, back: 20, fwd: 40, forwardFor: cover.BasisForecast},
		"low on the forward look only": {
			in:       cover.Input{SellerUnits28: 14, StockUnits: 40, ForecastUnits4w: 400, ReleasedUnits4w: 100},
			assessed: true, low: false, back: 80, fwd: 20, forwardFor: cover.BasisForecast},
		"no forecast row: trailing only, both looks equal": {
			in:       cover.Input{SellerUnits28: 56, StockUnits: 40, ReleasedUnits4w: 100},
			assessed: true, low: true, back: 20, fwd: 20, forwardFor: cover.BasisTrailing},
		"no released units in four weeks: trailing only": {
			in:       cover.Input{SellerUnits28: 56, StockUnits: 40, ForecastUnits4w: 100},
			assessed: true, low: true, back: 20, fwd: 20, forwardFor: cover.BasisTrailing},
		"a forecast of zero units is no forecast": {
			in:       cover.Input{SellerUnits28: 56, StockUnits: 40, ReleasedUnits4w: 100, ForecastUnits4w: 0},
			assessed: true, low: true, back: 20, fwd: 20, forwardFor: cover.BasisTrailing},
		"zero demand is not assessed": {in: cover.Input{StockUnits: 40}},
		"zero stock with demand is low, cover 0": {
			in: base, assessed: true, low: true, back: 0, fwd: 0, forwardFor: cover.BasisTrailing},
		"exactly T days is not low": {
			in:       cover.Input{SellerUnits28: 28, StockUnits: 28},
			assessed: true, low: false, back: 28, fwd: 28, forwardFor: cover.BasisTrailing},
		"one unit under T days is low": {
			in:       cover.Input{SellerUnits28: 28, StockUnits: 27},
			assessed: true, low: true, back: 27, fwd: 27, forwardFor: cover.BasisTrailing},
		"forward exactly T days is not low": {
			in:       cover.Input{SellerUnits28: 28, StockUnits: 28, ForecastUnits4w: 100, ReleasedUnits4w: 100},
			assessed: true, low: false, back: 28, fwd: 28, forwardFor: cover.BasisForecast},
		"days are rounded to two decimals": {
			in:       cover.Input{SellerUnits28: 3, StockUnits: 1},
			assessed: true, low: true, back: 9.33, fwd: 9.33, forwardFor: cover.BasisTrailing},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := cover.Assess(tc.in, 28)
			if got.Assessed != tc.assessed {
				t.Fatalf("assessed = %v, want %v", got.Assessed, tc.assessed)
			}
			if !tc.assessed {
				return
			}
			if got.Low != tc.low || got.CoverBackDays != tc.back || got.CoverFwdDays != tc.fwd || got.ForwardBasis != tc.forwardFor {
				t.Fatalf("got low=%v back=%v fwd=%v basis=%s, want low=%v back=%v fwd=%v basis=%s",
					got.Low, got.CoverBackDays, got.CoverFwdDays, got.ForwardBasis, tc.low, tc.back, tc.fwd, tc.forwardFor)
			}
		})
	}
}

func TestAThresholdOtherThanTheDefaultMovesTheLine(t *testing.T) {
	in := cover.Input{SellerUnits28: 28, StockUnits: 10}
	if !cover.Assess(in, 11).Low || cover.Assess(in, 10).Low {
		t.Fatal("10 days of cover must be low under T=11 and not low under T=10")
	}
}

func TestNormalizeThreshold(t *testing.T) {
	for in, want := range map[int]int{0: 28, -3: 28, 1: 1, 28: 28, 90: 90} {
		if got := cover.NormalizeThreshold(in); got != want {
			t.Errorf("NormalizeThreshold(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestStockRowValidate(t *testing.T) {
	ok := cover.StockRow{SellerID: "s-1", CatalogItemID: "i-1", NodeID: "n-1", AvailableQty: 0, AsOf: time.Unix(1, 0)}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]cover.StockRow{
		"seller": {CatalogItemID: "i-1", NodeID: "n-1", AsOf: time.Unix(1, 0)},
		"item":   {SellerID: "s-1", NodeID: "n-1", AsOf: time.Unix(1, 0)},
		"node":   {SellerID: "s-1", CatalogItemID: "i-1", AsOf: time.Unix(1, 0)},
		"qty":    {SellerID: "s-1", CatalogItemID: "i-1", NodeID: "n-1", AvailableQty: -1, AsOf: time.Unix(1, 0)},
		"asOf":   {SellerID: "s-1", CatalogItemID: "i-1", NodeID: "n-1"},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%s: want a validation error", name)
		}
	}
}

func TestChangedEvent(t *testing.T) {
	at := time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
	s := cover.State{SellerID: "s-1", CatalogItemID: "i-1", Low: true, CoverBackDays: 5, CoverFwdDays: 4, ForwardBasis: cover.BasisForecast, AssessedAt: at}
	e := cover.NewChanged(s, 28)
	if e.EventName() != "SellerItemCoverChanged" || e.Entity() != "seller" || e.SubjectID() != "s-1" || !e.OccurredAt().Equal(at) || e.ThresholdDays != 28 {
		t.Fatalf("event = %+v", e)
	}
	var _ shared.Event = e
}

func TestShareIsOmittedWithoutAssessedItemsAndHasFourDecimals(t *testing.T) {
	if cover.Share(0, 0) != nil {
		t.Fatal("no assessed item: no share")
	}
	for _, tc := range []struct {
		assessed, low int
		want          float64
	}{{3, 1, 0.3333}, {3, 2, 0.6667}, {4, 0, 0}, {5, 5, 1}} {
		got := cover.Share(tc.assessed, tc.low)
		if got == nil || *got != tc.want {
			t.Errorf("Share(%d, %d) = %v, want %v", tc.assessed, tc.low, got, tc.want)
		}
	}
}
