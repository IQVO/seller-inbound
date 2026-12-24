DROP TABLE IF EXISTS seller_item_cover;
DROP TABLE IF EXISTS seller_stock_view;
DROP INDEX IF EXISTS idx_demand_heat_owner;
ALTER TABLE demand_heat_lines DROP COLUMN IF EXISTS owner_ref;
