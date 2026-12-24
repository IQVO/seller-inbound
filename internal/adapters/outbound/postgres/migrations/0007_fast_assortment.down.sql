-- Fast-node assortment advisory (ADR 0020), reversed.
DROP TABLE fast_assortment_plans;
ALTER TABLE node_inbound_views DROP COLUMN fast_assortment_volume_dm3;
DROP TABLE item_volume_view;
DROP INDEX idx_demand_heat_order;
ALTER TABLE demand_heat_lines DROP COLUMN order_id;
