package report

import (
	"math"
	"sort"
	"time"
)

// meanFactor is the two decimals of a mean in basis points.
const meanFactor = 100

// WithChoices merges the per-day placement choices into the performance rows
// (ADR 0023): the count, the optimized-split count and share, and the mean
// forecast coverage of the choices that carry one. A day only the choices know
// becomes a row of its own; a day without choices has zero counts and no share.
// The input rows are not modified; the result is never nil and ordered by day.
func WithChoices(rows []PerformanceRow, choices []DayChoices) []PerformanceRow {
	out := make([]PerformanceRow, len(rows))
	copy(out, rows)
	index := map[time.Time]int{}
	for i, r := range out {
		index[r.Day] = i
	}
	for _, c := range choices {
		i, ok := index[c.Day]
		if !ok {
			out = append(out, PerformanceRow{Day: c.Day, ReceivedByItem: []ReceivedItem{}})
			i = len(out) - 1
			index[c.Day] = i
		}
		out[i].PlacementChoices, out[i].OptimizedSplitChoices = c.Choices, c.Optimized
		if c.Choices > 0 {
			share := math.Round(float64(c.Optimized)/float64(c.Choices)*shareFactor) / shareFactor
			out[i].OptimizedSplitShare = &share
		}
		if c.CoverageCount > 0 {
			mean := math.Round(float64(c.CoverageSum)/float64(c.CoverageCount)*meanFactor) / meanFactor
			out[i].MeanForecastCoverageBps = &mean
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day.Before(out[j].Day) })
	return out
}

// choiceMissing checks the payload of an InboundPlacementConfirmed: a known
// option kind and effort band, and a coverage in 0..10000 when present.
func (e Event) choiceMissing() string {
	return firstMissing(
		required{"kind CURRENT, BEST_SINGLE or OPTIMIZED_SPLIT", e.OptionKind == "CURRENT" || e.OptionKind == "BEST_SINGLE" || e.OptionKind == "OPTIMIZED_SPLIT"},
		required{"effortBand LOW, MEDIUM or HIGH", e.EffortBand == "LOW" || e.EffortBand == "MEDIUM" || e.EffortBand == "HIGH"},
		required{"forecastCoverageBps in 0..10000", e.CoverageBps == nil || (*e.CoverageBps >= 0 && *e.CoverageBps <= 10000)},
	)
}
