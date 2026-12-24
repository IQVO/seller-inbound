-- Placement availability is per owner (ADR 0022). listing_availability was
-- keyed by (item, node), so two owners of one (item, node) overwrote each
-- other and the advisory read only the last writer's number. Existing rows are
-- the rows of the last writer and stay as the operator's ('' owner).
ALTER TABLE listing_availability
    ADD COLUMN owner_ref TEXT NOT NULL DEFAULT '';

ALTER TABLE listing_availability DROP CONSTRAINT listing_availability_pkey;
ALTER TABLE listing_availability ADD PRIMARY KEY (catalog_item_id, node_id, owner_ref);
