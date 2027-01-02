// Package forecast is the pure method of the forward regional demand forecast
// (ADR 0019): seasonal-calendar-v1, the horizon read the placement basis uses
// and the accuracy (WAPE) of a forecast week. Integer arithmetic only, so a
// re-run on the same facts gives the same rows.
package forecast

import (
	"sort"
	"time"
)

// Method is the method string stored on every row. A changed formula is a new
// string; the old rows stay.
const Method = "seasonal-calendar-v1"

// The parameters of seasonal-calendar-v1.
const (
	HistoryWeeks = 8 // complete ISO weeks the base is the mean of
	MinWeeks     = 4 // weeks that must remain after the event weeks are left out
	HorizonWeeks = 13
	NeutralBps   = 10000  // a lift of 10000 basis points has no effect
	MaxLiftBps   = 100000 // the product of lifts is capped at 10x
)

// WeekStart is Monday 00:00 UTC of the ISO week t falls in.
func WeekStart(t time.Time) time.Time {
	d := t.UTC().Truncate(24 * time.Hour)
	back := (int(d.Weekday()) + 6) % 7
	return d.AddDate(0, 0, -back)
}

// Lift is one ACTIVE calendar entry as the method sees it: an inclusive range
// of UTC dates, an optional region (empty = every region) and the lift in
// basis points.
type Lift struct {
	RegionID string
	Start    time.Time
	End      time.Time
	Bps      int
}

// Overlaps reports whether the entry applies to region and touches the week
// that starts at weekStart (its dates meet [weekStart, weekStart+6d]).
func (l Lift) Overlaps(region string, weekStart time.Time) bool {
	if l.RegionID != "" && l.RegionID != region {
		return false
	}
	return !l.Start.After(weekStart.AddDate(0, 0, 6)) && !l.End.Before(weekStart)
}

// Input is what the method needs for one (item, region).
type Input struct {
	Region      string
	CurrentWeek time.Time         // Monday of the current week
	Units       map[time.Time]int // released units per week start; a missing week is 0
	Lifts       []Lift            // the ACTIVE entries
}

// Row is one forecast week.
type Row struct {
	WeekStart time.Time
	Units     int
}

// Project is seasonal-calendar-v1 for one (item, region). It answers the
// HorizonWeeks weeks after the current one, or ok=false (no row at all) when
// fewer than MinWeeks of the last HistoryWeeks complete weeks remain after
// the weeks that overlap an event with a real lift are left out.
func Project(in Input) (rows []Row, ok bool) {
	sum, kept := 0, 0
	for i := 1; i <= HistoryWeeks; i++ {
		w := in.CurrentWeek.AddDate(0, 0, -7*i)
		if eventWeek(in, w) {
			continue
		}
		sum += in.Units[w]
		kept++
	}
	if kept < MinWeeks {
		return nil, false
	}
	rows = make([]Row, 0, HorizonWeeks)
	for i := range HorizonWeeks { // a range loop: no mutant can make it append forever
		w := in.CurrentWeek.AddDate(0, 0, 7*(i+1))
		rows = append(rows, Row{WeekStart: w, Units: roundDiv(sum*liftProduct(in, w), kept*NeutralBps)})
	}
	return rows, true
}

func eventWeek(in Input, w time.Time) bool {
	for _, l := range in.Lifts {
		if l.Bps != NeutralBps && l.Overlaps(in.Region, w) {
			return true
		}
	}
	return false
}

// liftProduct is the product of the overlapping lifts in basis points, each
// step rounded half up, capped at MaxLiftBps.
func liftProduct(in Input, w time.Time) int {
	p := NeutralBps
	for _, l := range in.Lifts {
		if l.Overlaps(in.Region, w) {
			p = roundDiv(p*l.Bps, NeutralBps)
			if p > MaxLiftBps {
				p = MaxLiftBps
			}
		}
	}
	return p
}

// roundDiv is a/b rounded half up for a >= 0, b > 0.
func roundDiv(a, b int) int { return (2*a + b) / (2 * b) }

// HorizonUnits is the forecast over `days` days starting at `from`: each
// week's units weighted by the days of the horizon that fall in it, over 7,
// rounded up. A week after the last known one carries that last value, and a
// week before the first known one takes the first (the row of the current week
// does not exist on the first pass).
func HorizonUnits(rows map[time.Time]int, from time.Time, days int) int {
	weeks := make([]time.Time, 0, len(rows))
	for w := range rows {
		weeks = append(weeks, w)
	}
	if len(weeks) == 0 {
		return 0
	}
	sort.Slice(weeks, func(i, j int) bool { return weeks[i].Before(weeks[j]) })
	first, last := weeks[0], weeks[len(weeks)-1]
	day := from.UTC().Truncate(24 * time.Hour)
	weighted := 0
	for i := 0; i < days; i++ {
		w := WeekStart(day.AddDate(0, 0, i))
		if w.After(last) {
			w = last
		} else if w.Before(first) {
			w = first
		}
		weighted += rows[w]
	}
	return (weighted + 6) / 7
}

// HasRow reports whether any row's week meets the horizon [from, from+days).
func HasRow(rows map[time.Time]int, from time.Time, days int) bool {
	first := WeekStart(from)
	end := from.UTC().Truncate(24*time.Hour).AddDate(0, 0, days)
	for w := range rows {
		if !w.Before(first) && w.Before(end) {
			return true
		}
	}
	return false
}

// Pair is one item's forecast and actual units for a (region, week).
type Pair struct {
	Item     string
	Forecast int
	Actual   int
}

// Accuracy is the sums behind a WAPE.
type Accuracy struct {
	Forecast, Actual, AbsError, Items int
}

// Score sums the pairs. An item with actual demand and no forecast arrives
// with Forecast 0 (the caller joins them).
func Score(pairs []Pair) Accuracy {
	var a Accuracy
	for _, p := range pairs {
		a.Forecast += p.Forecast
		a.Actual += p.Actual
		d := p.Forecast - p.Actual
		if d < 0 {
			d = -d
		}
		a.AbsError += d
		a.Items++
	}
	return a
}

// WAPE is sum|forecast - actual| / sum(actual); ok is false when the actual
// demand is zero (the error is then not defined).
func (a Accuracy) WAPE() (float64, bool) {
	if a.Actual == 0 {
		return 0, false
	}
	return float64(a.AbsError) / float64(a.Actual), true
}
