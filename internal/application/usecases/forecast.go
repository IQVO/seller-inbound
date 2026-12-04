package usecases

import (
	"context"
	"sort"
	"time"

	"github.com/claudioed/seller-inbound/internal/application/views"
	"github.com/claudioed/seller-inbound/internal/domain/demandcalendar"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

const weekDays = 7

// maxForecastQueryWeeks bounds GET /demand-forecasts: two horizons of weeks
// (the 13 ahead and the frozen past), times the regions of the item (ADR 0019).
const maxForecastQueryWeeks = 2 * forecast.HorizonWeeks

// ListDemandForecasts answers the stored forecast of one item, optionally of
// one region, for the weeks that start in [from, to). Weeks are aligned to
// their Monday; the range is at most maxForecastQueryWeeks weeks.
func (s *Service) ListDemandForecasts(ctx context.Context, catalogItemID, regionID string, from, to time.Time) ([]views.ForecastRow, error) {
	if !shared.ValidID(catalogItemID) {
		return nil, shared.Invalid("catalogItemId is required")
	}
	from = forecast.WeekStart(from)
	if !to.After(from) || to.Sub(from) > maxForecastQueryWeeks*weekDays*24*time.Hour {
		return nil, shared.Invalid("to must be after from, at most %d weeks", maxForecastQueryWeeks)
	}
	rows, err := s.d.Forecasts.Forecasts(ctx, forecast.Method, catalogItemID, regionID, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]views.ForecastRow, len(rows))
	for i, r := range rows {
		out[i] = views.ForecastRow{Method: r.Method, CatalogItemID: r.CatalogItemID, RegionID: r.RegionID, WeekStart: r.WeekStart,
			ForecastUnits: r.ForecastUnits, CalendarRevision: r.CalendarRevision, ComputedAt: r.ComputedAt}
	}
	return out, nil
}

// RefreshForecast is one pass of the forecast job (ADR 0019): at most one per
// UTC day. It recomputes the rows of the weeks AFTER the current one (a row is
// frozen once its week starts) and scores every complete week that has
// forecast rows and no score yet.
func (s *Service) RefreshForecast(ctx context.Context) (views.ForecastRefresh, error) {
	now := s.d.Clock.Now().UTC()
	last, ok, err := s.d.Forecasts.LastComputedAt(ctx, forecast.Method)
	if err != nil {
		return views.ForecastRefresh{}, err
	}
	if ok && last.UTC().Truncate(24*time.Hour).Equal(now.Truncate(24*time.Hour)) {
		return views.ForecastRefresh{Skipped: true}, nil
	}
	cw := forecast.WeekStart(now)
	var out views.ForecastRefresh
	if out.Rows, err = s.writeForecasts(ctx, cw, now); err != nil {
		return out, err
	}
	out.Scores, err = s.scoreWeeks(ctx, cw, now)
	return out, err
}

// itemRegion is the key of one forecast series.
type itemRegion struct{ item, region string }

func (s *Service) writeForecasts(ctx context.Context, cw, now time.Time) (int, error) {
	history, err := s.d.Forecasts.WeeklyDemand(ctx, cw.AddDate(0, 0, -weekDays*forecast.HistoryWeeks), cw)
	if err != nil {
		return 0, err
	}
	entries, err := s.d.Calendar.List(ctx, "", "")
	if err != nil {
		return 0, err
	}
	var lifts []forecast.Lift
	var revision int64
	for _, e := range entries {
		revision += e.Snapshot().Revision
		if e.Snapshot().State == demandcalendar.Active {
			lifts = append(lifts, e.Lift())
		}
	}
	series := map[itemRegion]map[time.Time]int{}
	for _, d := range history {
		k := itemRegion{d.CatalogItemID, d.RegionID}
		if series[k] == nil {
			series[k] = map[time.Time]int{}
		}
		series[k][d.WeekStart] += d.Units
	}
	keys := make([]itemRegion, 0, len(series))
	for k := range series {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].region != keys[j].region {
			return keys[i].region < keys[j].region
		}
		return keys[i].item < keys[j].item
	})
	var rows []forecast.StoredRow
	for _, k := range keys {
		projected, ok := forecast.Project(forecast.Input{Region: k.region, CurrentWeek: cw, Units: series[k], Lifts: lifts})
		if !ok {
			continue // not enough history: no row is a fact
		}
		for _, p := range projected {
			rows = append(rows, forecast.StoredRow{Method: forecast.Method, CatalogItemID: k.item, RegionID: k.region,
				WeekStart: p.WeekStart, ForecastUnits: p.Units, CalendarRevision: revision, ComputedAt: now})
		}
	}
	n := 0
	err = s.atomically(ctx, func(ctx context.Context) error {
		var err error
		n, err = s.d.Forecasts.SaveForecasts(ctx, rows, cw)
		return err
	})
	return n, err
}

