-- The local copy of the catalogue items offer-availability announced (ADR 0029),
-- seeded from the two other copies of its facts so that items already known
-- here stay known after the upgrade.
CREATE TABLE catalog_item_view (
    catalog_item_id TEXT PRIMARY KEY
);

INSERT INTO catalog_item_view (catalog_item_id)
SELECT catalog_item_id FROM catalog_pack_levels
UNION
SELECT catalog_item_id FROM listing_availability;
