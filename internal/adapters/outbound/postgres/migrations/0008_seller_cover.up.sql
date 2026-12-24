-- Capacity outlook and days of supply (ADR 0021).

-- The seller whose stock a released line takes (order-sourcing's lines[].ownerRef).
-- '' = operator-owned, or recorded before this column: no seller demand.
ALTER TABLE demand_heat_lines
    ADD COLUMN owner_ref TEXT NOT NULL DEFAULT '';

CREATE INDEX idx_demand_heat_owner ON demand_heat_lines (owner_ref, released_at) WHERE owner_ref <> '';

-- Owner-scoped stock: the available units of one seller's item at one node,
-- from ListingAvailabilityChanged carrying an ownerRef that is a known seller.
-- listing_availability (keyed by item and node) is NOT touched.
CREATE TABLE seller_stock_view (
    seller_id       TEXT        NOT NULL,
    catalog_item_id TEXT        NOT NULL,
    node_id         TEXT        NOT NULL,
    available_qty   INTEGER     NOT NULL CHECK (available_qty >= 0),
    as_of           TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (seller_id, catalog_item_id, node_id)
);

-- The last assessment of each (seller, item) with demand (rule cover-v1).
CREATE TABLE seller_item_cover (
    seller_id       TEXT        NOT NULL,
    catalog_item_id TEXT        NOT NULL,
    low             BOOLEAN     NOT NULL,
    cover_back_days NUMERIC(12, 2) NOT NULL CHECK (cover_back_days >= 0),
    cover_fwd_days  NUMERIC(12, 2) NOT NULL CHECK (cover_fwd_days >= 0),
    forward_basis   TEXT        NOT NULL CHECK (forward_basis IN ('FORECAST', 'TRAILING_ONLY')),
    assessed_at     TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (seller_id, catalog_item_id)
);
