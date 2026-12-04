-- Demand forecast and the event calendar (ADR 0019).

-- DemandCalendarEntry: the planner's declared input. Retired, never deleted.
-- region_id '' = every region. revision is the aggregate version.
CREATE TABLE demand_calendar_entries (
    entry_id    TEXT        PRIMARY KEY,
    kind        TEXT        NOT NULL CHECK (kind IN ('HOLIDAY', 'DEAL_EVENT', 'OTHER')),
    region_id   TEXT        NOT NULL DEFAULT '',
    start_date  DATE        NOT NULL,
    end_date    DATE        NOT NULL,
    lift_bps    INTEGER     NOT NULL CHECK (lift_bps BETWEEN 1 AND 100000),
    state       TEXT        NOT NULL CHECK (state IN ('ACTIVE', 'RETIRED')),
    revision    BIGINT      NOT NULL CHECK (revision >= 1),
    created_at  TIMESTAMPTZ NOT NULL,
    retired_at  TIMESTAMPTZ,
    CHECK (end_date >= start_date AND end_date - start_date <= 30)
);

CREATE INDEX idx_demand_calendar_state_start ON demand_calendar_entries (state, start_date, entry_id);

-- The forecast read model: one row per (method, item, region, ISO week).
-- week_start is the Monday (UTC). A row is frozen once its week starts; the
-- repository never rewrites one (SaveForecasts' frozenThrough).
CREATE TABLE demand_forecast_view (
    method            TEXT        NOT NULL,
    catalog_item_id   TEXT        NOT NULL,
    region_id         TEXT        NOT NULL,
    week_start        DATE        NOT NULL CHECK (EXTRACT(ISODOW FROM week_start) = 1),
    forecast_units    INTEGER     NOT NULL CHECK (forecast_units >= 0),
    calendar_revision INTEGER     NOT NULL CHECK (calendar_revision >= 0),
    computed_at       TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (method, catalog_item_id, region_id, week_start)
);

CREATE INDEX idx_demand_forecast_week ON demand_forecast_view (method, week_start);

-- Accuracy: one row per (method, region, week), inserted once.
CREATE TABLE demand_forecast_scores (
    method          TEXT        NOT NULL,
    region_id       TEXT        NOT NULL,
    week_start      DATE        NOT NULL CHECK (EXTRACT(ISODOW FROM week_start) = 1),
    forecast_units  INTEGER     NOT NULL CHECK (forecast_units >= 0),
    actual_units    INTEGER     NOT NULL CHECK (actual_units >= 0),
    abs_error_units INTEGER     NOT NULL CHECK (abs_error_units >= 0),
    item_count      INTEGER     NOT NULL CHECK (item_count >= 0),
    scored_at       TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (method, region_id, week_start)
);
