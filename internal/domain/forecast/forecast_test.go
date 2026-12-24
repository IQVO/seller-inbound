package forecast

import (
	"testing"
	"time"
)

var cw = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC) // a Monday: the current ISO week

func wk(n int) time.Time { return cw.AddDate(0, 0, 7*n) } // wk(-1) is the last complete week

// history fills the eight complete weeks (wk(-8)..wk(-1)) from oldest to newest.
func history(units ...int) map[time.Time]int {
	m := map[time.Time]int{}
	for i, u := range units {
		m[wk(-len(units)+i)] = u
	}
	return m
}

func date(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

func TestWeekStartIsTheMondayOfTheISOWeekInUTC(t *testing.T) {
	for _, in := range []time.Time{
		time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 13, 23, 59, 59, 0, time.UTC),
		time.Date(2026, 12, 10, 12, 0, 0, 0, time.FixedZone("x", -3*3600)),
	} {
		if got := WeekStart(in); !got.Equal(cw) {
			t.Fatalf("WeekStart(%v) = %v, want %v", in, got, cw)
		}
	}
	if got := WeekStart(time.Date(2026, 12, 6, 23, 0, 0, 0, time.UTC)); !got.Equal(wk(-1)) {
		t.Fatalf("a Sunday belongs to the week that began the Monday before, got %v", got)
	}
}

func TestForecastIsTheMeanOfTheLastEightCompleteWeeks(t *testing.T) {
	got, ok := Project(Input{Region: "r1", CurrentWeek: cw, Units: history(10, 10, 10, 10, 20, 20, 20, 20)})
	if !ok || len(got) != HorizonWeeks {
		t.Fatalf("ok=%v rows=%d, want %d rows", ok, len(got), HorizonWeeks)
	}
	for i, r := range got {
		if !r.WeekStart.Equal(wk(i+1)) || r.Units != 15 {
			t.Fatalf("row %d = %+v, want week %v units 15", i, r, wk(i+1))
		}
	}
}

func TestAWeekWithoutReleasesCountsAsZero(t *testing.T) {
	// 8 complete weeks, only two have demand: 16/8 = 2 per week.
	got, ok := Project(Input{Region: "r1", CurrentWeek: cw, Units: map[time.Time]int{wk(-1): 6, wk(-2): 10}})
	if !ok || got[0].Units != 2 {
		t.Fatalf("got %+v ok=%v, want 2 units", got, ok)
	}
}

func TestOnlyTheLastEightWeeksCount(t *testing.T) {
	u := history(10, 10, 10, 10, 10, 10, 10, 10)
	u[wk(-9)] = 1000
	u[cw] = 1000 // the current week is not complete
	got, _ := Project(Input{Region: "r1", CurrentWeek: cw, Units: u})
	if got[0].Units != 10 {
		t.Fatalf("units = %d, want 10", got[0].Units)
	}
}

func TestAWeekOverlappingAnActiveLiftIsLeftOutOfTheBase(t *testing.T) {
	// wk(-2) is a deal week (+300%): its 100 units must not feed the base.
	u := history(10, 10, 10, 10, 10, 10, 100, 10)
	lifts := []Lift{{Start: wk(-2).AddDate(0, 0, 2), End: wk(-2).AddDate(0, 0, 3), Bps: 40000}}
	got, ok := Project(Input{Region: "r1", CurrentWeek: cw, Units: u, Lifts: lifts})
	if !ok || got[0].Units != 10 {
		t.Fatalf("got %+v ok=%v, want base 10 (7 weeks kept)", got, ok)
	}
}

func TestANeutralOrOtherRegionLiftExcludesNothing(t *testing.T) {
	u := history(10, 10, 10, 10, 10, 10, 100, 10)
	lifts := []Lift{
		{Start: wk(-2), End: wk(-2), Bps: NeutralBps},
		{RegionID: "r2", Start: wk(-2), End: wk(-2), Bps: 20000},
	}
	got, _ := Project(Input{Region: "r1", CurrentWeek: cw, Units: u, Lifts: lifts})
	if want := (10*7 + 100 + 4) / 8; got[0].Units != want { // 170/8 = 21.25 -> 21
		t.Fatalf("units = %d, want %d", got[0].Units, want)
	}
}

func TestFewerThanFourWeeksLeftMeansNoForecast(t *testing.T) {
	u := history(10, 10, 10, 10, 10, 10, 10, 10)
	var lifts []Lift
	for i := -8; i <= -5; i++ { // four of the eight weeks are event weeks: 4 remain
		lifts = append(lifts, Lift{Start: wk(i), End: wk(i), Bps: 20000})
	}
	if _, ok := Project(Input{Region: "r1", CurrentWeek: cw, Units: u, Lifts: lifts}); !ok {
		t.Fatal("4 remaining weeks is enough")
	}
	lifts = append(lifts, Lift{Start: wk(-4), End: wk(-4), Bps: 20000}) // 3 remain
	if rows, ok := Project(Input{Region: "r1", CurrentWeek: cw, Units: u, Lifts: lifts}); ok || rows != nil {
		t.Fatalf("3 remaining weeks must give NO row, got %v %v", rows, ok)
	}
}

