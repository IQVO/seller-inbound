-- ADR 0026: an image before migration 0012 still writes shipments during a
-- rolling update and moves some to RECEIVING without last_receipt_at. The
-- overdue sweep starts their receipt clock in bounded batches; this partial
-- index keeps that statement off a full scan (it is empty once every row is
-- timed).
CREATE INDEX inbound_shipments_untimed_receiving
    ON inbound_shipments (shipment_id)
    WHERE state = 'RECEIVING' AND last_receipt_at IS NULL;
