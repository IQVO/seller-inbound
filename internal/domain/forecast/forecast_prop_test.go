package forecast_test

import (
	"math"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/seller-inbound/internal/domain/forecast"
)

const forecastDay = 24 * time.Hour

func forecastInstant(t *rapid.T, label string) time.Time {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	zone := time.FixedZone("z", rapid.IntRange(-12, 14).Draw(t, label+" zone")*3600)
	return base.Add(time.Duration(rapid.Int64Range(0, int64(800*forecastDay)).Draw(t, label))).In(zone)
}

// TestWeekStartIsTheMondayOnOrBeforeProp: the week start of any instant is a Monday at UTC
// midnight, at most six days before the instant's UTC date, and is its own week start.
func TestWeekStartIsTheMondayOnOrBeforeProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		at := forecastInstant(t, "at")
		w := forecast.WeekStart(at)
		day := time.Date(at.UTC().Year(), at.UTC().Month(), at.UTC().Day(), 0, 0, 0, 0, time.UTC)
		if w.Weekday() != time.Monday || w.Location() != time.UTC || w.Hour() != 0 || w.Minute() != 0 || w.Second() != 0 || w.Nanosecond() != 0 {
			t.Fatalf("WeekStart(%v) = %v, not a UTC Monday midnight", at, w)
		}
		if w.After(day) || day.Sub(w) > 6*forecastDay {
			t.Fatalf("WeekStart(%v) = %v, not the Monday on or before %v", at, w, day)
		}
		if !forecast.WeekStart(w).Equal(w) {
			t.Fatalf("WeekStart is not idempotent at %v", w)
		}
	})
}

func forecastInput(t *rapid.T) forecast.Input {
	cur := forecast.WeekStart(forecastInstant(t, "now"))
	in := forecast.Input{Region: "region-1", CurrentWeek: cur, Units: map[time.Time]int{}}
	for i := 1; i <= forecast.HistoryWeeks+2; i++ {
		if u := rapid.IntRange(0, 5000).Draw(t, "units"); u > 0 {
			in.Units[cur.AddDate(0, 0, -7*i)] = u
		}
	}
	return in
}

// TestProjectWithoutLiftsIsTheMeanProp: with no calendar entry the 13 forecast weeks are the
// consecutive Mondays after the current week, each the rounded mean of the 8 complete weeks
// before it (a missing week counts 0; older weeks do not count).
func TestProjectWithoutLiftsIsTheMeanProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in := forecastInput(t)
		rows, ok := forecast.Project(in)
		if !ok || len(rows) != forecast.HorizonWeeks {
			t.Fatalf("Project without lifts: ok=%v rows=%d", ok, len(rows))
		}
		sum := 0
		for i := 1; i <= forecast.HistoryWeeks; i++ {
			sum += in.Units[in.CurrentWeek.AddDate(0, 0, -7*i)]
		}
		lo, hi := sum/forecast.HistoryWeeks, (sum+forecast.HistoryWeeks-1)/forecast.HistoryWeeks
		for i, r := range rows {
			if !r.WeekStart.Equal(in.CurrentWeek.AddDate(0, 0, 7*(i+1))) {
				t.Fatalf("row %d starts %v, want the %d. Monday after %v", i, r.WeekStart, i+1, in.CurrentWeek)
			}
			if r.Units < lo || r.Units > hi || 2*sum < (2*r.Units-1)*forecast.HistoryWeeks || 2*sum >= (2*r.Units+1)*forecast.HistoryWeeks {
				t.Fatalf("row %d: %d units, want round(%d / %d)", i, r.Units, sum, forecast.HistoryWeeks)
			}
		}
	})
}

// TestNeutralLiftChangesNothingProp (metamorphic): adding a calendar entry at 10000 bps (no
// effect) anywhere, for this region or every region, leaves the projection unchanged; a lift
// above neutral over the whole horizon never lowers a week.
func TestNeutralLiftChangesNothingProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in := forecastInput(t)
		base, ok := forecast.Project(in)
		start := in.CurrentWeek.AddDate(0, 0, rapid.IntRange(-70, 100).Draw(t, "lift start"))
		neutral := forecast.Lift{RegionID: rapid.SampledFrom([]string{"", "region-1"}).Draw(t, "lift region"), Start: start,
			End: start.AddDate(0, 0, rapid.IntRange(0, 30).Draw(t, "lift days")), Bps: forecast.NeutralBps}
		with := in
		with.Lifts = []forecast.Lift{neutral}
		got, gotOK := forecast.Project(with)
		if ok != gotOK || len(got) != len(base) {
			t.Fatalf("a neutral lift changed the projection: %v %v vs %v %v", got, gotOK, base, ok)
		}
		for i := range base {
			if got[i] != base[i] {
				t.Fatalf("a neutral lift changed week %d: %+v vs %+v", i, got[i], base[i])
			}
		}
		up := in
		up.Lifts = []forecast.Lift{{Start: in.CurrentWeek.AddDate(0, 0, 7), End: in.CurrentWeek.AddDate(0, 0, 7*forecast.HorizonWeeks+6),
			Bps: rapid.IntRange(forecast.NeutralBps, 3*forecast.NeutralBps).Draw(t, "uplift")}}
		lifted, _ := forecast.Project(up)
		for i := range base {
			if lifted[i].Units < base[i].Units {
				t.Fatalf("an uplift lowered week %d: %d < %d", i, lifted[i].Units, base[i].Units)
			}
		}
	})
}

