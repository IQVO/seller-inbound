package report

import (
	"math"
	"sort"
	"time"
)

// shareFactor is the four decimals of a rate (ADR 0005 A3).
const shareFactor = 10000

// WithCover merges the per-day cover counts into the performance rows: the
// counts and the low-cover share of the day. A day only the cover knows becomes
// a row of its own; a day without cover has zero counts and no share. The input
// rows are not modified; the result is never nil and ordered by day.
func WithCover(rows []PerformanceRow, covers []DayCover) []PerformanceRow {
	out := make([]PerformanceRow, len(rows))
	copy(out, rows)
	index := map[time.Time]int{}
	for i, r := range out {
		index[r.Day] = i
	}
	for _, c := range covers {
		i, ok := index[c.Day]
		if !ok {
			out = append(out, PerformanceRow{Day: c.Day, ReceivedByItem: []ReceivedItem{}})
			i = len(out) - 1
			index[c.Day] = i
		}
		out[i].AssessedItems, out[i].LowCoverItems = c.Assessed, c.Low
		if c.Assessed > 0 {
			share := math.Round(float64(c.Low)/float64(c.Assessed)*shareFactor) / shareFactor
			out[i].LowCoverShare = &share
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day.Before(out[j].Day) })
	return out
}
