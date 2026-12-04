package analyticsstore

import (
	"context"
	"sort"
	"time"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

// memChoice is one placement_choices row.
type memChoice struct {
	kind string
	bps  *int
	at   time.Time
}

func (m *MemoryStore) applyChoice(e report.Event) {
	m.choices = append(m.choices, memChoice{kind: e.OptionKind, bps: e.CoverageBps, at: e.OccurredAt.UTC()})
}

// ChoiceDays implements report.Reader.
func (m *MemoryStore) ChoiceDays(_ context.Context, r report.Range) ([]report.DayChoices, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	byDay := map[time.Time]*report.DayChoices{}
	for _, c := range m.choices {
		if !inRange(r, c.at) {
			continue
		}
		day := utcDay(c.at)
		d := byDay[day]
		if d == nil {
			d = &report.DayChoices{Day: day}
			byDay[day] = d
		}
		d.Choices++
		if c.kind == "OPTIMIZED_SPLIT" {
			d.Optimized++
		}
		if c.bps != nil {
			d.CoverageSum += *c.bps
			d.CoverageCount++
		}
	}
	out := make([]report.DayChoices, 0, len(byDay))
	for _, d := range byDay {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day.Before(out[j].Day) })
	return out, nil
}