func TestTheLiftOfAnOverlappingEntryMultipliesTheBase(t *testing.T) {
	u := history(10, 10, 10, 10, 10, 10, 10, 10)
	lifts := []Lift{{Start: wk(3).AddDate(0, 0, 6), End: wk(3).AddDate(0, 0, 6), Bps: 25000}} // Sunday of week 3
	got, _ := Project(Input{Region: "r1", CurrentWeek: cw, Units: u, Lifts: lifts})
	if got[2].Units != 25 || got[3].Units != 10 || got[1].Units != 10 {
		t.Fatalf("rows = %+v, want week 3 at 25 and its neighbours at 10", got)
	}
}

func TestOverlappingLiftsMultiplyAndTheProductIsCappedAtTenTimes(t *testing.T) {
	u := history(10, 10, 10, 10, 10, 10, 10, 10)
	w := wk(1)
	lifts := []Lift{
		{Start: w, End: w, Bps: 20000}, {Start: w, End: w, Bps: 15000}, // 3.0x
		{RegionID: "r1", Start: wk(2), End: wk(2), Bps: 100000}, {Start: wk(2), End: wk(2), Bps: 30000}, // 30x -> 10x
	}
	got, _ := Project(Input{Region: "r1", CurrentWeek: cw, Units: u, Lifts: lifts})
	if got[0].Units != 30 || got[1].Units != 100 {
		t.Fatalf("rows = %+v, want 30 then 100 (cap 10x)", got[:2])
	}
}

func TestAnEntryOfAnotherRegionDoesNotLiftThisRegion(t *testing.T) {
	u := history(10, 10, 10, 10, 10, 10, 10, 10)
	lifts := []Lift{{RegionID: "r2", Start: wk(1), End: wk(1), Bps: 50000}}
	got, _ := Project(Input{Region: "r1", CurrentWeek: cw, Units: u, Lifts: lifts})
	if got[0].Units != 10 {
		t.Fatalf("units = %d, want 10", got[0].Units)
	}
}

func TestRoundingIsHalfUp(t *testing.T) {
	// 10/8 = 1.25 -> 1; 12/8 = 1.5 -> 2; 14/8 = 1.75 -> 2
	for sum, want := range map[int]int{10: 1, 12: 2, 14: 2, 0: 0} {
		got, _ := Project(Input{Region: "r1", CurrentWeek: cw, Units: map[time.Time]int{wk(-1): sum}})
		if got[0].Units != want {
			t.Fatalf("sum %d -> %d, want %d", sum, got[0].Units, want)
		}
	}
}

func TestOverlaps(t *testing.T) {
	l := Lift{Start: date(12, 13), End: date(12, 14), Bps: 20000} // Sun and Mon
	if !l.Overlaps("r1", wk(0)) || !l.Overlaps("r1", wk(1)) || l.Overlaps("r1", wk(2)) || l.Overlaps("r1", wk(-1)) {
		t.Fatal("an entry overlaps the weeks its dates touch, and only those")
	}
	if (Lift{RegionID: "r2", Start: date(12, 7), End: date(12, 7)}).Overlaps("r1", wk(0)) {
		t.Fatal("a regional entry must not overlap another region")
	}
}

func TestHorizonUnitsWeighsEachWeekByTheDaysOfTheHorizonInIt(t *testing.T) {
	rows := map[time.Time]int{wk(0): 70, wk(1): 140, wk(2): 14}
	// 14 days from Thursday of week 0: 4 days of week 0, 7 of week 1, 3 of week 2.
	from := wk(0).AddDate(0, 0, 3)
	if got, want := HorizonUnits(rows, from, 14), (70*4+140*7+14*3+6)/7; got != want {
		t.Fatalf("HorizonUnits = %d, want %d", got, want)
	}
	if !HasRow(rows, from, 14) || HasRow(rows, wk(5), 14) {
		t.Fatal("HasRow: a row inside the horizon, none outside it")
	}
	if got := HorizonUnits(map[time.Time]int{}, from, 14); got != 0 {
		t.Fatalf("no rows is 0, got %d", got)
	}
}

func TestHorizonUnitsCarriesTheLastKnownWeekForward(t *testing.T) {
	rows := map[time.Time]int{wk(0): 7}
	if got := HorizonUnits(rows, wk(0), 21); got != 21 { // 3 weeks x 7
		t.Fatalf("HorizonUnits = %d, want 21", got)
	}
}

func TestScoreAndWAPE(t *testing.T) {
	acc := Score([]Pair{{"a", 10, 12}, {"b", 5, 0}, {"c", 0, 8}})
	if acc.Forecast != 15 || acc.Actual != 20 || acc.AbsError != 2+5+8 || acc.Items != 3 {
		t.Fatalf("accuracy = %+v", acc)
	}
	w, ok := acc.WAPE()
	if !ok || w != 15.0/20.0 {
		t.Fatalf("wape = %v %v", w, ok)
	}
	if _, ok := Score([]Pair{{"a", 4, 0}}).WAPE(); ok {
		t.Fatal("WAPE is null when the actual demand is zero")
	}
}

func TestHorizonUnitsTakesTheFirstKnownWeekForAWeekBeforeIt(t *testing.T) {
	rows := map[time.Time]int{wk(1): 7}
	if got := HorizonUnits(rows, wk(0), 14); got != 14 {
		t.Fatalf("HorizonUnits = %d, want 14", got)
	}
}
