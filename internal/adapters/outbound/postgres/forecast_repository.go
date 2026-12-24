package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/seller-inbound/internal/application/ports"
	"github.com/claudioed/seller-inbound/internal/domain/demandcalendar"
	"github.com/claudioed/seller-inbound/internal/domain/forecast"
)

// DemandCalendarRepo is the Postgres ports.DemandCalendar (ADR 0019).
type DemandCalendarRepo struct{ pool *pgxpool.Pool }

// NewDemandCalendarRepo constructs a DemandCalendarRepo over pool.
func NewDemandCalendarRepo(pool *pgxpool.Pool) *DemandCalendarRepo {
	return &DemandCalendarRepo{pool: pool}
}

var _ ports.DemandCalendar = (*DemandCalendarRepo)(nil)

const calendarColumns = `entry_id, kind, region_id, start_date, end_date, lift_bps, state, revision, created_at, retired_at`

func scanEntry(row pgx.Row) (*demandcalendar.Entry, error) {
	var s demandcalendar.Snapshot
	var retired *time.Time
	if err := row.Scan(&s.ID, &s.Kind, &s.RegionID, &s.StartDate, &s.EndDate, &s.LiftBps, &s.State, &s.Revision, &s.CreatedAt, &retired); err != nil {
		return nil, err
	}
	s.StartDate, s.EndDate, s.CreatedAt = s.StartDate.UTC(), s.EndDate.UTC(), s.CreatedAt.UTC()
	if retired != nil {
		s.RetiredAt = retired.UTC()
	}
	return demandcalendar.Restore(s)
}

// Get returns the entry or ports.ErrNotFound.
func (r *DemandCalendarRepo) Get(ctx context.Context, id demandcalendar.ID) (*demandcalendar.Entry, error) {
	e, err := scanEntry(queryFor(ctx, r.pool).QueryRow(ctx,
		`SELECT `+calendarColumns+` FROM demand_calendar_entries WHERE entry_id = $1`, string(id)))
	if isNoRows(err) {
		return nil, ports.ErrNotFound
	}
	return e, err
}

// Save inserts a new entry (revision 1) or updates the stored revision-1 one.
func (r *DemandCalendarRepo) Save(ctx context.Context, e *demandcalendar.Entry) error {
	s := e.Snapshot()
	q := queryFor(ctx, r.pool)
	if s.Revision == 1 {
		tag, err := q.Exec(ctx, `
			INSERT INTO demand_calendar_entries (`+calendarColumns+`)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			ON CONFLICT (entry_id) DO NOTHING`,
			string(s.ID), string(s.Kind), s.RegionID, s.StartDate, s.EndDate, s.LiftBps, string(s.State), s.Revision, s.CreatedAt, nullTime(s.RetiredAt))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ports.ErrConcurrentUpdate
		}
		return nil
	}
	tag, err := q.Exec(ctx, `
		UPDATE demand_calendar_entries SET state = $2, revision = $3, retired_at = $4
		WHERE entry_id = $1 AND revision = $5`,
		string(s.ID), string(s.State), s.Revision, nullTime(s.RetiredAt), s.Revision-1)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ports.ErrConcurrentUpdate
	}
	return nil
}

// List returns the entries ordered by start date then id.
func (r *DemandCalendarRepo) List(ctx context.Context, regionID string, state demandcalendar.State) ([]*demandcalendar.Entry, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, `
		SELECT `+calendarColumns+` FROM demand_calendar_entries
		WHERE ($1 = '' OR region_id = '' OR region_id = $1) AND ($2 = '' OR state = $2)
		ORDER BY start_date, entry_id`, regionID, string(state))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*demandcalendar.Entry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ForecastRepo is the Postgres ports.ForecastStore (ADR 0019).
type ForecastRepo struct{ pool *pgxpool.Pool }

// NewForecastRepo constructs a ForecastRepo over pool.
func NewForecastRepo(pool *pgxpool.Pool) *ForecastRepo { return &ForecastRepo{pool: pool} }

var _ ports.ForecastStore = (*ForecastRepo)(nil)

// WeeklyDemand sums the live released lines per (item, region, ISO week).
func (r *ForecastRepo) WeeklyDemand(ctx context.Context, from, to time.Time) ([]forecast.WeeklyDemand, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, `
		SELECT d.catalog_item_id, v.region_id,
		       date_trunc('week', d.released_at AT TIME ZONE 'UTC')::date AS week_start, SUM(d.quantity)::int
		FROM demand_heat_lines d
		JOIN node_inbound_views v ON v.node_id = d.node_id
		WHERE d.released_at >= $1 AND d.released_at < $2 AND v.region_id <> ''
		GROUP BY d.catalog_item_id, v.region_id, week_start
		ORDER BY v.region_id, d.catalog_item_id, week_start`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []forecast.WeeklyDemand{}
	for rows.Next() {
		var w forecast.WeeklyDemand
		if err := rows.Scan(&w.CatalogItemID, &w.RegionID, &w.WeekStart, &w.Units); err != nil {
			return nil, err
		}
		w.WeekStart = w.WeekStart.UTC()
		out = append(out, w)
	}
	return out, rows.Err()
}

