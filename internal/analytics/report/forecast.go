package report

import (
	"fmt"
	"time"
)

// ForecastMethod is the forecast method the accuracy report answers for
// (ADR 0019). A function, like the other rules, so tests pin it.
func ForecastMethod() string { return "seasonal-calendar-v1" }

// PlacementHitDays is how long after an advisory a receipt at a node it named
// still counts as a hit (ADR 0019).
func PlacementHitDays() int { return 28 }

// AdvisoryNode is one node a placement advisory named (the `suggestions`
// array of PlacementPlanSuggested).
type AdvisoryNode struct {
	NodeID         string
	RegionID       string
	SuggestedUnits int
}

// ScoreID is the deterministic id of a DemandForecastScored fact:
// `<method>:<regionId>:<weekStart>`, the CloudEvents subject.
func (e Event) ScoreID() string {
	return fmt.Sprintf("%s:%s:%s", e.Method, e.RegionID, e.WeekStart.UTC().Format(dayLayout))
}

// scoreMissing names the first missing or invalid field of a scored forecast.
func (e Event) scoreMissing() string {
	switch {
	case e.Method == "":
		return "method"
	case e.RegionID == "":
		return "regionId"
	case e.WeekStart.IsZero() || e.WeekStart.UTC().Weekday() != time.Monday || !e.WeekStart.Equal(e.WeekStart.UTC().Truncate(24*time.Hour)):
		return "weekStart (a Monday)"
	case e.ForecastUnits < 0 || e.ActualUnits < 0 || e.AbsErrorUnits < 0 || e.ItemCount < 0:
		return "non-negative units and itemCount"
	}
	return ""
}

// WeekRegionScore is what the store aggregates for one (week, region) of the
// method: the sums behind a WAPE.
type WeekRegionScore struct {
	WeekStart     time.Time
	RegionID      string
	ForecastUnits int
	ActualUnits   int
	AbsErrorUnits int
	ItemCount     int
}

// WeekPlacement is what the store aggregates for one UTC week of advisories:
// those that named at least one node, and those followed by a hit.
type WeekPlacement struct {
	WeekStart  time.Time
	Advisories int
	Hits       int
}

// AccuracyRow is one (week, region) of the forecast-accuracy report. WAPE is
// nil when no unit was released that week.
type AccuracyRow struct {
	WeekStart     time.Time
	RegionID      string
	ForecastUnits int
	ActualUnits   int
	WAPE          *float64
	Items         int
}

// AccuracyRows turns the stored sums into report rows, in the input order
// (week, then region). The result is never nil.
func AccuracyRows(in []WeekRegionScore) []AccuracyRow {
	out := make([]AccuracyRow, 0, len(in))
	for _, s := range in {
		row := AccuracyRow{WeekStart: s.WeekStart, RegionID: s.RegionID, ForecastUnits: s.ForecastUnits, ActualUnits: s.ActualUnits, Items: s.ItemCount}
		if s.ActualUnits > 0 {
			w := float64(s.AbsErrorUnits) / float64(s.ActualUnits)
			row.WAPE = &w
		}
		out = append(out, row)
	}
	return out
}

// PlacementRow is one UTC week of the placement hit rate. HitRate is nil when
// the week has no advisory with suggestions.
type PlacementRow struct {
	WeekStart  time.Time
	Advisories int
	Hits       int
	HitRate    *float64
}

// PlacementRows turns the stored counts into report rows, in the input order.
// The result is never nil.
func PlacementRows(in []WeekPlacement) []PlacementRow {
	out := make([]PlacementRow, 0, len(in))
	for _, p := range in {
		row := PlacementRow{WeekStart: p.WeekStart, Advisories: p.Advisories, Hits: p.Hits}
		if p.Advisories > 0 {
			r := float64(p.Hits) / float64(p.Advisories)
			row.HitRate = &r
		}
		out = append(out, row)
	}
	return out
}
