-- Fast-node assortment advisory (ADR 0020).

-- The customer order of a released line (order-sourcing's orderId, or the member
-- order of a merged release): the co-occurrence fact. Legacy rows stay '' and
-- are never used for co-occurrence.
ALTER TABLE demand_heat_lines
    ADD COLUMN order_id TEXT NOT NULL DEFAULT '';

CREATE INDEX idx_demand_heat_order ON demand_heat_lines (order_id) WHERE order_id <> '';

-- Seller-declared volume of one unit of an item (inbound plan lines, ADR 0015),
-- the only volume the context knows. The latest declaration wins.
CREATE TABLE item_volume_view (
    catalog_item_id TEXT        PRIMARY KEY,
    unit_volume_dm3 INTEGER     NOT NULL CHECK (unit_volume_dm3 BETWEEN 1 AND 100000),
    as_of           TIMESTAMPTZ NOT NULL
);

-- The fast assortment volume a node declared (0 = none: not a fast node).
ALTER TABLE node_inbound_views
    ADD COLUMN fast_assortment_volume_dm3 INTEGER NOT NULL DEFAULT 0
        CHECK (fast_assortment_volume_dm3 BETWEEN 0 AND 2147483647);

-- The FastAssortmentPlan aggregate: one row per plan, items as JSONB.
CREATE TABLE fast_assortment_plans (
    plan_id              TEXT        PRIMARY KEY,
    node_id              TEXT        NOT NULL,
    region_id            TEXT        NOT NULL,
    method               TEXT        NOT NULL,
    basis                TEXT        NOT NULL CHECK (basis IN ('demand-heat-v1', 'demand-forecast-v1')),
    volume_dm3           INTEGER     NOT NULL CHECK (volume_dm3 >= 1),
    cover_days           INTEGER     NOT NULL CHECK (cover_days BETWEEN 1 AND 28),
    items                JSONB       NOT NULL,
    unknown_volume_items INTEGER     NOT NULL CHECK (unknown_volume_items >= 0),
    spread_orders        INTEGER     NOT NULL CHECK (spread_orders >= 0),
    state                TEXT        NOT NULL CHECK (state IN ('SUGGESTED', 'SUPERSEDED')),
    created_at           TIMESTAMPTZ NOT NULL,
    superseded_at        TIMESTAMPTZ,
    version              BIGINT      NOT NULL CHECK (version >= 1)
);

CREATE INDEX idx_fast_assortment_plans_node ON fast_assortment_plans (node_id, created_at DESC, plan_id DESC);