// SaveForecasts upserts the rows after frozenThrough; frozen weeks are never touched.
func (r *ForecastRepo) SaveForecasts(ctx context.Context, rows []forecast.StoredRow, frozenThrough time.Time) (int, error) {
	q := queryFor(ctx, r.pool)
	n := 0
	for _, row := range rows {
		if !row.WeekStart.After(frozenThrough) {
			continue
		}
		if _, err := q.Exec(ctx, `
			INSERT INTO demand_forecast_view (method, catalog_item_id, region_id, week_start, forecast_units, calendar_revision, computed_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (method, catalog_item_id, region_id, week_start) DO UPDATE SET
				forecast_units = EXCLUDED.forecast_units, calendar_revision = EXCLUDED.calendar_revision,
				computed_at = EXCLUDED.computed_at
			WHERE demand_forecast_view.week_start > $8`,
			row.Method, row.CatalogItemID, row.RegionID, row.WeekStart, row.ForecastUnits, row.CalendarRevision, row.ComputedAt, frozenThrough); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Forecasts answers the method's rows of [from, to).
func (r *ForecastRepo) Forecasts(ctx context.Context, method, catalogItemID, regionID string, from, to time.Time) ([]forecast.StoredRow, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, `
		SELECT method, catalog_item_id, region_id, week_start, forecast_units, calendar_revision, computed_at
		FROM demand_forecast_view
		WHERE method = $1 AND week_start >= $2 AND week_start < $3
		  AND ($4 = '' OR catalog_item_id = $4) AND ($5 = '' OR region_id = $5)
		ORDER BY region_id, catalog_item_id, week_start`, method, from, to, catalogItemID, regionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []forecast.StoredRow{}
	for rows.Next() {
		var f forecast.StoredRow
		if err := rows.Scan(&f.Method, &f.CatalogItemID, &f.RegionID, &f.WeekStart, &f.ForecastUnits, &f.CalendarRevision, &f.ComputedAt); err != nil {
			return nil, err
		}
		f.WeekStart, f.ComputedAt = f.WeekStart.UTC(), f.ComputedAt.UTC()
		out = append(out, f)
	}
	return out, rows.Err()
}

// ForecastWeeks answers the distinct week starts of the method's rows in [from, to).
func (r *ForecastRepo) ForecastWeeks(ctx context.Context, method string, from, to time.Time) ([]time.Time, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, `
		SELECT DISTINCT week_start FROM demand_forecast_view
		WHERE method = $1 AND week_start >= $2 AND week_start < $3 ORDER BY week_start`, method, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []time.Time{}
	for rows.Next() {
		var w time.Time
		if err := rows.Scan(&w); err != nil {
			return nil, err
		}
		out = append(out, w.UTC())
	}
	return out, rows.Err()
}

// LastComputedAt is the newest computed_at of the method's rows.
func (r *ForecastRepo) LastComputedAt(ctx context.Context, method string) (time.Time, bool, error) {
	var at *time.Time
	if err := queryFor(ctx, r.pool).QueryRow(ctx,
		`SELECT max(computed_at) FROM demand_forecast_view WHERE method = $1`, method).Scan(&at); err != nil {
		return time.Time{}, false, err
	}
	if at == nil {
		return time.Time{}, false, nil
	}
	return at.UTC(), true, nil
}

// SaveScore inserts the score unless the key already has one.
func (r *ForecastRepo) SaveScore(ctx context.Context, s forecast.ScoreRow) (bool, error) {
	tag, err := queryFor(ctx, r.pool).Exec(ctx, `
		INSERT INTO demand_forecast_scores (method, region_id, week_start, forecast_units, actual_units, abs_error_units, item_count, scored_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (method, region_id, week_start) DO NOTHING`,
		s.Method, s.RegionID, s.WeekStart, s.ForecastUnits, s.ActualUnits, s.AbsErrorUnits, s.ItemCount, s.ScoredAt)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// Scores answers the method's scores of [from, to), by week then region.
func (r *ForecastRepo) Scores(ctx context.Context, method string, from, to time.Time) ([]forecast.ScoreRow, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, `
		SELECT method, region_id, week_start, forecast_units, actual_units, abs_error_units, item_count, scored_at
		FROM demand_forecast_scores WHERE method = $1 AND week_start >= $2 AND week_start < $3
		ORDER BY week_start, region_id`, method, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []forecast.ScoreRow{}
	for rows.Next() {
		var s forecast.ScoreRow
		if err := rows.Scan(&s.Method, &s.RegionID, &s.WeekStart, &s.ForecastUnits, &s.ActualUnits, &s.AbsErrorUnits, &s.ItemCount, &s.ScoredAt); err != nil {
			return nil, err
		}
		s.WeekStart, s.ScoredAt = s.WeekStart.UTC(), s.ScoredAt.UTC()
		out = append(out, s)
	}
	return out, rows.Err()
}
