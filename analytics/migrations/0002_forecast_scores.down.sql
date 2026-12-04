DROP INDEX IF EXISTS idx_shipment_receipts_seller_node;
DROP TABLE IF EXISTS placement_advisory_nodes;
ALTER TABLE shipment_receipts DROP COLUMN IF EXISTS node_id;
DROP INDEX IF EXISTS idx_forecast_scores_week;
DROP TABLE IF EXISTS forecast_scores;
