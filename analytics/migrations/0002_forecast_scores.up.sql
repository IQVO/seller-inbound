-- seller-inbound analytics read model: demand forecast scores and the placement
-- hit rate (ADR 0019). A projection of this context's own two topics, like
-- everything in this database; it can be dropped and rebuilt from them.

-- One row per demandforecast.DemandForecastScored, keyed by the score id
-- (`<method>:<regionId>:<weekStart>`): the same score published twice under two
-- CloudEvents ids is one fact (the projection inserts ON CONFLICT DO NOTHING).
CREATE TABLE forecast_scores (
    score_id        TEXT        PRIMARY KEY CHECK (score_id <> ''),
    event_id        TEXT        NOT NULL,
    method          TEXT        NOT NULL CHECK (method <> ''),
    region_id       TEXT        NOT NULL CHECK (region_id <> ''),
    week_start      DATE        NOT NULL CHECK (EXTRACT(ISODOW FROM week_start) = 1),
    forecast_units  INTEGER     NOT NULL CHECK (forecast_units >= 0),
    actual_units    INTEGER     NOT NULL CHECK (actual_units >= 0),
    abs_error_units INTEGER     NOT NULL CHECK (abs_error_units >= 0),
    item_count      INTEGER     NOT NULL CHECK (item_count >= 0),
    scored_at       TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_forecast_scores_week ON forecast_scores (method, week_start, region_id);

-- The node that received a shipment (InboundShipmentReceived.nodeId); '' for a
-- receipt projected before this column existed.
ALTER TABLE shipment_receipts ADD COLUMN node_id TEXT NOT NULL DEFAULT '';

-- The nodes a placement advisory named (the `suggestions` array of
-- PlacementPlanSuggested). An advisory with no suggestion has no row.
CREATE TABLE placement_advisory_nodes (
    event_id        TEXT    NOT NULL REFERENCES placement_advisories (event_id) ON DELETE CASCADE,
    plan_id         TEXT    NOT NULL CHECK (plan_id <> ''),
    node_id         TEXT    NOT NULL CHECK (node_id <> ''),
    region_id       TEXT    NOT NULL CHECK (region_id <> ''),
    suggested_units INTEGER NOT NULL CHECK (suggested_units >= 1),
    PRIMARY KEY (event_id, node_id)
);

-- The hit-rate join looks the receipts of one seller up by node.
CREATE INDEX idx_shipment_receipts_seller_node ON shipment_receipts (seller_id, node_id, received_at);
