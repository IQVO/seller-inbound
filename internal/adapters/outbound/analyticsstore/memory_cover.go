package analyticsstore

import (
	"context"
	"sort"
	"time"

	"github.com/claudioed/seller-inbound/internal/analytics/report"
)

// memCover is one seller_cover_events row.
type memCover struct {
	eventID string
	seller  string
	item    string
	low     bool
	at      time.Time
}

func (m *MemoryStore) applyCover(e report.Event) {
	m.covers = append(m.covers, memCover{eventID: e.EventID, seller: e.SellerID, item: e.CatalogItemID, low: e.Low, at: e.OccurredAt.UTC()})
}

type pairKey struct{ seller, item string }

// CoverDays implements report.Reader: per UTC day with an event in the range,
// the latest state of every pair up to the end of that day.
func (m *MemoryStore) CoverDays(_ context.Context, r report.Range) ([]report.DayCover, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	days := map[time.Time]bool{}
	for _, c := range m.covers {
		if inRange(r, c.at) {
			days[utcDay(c.at)] = true
		}
	}
	out := make([]report.DayCover, 0, len(days))
	for day := range days {
		end := day.Add(24 * time.Hour)
		latest := map[pairKey]memCover{}
		for _, c := range m.covers {
			k := pairKey{c.seller, c.item}
			cur, ok := latest[k]
			if c.at.Before(end) && (!ok || c.at.After(cur.at) || (c.at.Equal(cur.at) && c.eventID > cur.eventID)) {
				latest[k] = c
			}
		}
		d := report.DayCover{Day: day, Assessed: len(latest)}
		for _, c := range latest {
			if c.low {
				d.Low++
			}
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day.Before(out[j].Day) })
	return out, nil
}
