-- ADR 0024: the node-topology subtype of a node, kept as the producer sent it.
-- '' = none declared (every row before this migration). Only RESERVE is acted on.
ALTER TABLE node_inbound_views
    ADD COLUMN subtype TEXT NOT NULL DEFAULT '';
