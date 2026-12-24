-- seller-inbound analytics read model: the days-of-supply state changes
-- (ADR 0021). A projection of this context's own analytics topic; it can be
-- dropped and rebuilt from it.

-- One row per SellerItemCoverChanged (a state-change fact: the first assessment
-- of a seller's item and every change of `low`). The report reads the latest
-- row per (seller, item) up to the end of a day.
CREATE TABLE seller_cover_events (
    event_id        TEXT           PRIMARY KEY CHECK (event_id <> ''),
    seller_id       TEXT           NOT NULL CHECK (seller_id <> ''),
    catalog_item_id TEXT           NOT NULL CHECK (catalog_item_id <> ''),
    low             BOOLEAN        NOT NULL,
    cover_back_days NUMERIC(12, 2) NOT NULL CHECK (cover_back_days >= 0),
    cover_fwd_days  NUMERIC(12, 2) NOT NULL CHECK (cover_fwd_days >= 0),
    forward_basis   TEXT           NOT NULL CHECK (forward_basis IN ('FORECAST', 'TRAILING_ONLY')),
    threshold_days  INTEGER        NOT NULL CHECK (threshold_days >= 1),
    assessed_at     TIMESTAMPTZ    NOT NULL
);

CREATE INDEX idx_seller_cover_events_pair ON seller_cover_events (seller_id, catalog_item_id, assessed_at);
CREATE INDEX idx_seller_cover_events_day ON seller_cover_events (assessed_at);
