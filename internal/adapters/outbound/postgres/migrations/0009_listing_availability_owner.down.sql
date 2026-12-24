-- Back to one row per (item, node): keep the newest declaration.
DELETE FROM listing_availability a
USING listing_availability b
WHERE a.catalog_item_id = b.catalog_item_id AND a.node_id = b.node_id
  AND (a.as_of < b.as_of OR (a.as_of = b.as_of AND a.owner_ref < b.owner_ref));

ALTER TABLE listing_availability DROP CONSTRAINT listing_availability_pkey;
ALTER TABLE listing_availability DROP COLUMN owner_ref;
ALTER TABLE listing_availability ADD PRIMARY KEY (catalog_item_id, node_id);
