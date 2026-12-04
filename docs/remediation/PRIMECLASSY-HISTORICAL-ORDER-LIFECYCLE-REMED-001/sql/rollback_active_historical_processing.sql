-- Conditional rollback for the normalization SQL in this package.
-- Reverts only rows with this remediation's audit record that are still operationally untouched.
-- Review the candidate count before COMMIT. Never restore a whole production database for this change.

START TRANSACTION;

CREATE TEMPORARY TABLE pc_hist_order_lifecycle_remed001_rollback (
  order_item_id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
  old_quantity INT NOT NULL,
  new_quantity INT NOT NULL
) ENGINE=MEMORY;

INSERT INTO pc_hist_order_lifecycle_remed001_rollback (order_item_id, old_quantity, new_quantity)
SELECT i.id,
  CAST(JSON_UNQUOTE(JSON_EXTRACT(a.properties, '$.from_fulfilled_quantity')) AS UNSIGNED),
  CAST(JSON_UNQUOTE(JSON_EXTRACT(a.properties, '$.to_active_quantity')) AS UNSIGNED)
FROM order_items i
JOIN activity_logs a ON a.subject_type = 'App\\Models\\OrderItem' AND a.subject_id = i.id
  AND a.event = 'order_item.historical_processing_normalized'
  AND JSON_UNQUOTE(JSON_EXTRACT(a.properties, '$.remediation')) = 'PRIMECLASSY-HISTORICAL-ORDER-LIFECYCLE-REMED-001'
JOIN orders o ON o.id = i.order_id
JOIN stock_request_items sri ON sri.order_item_id = i.id
JOIN stock_requests sr ON sr.id = sri.stock_request_id
JOIN shipments sh ON sh.id = i.shipment_id AND sh.order_id = o.id
WHERE o.agent_id = 11 AND o.status = 'diproses' AND i.status = 'diproses'
  AND i.fulfilled_quantity = i.original_quantity
  AND i.fulfilled_quantity = CAST(JSON_UNQUOTE(JSON_EXTRACT(a.properties, '$.to_active_quantity')) AS UNSIGNED)
  AND sri.fulfilled_qty = 0 AND sri.remaining_qty = sri.requested_qty
  AND sr.status = 'pending' AND sh.status = 'pending'
  AND i.handed_over_at IS NULL AND sh.shipped_at IS NULL AND sh.delivered_at IS NULL
  AND sh.proof_media_id IS NULL;

-- Review SELECT COUNT(*) FROM pc_hist_order_lifecycle_remed001_rollback before executing the UPDATE below.
UPDATE order_items i
JOIN pc_hist_order_lifecycle_remed001_rollback r ON r.order_item_id = i.id
SET i.fulfilled_quantity = r.old_quantity, i.updated_at = UTC_TIMESTAMP();

INSERT INTO activity_logs
  (causer_id, subject_type, subject_id, event, description, properties, created_at)
SELECT NULL, 'App\\Models\\OrderItem', r.order_item_id,
  'order_item.historical_processing_rollback',
  'Conditional rollback of historical processing quantity normalization',
  JSON_OBJECT('remediation', 'PRIMECLASSY-HISTORICAL-ORDER-LIFECYCLE-REMED-001',
    'from_active_quantity', r.new_quantity, 'to_fulfilled_quantity', r.old_quantity),
  UTC_TIMESTAMP()
FROM pc_hist_order_lifecycle_remed001_rollback r;

SELECT COUNT(*) AS rolled_back_items FROM pc_hist_order_lifecycle_remed001_rollback;
DROP TEMPORARY TABLE pc_hist_order_lifecycle_remed001_rollback;
COMMIT;
