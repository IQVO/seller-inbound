package cover_test

import (
	"math"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/domain/cover"
)

// coverInput draws an assessment input in eaches, small values and zeros included. The bound
// keeps the products the rule multiplies (stock x 28 x released) well inside int64.
func coverInput(t *rapid.T) cover.Input {
	units := func(label string) int64 {
		return rapid.OneOf(rapid.Int64Range(0, 10), rapid.Int64Range(0, 1_000_000)).Draw(t, label)
	}
	return cover.Input{SellerUnits28: units("seller28"), StockUnits: units("stock"), ForecastUnits4w: units("forecast4w"), ReleasedUnits4w: units("released4w")}
}

// TestAssessFollowsTheCoverRuleProp: no seller demand means no assessment; otherwise the
// trailing cover is S x 28 / B to two decimals, the forward basis is FORECAST exactly when
// both four-week figures are known, and the item is LOW only when BOTH looks are strictly
// under the threshold.
func TestAssessFollowsTheCoverRuleProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in := coverInput(t)
		th := rapid.IntRange(-3, 120).Draw(t, "threshold")
		r := cover.Assess(in, th)
		if in.SellerUnits28 == 0 {
			if r != (cover.Result{}) {
				t.Fatalf("no demand: %+v, want the zero result", r)
			}
			return
		}
		T := int64(cover.NormalizeThreshold(th))
		if (th > 0 && T != int64(th)) || (th <= 0 && T != cover.DefaultThresholdDays) {
			t.Fatalf("threshold %d normalised to %d", th, T)
		}
		back := float64(in.StockUnits*cover.BackDays) / float64(in.SellerUnits28)
		if !r.Assessed || math.Abs(r.CoverBackDays-back) > 0.005+1e-9 {
			t.Fatalf("%+v: cover back %v, want %.4f to two decimals", in, r.CoverBackDays, back)
		}
		coverCheckBasis(t, in, r)
		coverCheckLow(t, in, r, T)
	})
}

// coverCheckBasis: the forward basis is FORECAST exactly when both four-week figures are
// known; trailing-only, the forward cover is the back cover.
func coverCheckBasis(t *rapid.T, in cover.Input, r cover.Result) {
	forecast := in.ForecastUnits4w > 0 && in.ReleasedUnits4w > 0
	if wantBasis := map[bool]string{true: cover.BasisForecast, false: cover.BasisTrailing}[forecast]; r.ForwardBasis != wantBasis {
		t.Fatalf("%+v: basis %s, want %s", in, r.ForwardBasis, wantBasis)
	}
	if !forecast && r.CoverFwdDays != r.CoverBackDays {
		t.Fatalf("%+v: trailing-only forward cover %v differs from the back cover %v", in, r.CoverFwdDays, r.CoverBackDays)
	}
}

// coverCheckLow: LOW = both looks strictly under T. Read back through the published days
// (rounded to two decimals, so an exact value under the integer T rounds to at most T and one
// at or above T stays at or above it): LOW items show both covers <= T, the others one >= T.
func coverCheckLow(t *rapid.T, in cover.Input, r cover.Result, threshold int64) {
	tf := float64(threshold)
	if r.Low && (r.CoverBackDays > tf || r.CoverFwdDays > tf) {
		t.Fatalf("%+v at T=%d: LOW with covers %v / %v", in, threshold, r.CoverBackDays, r.CoverFwdDays)
	}
	if !r.Low && r.CoverBackDays < tf && r.CoverFwdDays < tf {
		t.Fatalf("%+v at T=%d: not LOW with covers %v / %v both under T", in, threshold, r.CoverBackDays, r.CoverFwdDays)
	}
}

// TestAssessIsMonotoneProp (metamorphic): more stock never turns an item LOW, and a higher
// threshold never turns a LOW item back to fine.
func TestAssessIsMonotoneProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in := coverInput(t)
		th := rapid.IntRange(1, 120).Draw(t, "threshold")
		r := cover.Assess(in, th)
		more := in
		more.StockUnits += rapid.Int64Range(0, 1000).Draw(t, "extra stock")
		if cover.Assess(more, th).Low && !r.Low {
			t.Fatalf("%+v: more stock (%d) made the item LOW", in, more.StockUnits)
		}
		if r.Low && !cover.Assess(in, th+rapid.IntRange(0, 30).Draw(t, "higher")).Low {
			t.Fatalf("%+v: a higher threshold than %d cleared the LOW flag", in, th)
		}
	})
}

// TestAssessForwardCoverExactlyAtTheThresholdIsNotLow pins the edge the published (rounded)
// days cannot show: a forward cover of exactly T days is not under T, so the item is not LOW
// even though its trailing cover is. S = 27, B = 28, T = 28: back 27 days; forward
// 27 x 28 x 28 / (28 x 27) = 28 days exactly.
func TestAssessForwardCoverExactlyAtTheThresholdIsNotLow(t *testing.T) {
	r := cover.Assess(cover.Input{SellerUnits28: 28, StockUnits: 27, ForecastUnits4w: 27, ReleasedUnits4w: 28}, 28)
	if r.Low || r.CoverBackDays != 27 || r.CoverFwdDays != 28 || r.ForwardBasis != cover.BasisForecast {
		t.Fatalf("%+v, want back 27, forward exactly 28 (FORECAST) and not LOW", r)
	}
	if r := cover.Assess(cover.Input{SellerUnits28: 28, StockUnits: 27, ForecastUnits4w: 28, ReleasedUnits4w: 28}, 28); !r.Low {
		t.Fatalf("%+v: forward 27 days under 28 must be LOW", r)
	}
}

// TestShareIsAFractionProp: the low share is nil with nothing assessed, else low/assessed in
// [0, 1] to four decimals.
func TestShareIsAFractionProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		assessed := rapid.IntRange(-2, 10000).Draw(t, "assessed")
		low := rapid.IntRange(0, max(assessed, 0)).Draw(t, "low")
		s := cover.Share(assessed, low)
		if assessed <= 0 {
			if s != nil {
				t.Fatalf("Share(%d, %d) = %v, want nil", assessed, low, *s)
			}
			return
		}
		if s == nil || *s < 0 || *s > 1 || math.Abs(*s-float64(low)/float64(assessed)) > 0.00005+1e-12 {
			t.Fatalf("Share(%d, %d) = %v", assessed, low, s)
		}
	})
}
