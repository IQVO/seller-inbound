package analyticsstore

import (
	"context"
	"sort"
	"time"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

// applyScore keeps the first fact of a score id: the same (method, region,
// week) published again changes nothing, as the table's unique key does.
func (m *MemoryStore) applyScore(e report.Event) {
	id := e.ScoreID()
	if _, ok := m.scores[id]; ok {
		return
	}
	m.scores[id] = memScore{method: e.Method, row: report.WeekRegionScore{WeekStart: e.WeekStart.UTC(), RegionID: e.RegionID,
		ForecastUnits: e.ForecastUnits, ActualUnits: e.ActualUnits, AbsErrorUnits: e.AbsErrorUnits, ItemCount: e.ItemCount}}
}

// ForecastScores implements report.Reader.
func (m *MemoryStore) ForecastScores(_ context.Context, r report.Range) ([]report.WeekRegionScore, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []report.WeekRegionScore{}
	for _, s := range m.scores {
		if s.method == report.ForecastMethod() && inRange(r, s.row.WeekStart) {
			out = append(out, s.row)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].WeekStart.Equal(out[j].WeekStart) {
			return out[i].WeekStart.Before(out[j].WeekStart)
		}
		return out[i].RegionID < out[j].RegionID
	})
	return out, nil
}

// PlacementWeeks implements report.Reader: per UTC week (Monday) of the
// advisories created in the range that named a node, how many were followed
// within PlacementHitDays() by a receipt of the same seller with a line of the
// same item at a node they named.
func (m *MemoryStore) PlacementWeeks(_ context.Context, r report.Range) ([]report.WeekPlacement, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	weeks := map[time.Time]*report.WeekPlacement{}
	for _, a := range m.advisories {
		if len(a.nodes) == 0 || !inRange(r, a.at) {
			continue
		}
		w := utcWeek(a.at)
		if weeks[w] == nil {
			weeks[w] = &report.WeekPlacement{WeekStart: w}
		}
		weeks[w].Advisories++
		if m.followed(a) {
			weeks[w].Hits++
		}
	}
	out := make([]report.WeekPlacement, 0, len(weeks))
	for _, w := range weeks {
		out = append(out, *w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].WeekStart.Before(out[j].WeekStart) })
	return out, nil
}

// followed reports whether a receipt at one of the advisory's nodes, of the
// same seller and with a line of the same item, came in [created, created+28d).
func (m *MemoryStore) followed(a memAdvisory) bool {
	until := a.at.AddDate(0, 0, report.PlacementHitDays())
	for _, rc := range m.receipts {
		if rc.seller != a.seller || !a.nodes[rc.node] || rc.at.Before(a.at) || !rc.at.Before(until) {
			continue
		}
		for _, l := range rc.lines {
			if l.CatalogItemID == a.item {
				return true
			}
		}
	}
	return false
}

// utcWeek is Monday 00:00 UTC of the ISO week t falls in.
func utcWeek(t time.Time) time.Time {
	d := utcDay(t)
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
}
