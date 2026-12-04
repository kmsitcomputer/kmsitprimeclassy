-- PRIMECLASSY-HISTORICAL-ORDER-LIFECYCLE-REMED-001
-- Controlled normalization of the verified Agen 11 ODL-36 cohort.
-- Does not change stock, stock-request receipt quantities, shipment, payment, or commission rows.
-- Run only after backup and dry-run preflight; any failed precondition rolls back.

-- This package-owned transient routine may remain after a precondition failure; remove only this exact name on retry.
DROP PROCEDURE IF EXISTS pc_hist_order_lifecycle_remed001_normalize;
DELIMITER //
CREATE PROCEDURE pc_hist_order_lifecycle_remed001_normalize()
BEGIN
  DECLARE v_orders INT DEFAULT 0;
  DECLARE v_items INT DEFAULT 0;
  DECLARE v_quantity INT DEFAULT 0;
  DECLARE v_invalid INT DEFAULT 0;
  DECLARE v_candidates INT DEFAULT 0;
  DECLARE v_updated INT DEFAULT 0;
  DECLARE EXIT HANDLER FOR SQLEXCEPTION
  BEGIN
    ROLLBACK;
    RESIGNAL;
  END;

  START TRANSACTION;

  SELECT COUNT(DISTINCT o.id), COUNT(DISTINCT i.id), COALESCE(SUM(i.original_quantity),0)
    INTO v_orders, v_items, v_quantity
  FROM orders o
  JOIN order_items i ON i.order_id = o.id
  WHERE o.agent_id = 11
    AND EXISTS (
      SELECT 1 FROM stock_movements d
      WHERE d.reference_type = 'pc_odl36_historical_deduction'
        AND d.reference_id = i.id AND d.agent_id = o.agent_id
        AND d.type = 'adjustment'
        AND ((i.product_variation_id IS NOT NULL AND d.product_id IS NULL
              AND d.product_variation_id = i.product_variation_id)
          OR (i.product_variation_id IS NULL AND d.product_id = i.product_id
              AND d.product_variation_id IS NULL))
    );

  IF v_orders <> 580 OR v_items <> 1018 OR v_quantity <> 1309 THEN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Historical cohort controls changed; no normalization applied';
  END IF;

  IF (SELECT COUNT(*) FROM orders o JOIN order_items i ON i.order_id = o.id
      WHERE o.agent_id = 11 AND EXISTS (
        SELECT 1 FROM order_items mi JOIN stock_movements d ON d.reference_id = mi.id
        WHERE mi.order_id = o.id AND d.agent_id = o.agent_id
          AND d.reference_type = 'pc_odl36_historical_deduction' AND d.type = 'adjustment'
      )) <> v_items THEN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Unmarked line found inside the historical order cohort';
  END IF;

  SELECT COUNT(*) INTO v_invalid
  FROM orders o
  JOIN order_items i ON i.order_id = o.id
  WHERE o.agent_id = 11
    AND EXISTS (
      SELECT 1 FROM stock_movements d
      WHERE d.reference_type = 'pc_odl36_historical_deduction'
        AND d.reference_id = i.id AND d.agent_id = o.agent_id
          AND d.type = 'adjustment'
          AND ((i.product_variation_id IS NOT NULL AND d.product_id IS NULL
                AND d.product_variation_id = i.product_variation_id)
            OR (i.product_variation_id IS NULL AND d.product_id = i.product_id
                AND d.product_variation_id IS NULL))
    )
    AND (
      o.status <> 'diproses'
      OR i.status <> 'diproses'
      OR i.original_quantity < 1
      OR (i.fulfilled_quantity <> 0 AND i.fulfilled_quantity <> i.original_quantity)
      OR i.cancelled_quantity <> 0 OR i.returned_quantity <> 0
      OR i.refund_quantity <> 0 OR i.additional_quantity <> 0
      OR i.handed_over_at IS NOT NULL
      OR i.subtotal_snapshot <> ROUND(i.unit_price_snapshot * i.original_quantity, 2)
      OR COALESCE((
        SELECT -SUM(d.quantity) FROM stock_movements d
        WHERE d.reference_id = i.id AND d.agent_id = o.agent_id
          AND d.type = 'adjustment' AND d.reference_type = 'pc_odl36_historical_deduction'
          AND ((i.product_variation_id IS NOT NULL AND d.product_id IS NULL
                AND d.product_variation_id = i.product_variation_id)
            OR (i.product_variation_id IS NULL AND d.product_id = i.product_id
                AND d.product_variation_id IS NULL))
      ),0) <> i.original_quantity
      OR EXISTS (
        SELECT 1 FROM stock_movements m
        WHERE m.reference_id = i.id AND m.agent_id = o.agent_id
          AND m.type = 'adjustment'
          AND m.reference_type IN ('pc_odl36_historical_consumed','pc_odl36_historical_restored')
          AND ((i.product_variation_id IS NOT NULL AND m.product_id IS NULL
                AND m.product_variation_id = i.product_variation_id)
            OR (i.product_variation_id IS NULL AND m.product_id = i.product_id
                AND m.product_variation_id IS NULL))
      )
      OR (SELECT COUNT(*) FROM stock_request_items sri
          JOIN stock_requests sr ON sr.id = sri.stock_request_id
          WHERE sr.order_id = o.id AND sri.order_item_id = i.id
            AND sr.status = 'pending' AND sri.requested_qty = i.original_quantity
            AND sri.remaining_qty = i.original_quantity AND sri.fulfilled_qty = 0
            AND sri.damaged_hold_qty = 0) <> 1
      OR (SELECT COUNT(*) FROM shipments sh
          WHERE sh.id = i.shipment_id AND sh.order_id = o.id AND sh.status = 'pending'
            AND sh.shipped_at IS NULL AND sh.delivered_at IS NULL AND sh.proof_media_id IS NULL) <> 1
    );

  IF v_invalid <> 0 THEN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Historical lifecycle preconditions changed; no normalization applied';
  END IF;

  IF (SELECT COUNT(*) FROM orders o WHERE o.agent_id = 11 AND EXISTS (
        SELECT 1 FROM order_items i JOIN stock_movements d ON d.reference_id = i.id
        WHERE i.order_id = o.id AND d.agent_id = o.agent_id
          AND d.reference_type = 'pc_odl36_historical_deduction' AND d.type = 'adjustment'
      ) AND (SELECT COUNT(*) FROM shipments sh WHERE sh.order_id = o.id) <> 1) <> 0 THEN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Shipment cardinality changed; no normalization applied';
  END IF;

  CREATE TEMPORARY TABLE IF NOT EXISTS pc_hist_order_lifecycle_remed001_items (
    order_item_id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
    old_quantity INT NOT NULL,
    new_quantity INT NOT NULL
  ) ENGINE=MEMORY;
  DELETE FROM pc_hist_order_lifecycle_remed001_items;

  INSERT INTO pc_hist_order_lifecycle_remed001_items (order_item_id, old_quantity, new_quantity)
  SELECT i.id, i.fulfilled_quantity, i.original_quantity
  FROM orders o JOIN order_items i ON i.order_id = o.id
  WHERE o.agent_id = 11 AND i.fulfilled_quantity = 0
    AND EXISTS (
      SELECT 1 FROM stock_movements d
      WHERE d.reference_type = 'pc_odl36_historical_deduction'
        AND d.reference_id = i.id AND d.agent_id = o.agent_id
        AND d.type = 'adjustment'
        AND ((i.product_variation_id IS NOT NULL AND d.product_id IS NULL
              AND d.product_variation_id = i.product_variation_id)
          OR (i.product_variation_id IS NULL AND d.product_id = i.product_id
              AND d.product_variation_id IS NULL))
    );
  SELECT COUNT(*) INTO v_candidates FROM pc_hist_order_lifecycle_remed001_items;

  INSERT INTO activity_logs
    (causer_id, subject_type, subject_id, event, description, properties, created_at)
  SELECT NULL, 'App\\Models\\OrderItem', n.order_item_id,
    'order_item.historical_processing_normalized',
    'Owner-authorized historical processing quantity normalization',
    JSON_OBJECT('remediation', 'PRIMECLASSY-HISTORICAL-ORDER-LIFECYCLE-REMED-001',
      'from_fulfilled_quantity', n.old_quantity, 'to_active_quantity', n.new_quantity,
      'inventory_marker', 'pc_odl36_historical_deduction',
      'physical_receipt_recorded', false, 'shipment_transition_recorded', false),
    UTC_TIMESTAMP()
  FROM pc_hist_order_lifecycle_remed001_items n;

  UPDATE order_items i
  JOIN pc_hist_order_lifecycle_remed001_items n ON n.order_item_id = i.id
  SET i.fulfilled_quantity = n.new_quantity, i.updated_at = UTC_TIMESTAMP();
  SET v_updated = ROW_COUNT();

  IF v_updated <> v_candidates THEN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Updated item count differs from normalization manifest';
  END IF;

  IF EXISTS (
    SELECT 1 FROM orders o JOIN order_items i ON i.order_id = o.id
    WHERE o.agent_id = 11 AND EXISTS (
      SELECT 1 FROM stock_movements d
      WHERE d.reference_type = 'pc_odl36_historical_deduction'
        AND d.reference_id = i.id AND d.agent_id = o.agent_id AND d.type = 'adjustment'
        AND ((i.product_variation_id IS NOT NULL AND d.product_id IS NULL
              AND d.product_variation_id = i.product_variation_id)
          OR (i.product_variation_id IS NULL AND d.product_id = i.product_id
              AND d.product_variation_id IS NULL))
    ) AND i.fulfilled_quantity <> i.original_quantity
  ) THEN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Post-normalization quantity reconciliation failed';
  END IF;

  COMMIT;
  DROP TEMPORARY TABLE pc_hist_order_lifecycle_remed001_items;
END//
DELIMITER ;

CALL pc_hist_order_lifecycle_remed001_normalize();
DROP PROCEDURE pc_hist_order_lifecycle_remed001_normalize;
