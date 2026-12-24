-- ADR 0026: when receiving of a shipment last made progress, and when its
-- current receipt stall was flagged (NULL = not stalled). A shipment already
-- RECEIVING has no recorded receipt instant: the migration time is the best
-- available one, so such a shipment gets a full stall grace from the upgrade.
-- The partial index serves the stalled receipt page of the overdue sweep.
ALTER TABLE inbound_shipments
    ADD COLUMN last_receipt_at TIMESTAMPTZ,
    ADD COLUMN receipt_stalled_at TIMESTAMPTZ;

UPDATE inbound_shipments SET last_receipt_at = now() WHERE state = 'RECEIVING';

CREATE INDEX inbound_shipments_stalled_receipt_candidates
    ON inbound_shipments (last_receipt_at, shipment_id)
    WHERE state = 'RECEIVING' AND receipt_stalled_at IS NULL;