// TestEventWeeksLeaveTheBaseProp (metamorphic): a lift (not neutral) over one complete history
// week takes that week out of the base, so the projection becomes the rounded mean of the
// other seven weeks; the lift does not reach the forecast weeks.
func TestEventWeeksLeaveTheBaseProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in := forecastInput(t)
		k := rapid.IntRange(1, forecast.HistoryWeeks).Draw(t, "event week")
		week := in.CurrentWeek.AddDate(0, 0, -7*k)
		in.Lifts = []forecast.Lift{{RegionID: rapid.SampledFrom([]string{"", "region-1"}).Draw(t, "lift region"), Start: week, End: week.AddDate(0, 0, 6),
			Bps: rapid.SampledFrom([]int{1, 5000, 9999, 10001, 30000}).Draw(t, "lift bps")}}
		rows, ok := forecast.Project(in)
		if !ok || len(rows) != forecast.HorizonWeeks {
			t.Fatalf("seven weeks left: ok=%v rows=%d", ok, len(rows))
		}
		sum, kept := 0, forecast.HistoryWeeks-1
		for i := 1; i <= forecast.HistoryWeeks; i++ {
			if i != k {
				sum += in.Units[in.CurrentWeek.AddDate(0, 0, -7*i)]
			}
		}
		for i, r := range rows {
			if 2*sum < (2*r.Units-1)*kept || 2*sum >= (2*r.Units+1)*kept {
				t.Fatalf("row %d: %d units, want round(%d / %d) without event week %d", i, r.Units, sum, kept, k)
			}
		}
	})
}

// TestHasRowMeetsTheHorizonProp: HasRow says whether some forecast week meets one of the d
// days starting at from's UTC date (an oracle that walks the days one by one), whatever the
// time of day of from.
func TestHasRowMeetsTheHorizonProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		from := forecastInstant(t, "from")
		base := forecast.WeekStart(from)
		rows := map[time.Time]int{}
		for range rapid.IntRange(0, 3).Draw(t, "rows") {
			rows[base.AddDate(0, 0, 7*rapid.IntRange(-2, 6).Draw(t, "week"))] = 1
		}
		d := rapid.IntRange(1, 30).Draw(t, "days") // callers pass a cover horizon of at least one day
		day := time.Date(from.UTC().Year(), from.UTC().Month(), from.UTC().Day(), 0, 0, 0, 0, time.UTC)
		want := false
		for i := range d {
			_, ok := rows[forecast.WeekStart(day.AddDate(0, 0, i))]
			want = want || ok
		}
		if got := forecast.HasRow(rows, from, d); got != want {
			t.Fatalf("HasRow(%v, %v, %d) = %v, want %v", rows, from, d, got, want)
		}
	})
}

// TestScoreIgnoresOrderProp: the accuracy of a set of (forecast, actual) pairs does not depend
// on their order, sums the figures, counts the items, never has less absolute error than the
// net difference, and has a WAPE exactly when something was actually sold.
func TestScoreIgnoresOrderProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pairs := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) forecast.Pair {
			return forecast.Pair{Item: "item", Forecast: rapid.IntRange(0, 1000).Draw(t, "f"), Actual: rapid.IntRange(0, 1000).Draw(t, "a")}
		}), 0, 12).Draw(t, "pairs")
		a := forecast.Score(pairs)
		if b := forecast.Score(rapid.Permutation(pairs).Draw(t, "order")); b != a {
			t.Fatalf("order changed the score: %+v vs %+v", b, a)
		}
		f, act := 0, 0
		for _, p := range pairs {
			f, act = f+p.Forecast, act+p.Actual
		}
		net := f - act
		if net < 0 {
			net = -net
		}
		if a.Forecast != f || a.Actual != act || a.Items != len(pairs) || a.AbsError < net || a.AbsError > f+act {
			t.Fatalf("Score(%v) = %+v", pairs, a)
		}
		w, ok := a.WAPE()
		if ok != (act != 0) || (ok && math.Abs(w*float64(act)-float64(a.AbsError)) > 1e-9*float64(a.AbsError+1)) || (!ok && w != 0) {
			t.Fatalf("WAPE of %+v = %v %v", a, w, ok)
		}
	})
}

// TestHorizonUnitsOfAFlatForecastProp: when every forecast week holds the same c units, the
// demand over any d days from any start is ceil(d x c / 7), wherever the window falls
// (inside the rows or past either end, where the nearest week stands in).
func TestHorizonUnitsOfAFlatForecastProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		first := forecast.WeekStart(forecastInstant(t, "first"))
		c := rapid.IntRange(0, 10000).Draw(t, "c")
		rows := map[time.Time]int{}
		for i := range rapid.IntRange(1, forecast.HorizonWeeks).Draw(t, "weeks") {
			rows[first.AddDate(0, 0, 7*i)] = c
		}
		from := first.Add(time.Duration(rapid.Int64Range(-int64(30*forecastDay), int64(120*forecastDay)).Draw(t, "from")))
		d := rapid.IntRange(0, 91).Draw(t, "days")
		if got, want := forecast.HorizonUnits(rows, from, d), (d*c+6)/7; got != want {
			t.Fatalf("HorizonUnits(flat %d, %v, %d days) = %d, want %d", c, from, d, got, want)
		}
		if forecast.HorizonUnits(map[time.Time]int{}, from, d) != 0 {
			t.Fatal("no rows must forecast nothing")
		}
	})
}