// scoreWeeks scores the complete weeks (before cw, at most HorizonWeeks back)
// that have forecast rows: one DemandForecastScored per (region, week), once.
func (s *Service) scoreWeeks(ctx context.Context, cw, now time.Time) (int, error) {
	weeks, err := s.d.Forecasts.ForecastWeeks(ctx, forecast.Method, cw.AddDate(0, 0, -weekDays*forecast.HorizonWeeks), cw)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, w := range weeks {
		scores, err := s.scoreWeek(ctx, w, now)
		if err != nil {
			return n, err
		}
		for _, sc := range scores {
			recorded, err := s.recordScore(ctx, sc)
			if err != nil {
				return n, err
			}
			if recorded {
				n++
			}
		}
	}
	return n, nil
}

// scoreWeek pairs, per region, the frozen forecast of the week with what was
// released in it. An item with demand and no forecast counts forecast 0.
func (s *Service) scoreWeek(ctx context.Context, w, now time.Time) ([]forecast.ScoreRow, error) {
	next := w.AddDate(0, 0, weekDays)
	stored, err := s.d.Forecasts.Forecasts(ctx, forecast.Method, "", "", w, next)
	if err != nil {
		return nil, err
	}
	actual, err := s.d.Forecasts.WeeklyDemand(ctx, w, next)
	if err != nil {
		return nil, err
	}
	pairs := map[string]map[string]*forecast.Pair{}
	pair := func(region, item string) *forecast.Pair {
		if pairs[region] == nil {
			pairs[region] = map[string]*forecast.Pair{}
		}
		if pairs[region][item] == nil {
			pairs[region][item] = &forecast.Pair{Item: item}
		}
		return pairs[region][item]
	}
	for _, r := range stored {
		pair(r.RegionID, r.CatalogItemID).Forecast = r.ForecastUnits
	}
	for _, a := range actual {
		pair(a.RegionID, a.CatalogItemID).Actual = a.Units
	}
	regions := make([]string, 0, len(pairs))
	for r := range pairs {
		regions = append(regions, r)
	}
	sort.Strings(regions)
	out := make([]forecast.ScoreRow, 0, len(regions))
	for _, region := range regions {
		var list []forecast.Pair
		for _, p := range pairs[region] {
			list = append(list, *p)
		}
		acc := forecast.Score(list)
		out = append(out, forecast.ScoreRow{Method: forecast.Method, RegionID: region, WeekStart: w, ForecastUnits: acc.Forecast,
			ActualUnits: acc.Actual, AbsErrorUnits: acc.AbsError, ItemCount: acc.Items, ScoredAt: now})
	}
	return out, nil
}

// recordScore inserts the score and appends its event in ONE transaction; a
// score that already exists records nothing, so a replay yields one row and
// one event.
func (s *Service) recordScore(ctx context.Context, sc forecast.ScoreRow) (bool, error) {
	recorded := false
	err := s.atomically(ctx, func(ctx context.Context) error {
		inserted, err := s.d.Forecasts.SaveScore(ctx, sc)
		if err != nil || !inserted {
			return err
		}
		recorded = true
		return s.d.Outbox.Append(ctx, forecast.NewScored(sc))
	})
	return recorded, err
}
