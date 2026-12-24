DROP INDEX IF EXISTS inbound_shipments_stalled_receipt_candidates;
ALTER TABLE inbound_shipments DROP COLUMN receipt_stalled_at, DROP COLUMN last_receipt_at;
