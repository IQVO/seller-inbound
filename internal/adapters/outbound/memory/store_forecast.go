package memory

import (
	"context"
	"sort"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/demandcalendar"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
)

var (
	_ ports.DemandCalendar = (*DemandCalendar)(nil)
	_ ports.ForecastStore  = (*ForecastStore)(nil)
)

// forecastKey is the key of a forecast row and of a score; item is empty for a score.
type forecastKey struct {
	method, item, region string
	week                 time.Time
}

// DemandCalendar is the in-memory ports.DemandCalendar.
type DemandCalendar struct{ s *Store }

// Get returns the entry or ports.ErrNotFound.
func (r *DemandCalendar) Get(ctx context.Context, id demandcalendar.ID) (*demandcalendar.Entry, error) {
	defer r.s.enter(ctx)()
	snap, ok := r.s.calendar[id]
	if !ok {
		return nil, ports.ErrNotFound
	}
	return demandcalendar.Restore(snap)
}

// Save stores the entry under the concurrency rule.
func (r *DemandCalendar) Save(ctx context.Context, e *demandcalendar.Entry) error {
	defer r.s.enter(ctx)()
	snap := e.Snapshot()
	old, ok := r.s.calendar[snap.ID]
	if !versionOK(old.Revision, ok, snap.Revision) {
		return ports.ErrConcurrentUpdate
	}
	r.s.calendar[snap.ID] = snap
	return nil
}

// List returns the entries ordered by start date then id.
func (r *DemandCalendar) List(ctx context.Context, regionID string, state demandcalendar.State) ([]*demandcalendar.Entry, error) {
	defer r.s.enter(ctx)()
	var snaps []demandcalendar.Snapshot
	for _, snap := range r.s.calendar {
		if state != "" && snap.State != state {
			continue
		}
		if regionID != "" && snap.RegionID != "" && snap.RegionID != regionID {
			continue
		}
		snaps = append(snaps, snap)
	}
	sort.Slice(snaps, func(i, j int) bool {
		if !snaps[i].StartDate.Equal(snaps[j].StartDate) {
			return snaps[i].StartDate.Before(snaps[j].StartDate)
		}
		return snaps[i].ID < snaps[j].ID
	})
	out := make([]*demandcalendar.Entry, 0, len(snaps))
	for _, snap := range snaps {
		e, err := demandcalendar.Restore(snap)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// ForecastStore is the in-memory ports.ForecastStore.
type ForecastStore struct{ s *Store }

// WeeklyDemand sums the live lines per (item, region, ISO week) of [from, to).
func (r *ForecastStore) WeeklyDemand(ctx context.Context, from, to time.Time) ([]forecast.WeeklyDemand, error) {
	defer r.s.enter(ctx)()
	sums := map[forecastKey]int{}
	for _, lines := range r.s.demand {
		for _, l := range lines {
			region := r.s.nodes[l.NodeID].RegionID
			if region == "" || l.ReleasedAt.Before(from) || !l.ReleasedAt.Before(to) {
				continue
			}
			sums[forecastKey{item: l.CatalogItemID, region: region, week: forecast.WeekStart(l.ReleasedAt)}] += l.Quantity
		}
	}
	out := make([]forecast.WeeklyDemand, 0, len(sums))
	for k, u := range sums {
		out = append(out, forecast.WeeklyDemand{CatalogItemID: k.item, RegionID: k.region, WeekStart: k.week, Units: u})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.RegionID != b.RegionID {
			return a.RegionID < b.RegionID
		}
		if a.CatalogItemID != b.CatalogItemID {
			return a.CatalogItemID < b.CatalogItemID
		}
		return a.WeekStart.Before(b.WeekStart)
	})
	return out, nil
}

// SaveForecasts upserts the rows after the current week; frozen rows stay.
func (r *ForecastStore) SaveForecasts(ctx context.Context, rows []forecast.StoredRow, frozenThrough time.Time) (int, error) {
	defer r.s.enter(ctx)()
	n := 0
	for _, row := range rows {
		if !row.WeekStart.After(frozenThrough) {
			continue
		}
		row.WeekStart, row.ComputedAt = row.WeekStart.UTC(), row.ComputedAt.UTC()
		r.s.forecasts[forecastKey{row.Method, row.CatalogItemID, row.RegionID, row.WeekStart}] = row
		n++
	}
	return n, nil
}

// Forecasts answers the method's rows of [from, to).
func (r *ForecastStore) Forecasts(ctx context.Context, method, catalogItemID, regionID string, from, to time.Time) ([]forecast.StoredRow, error) {
	defer r.s.enter(ctx)()
	out := []forecast.StoredRow{}
	for _, row := range r.s.forecasts {
		if row.Method != method || row.WeekStart.Before(from) || !row.WeekStart.Before(to) ||
			(catalogItemID != "" && row.CatalogItemID != catalogItemID) || (regionID != "" && row.RegionID != regionID) {
			continue
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.RegionID != b.RegionID {
			return a.RegionID < b.RegionID
		}
		if a.CatalogItemID != b.CatalogItemID {
			return a.CatalogItemID < b.CatalogItemID
		}
		return a.WeekStart.Before(b.WeekStart)
	})
	return out, nil
}

// ForecastWeeks answers the distinct week starts of the method's rows in [from, to).
func (r *ForecastStore) ForecastWeeks(ctx context.Context, method string, from, to time.Time) ([]time.Time, error) {
	defer r.s.enter(ctx)()
	seen := map[time.Time]bool{}
	out := []time.Time{}
	for _, row := range r.s.forecasts {
		if row.Method == method && !row.WeekStart.Before(from) && row.WeekStart.Before(to) && !seen[row.WeekStart] {
			seen[row.WeekStart] = true
			out = append(out, row.WeekStart)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return out, nil
}

// LastComputedAt is the newest computed_at of the method's rows.
func (r *ForecastStore) LastComputedAt(ctx context.Context, method string) (time.Time, bool, error) {
	defer r.s.enter(ctx)()
	var last time.Time
	for _, row := range r.s.forecasts {
		if row.Method == method && row.ComputedAt.After(last) {
			last = row.ComputedAt
		}
	}
	return last, !last.IsZero(), nil
}

// SaveScore inserts the score unless the key already has one.
func (r *ForecastStore) SaveScore(ctx context.Context, sc forecast.ScoreRow) (bool, error) {
	defer r.s.enter(ctx)()
	sc.WeekStart, sc.ScoredAt = sc.WeekStart.UTC(), sc.ScoredAt.UTC()
	k := forecastKey{method: sc.Method, region: sc.RegionID, week: sc.WeekStart}
	if _, ok := r.s.scores[k]; ok {
		return false, nil
	}
	r.s.scores[k] = sc
	return true, nil
}

// Scores answers the method's scores of [from, to), by week then region.
func (r *ForecastStore) Scores(ctx context.Context, method string, from, to time.Time) ([]forecast.ScoreRow, error) {
	defer r.s.enter(ctx)()
	out := []forecast.ScoreRow{}
	for _, sc := range r.s.scores {
		if sc.Method == method && !sc.WeekStart.Before(from) && sc.WeekStart.Before(to) {
			out = append(out, sc)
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
