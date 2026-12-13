-- ADR 0025: when the arrival of a SHIPPED shipment was flagged overdue
-- (NULL = never). The partial index serves the overdue sweep's keyset page.
ALTER TABLE inbound_shipments
    ADD COLUMN arrival_overdue_at TIMESTAMPTZ;

CREATE INDEX inbound_shipments_overdue_candidates
    ON inbound_shipments (shipped_at, shipment_id)
    WHERE state = 'SHIPPED' AND arrival_overdue_at IS NULL;
