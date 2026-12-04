-- seller-inbound analytics read model: the placement options a seller chose
-- for a DRAFT inbound plan (ADR 0023). A projection of this context's own
-- analytics topic; it can be dropped and rebuilt from it.

-- One row per InboundPlacementConfirmed (a call of the placement confirmation:
-- a plan may carry several, each is a fact). The report counts them per UTC day.
CREATE TABLE placement_choices (
    event_id              TEXT        PRIMARY KEY CHECK (event_id <> ''),
    plan_id               TEXT        NOT NULL CHECK (plan_id <> ''),
    seller_id             TEXT        NOT NULL CHECK (seller_id <> ''),
    kind                  TEXT        NOT NULL CHECK (kind IN ('CURRENT', 'BEST_SINGLE', 'OPTIMIZED_SPLIT')),
    effort_band           TEXT        NOT NULL CHECK (effort_band IN ('LOW', 'MEDIUM', 'HIGH')),
    forecast_coverage_bps INTEGER     CHECK (forecast_coverage_bps BETWEEN 0 AND 10000),
    rehomed               BOOLEAN     NOT NULL,
    confirmed_at          TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_placement_choices_day ON placement_choices (confirmed_at);
