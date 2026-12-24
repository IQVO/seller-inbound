DROP INDEX IF EXISTS inbound_shipments_overdue_candidates;
ALTER TABLE inbound_shipments DROP COLUMN arrival_overdue_at;
