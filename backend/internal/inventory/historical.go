package inventory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Historical deduction references are written only by the PRIMECLASSY ODL-36 admission SQL.
// They live in the existing stock_movements ledger so compatibility survives process restarts.
const (
	HistoricalDeductionRef = "pc_odl36_historical_deduction"
	HistoricalConsumedRef  = "pc_odl36_historical_consumed"
	HistoricalRestoredRef  = "pc_odl36_historical_restored"
)

// HistoricalDeductionRemaining returns the amount already removed administratively but not yet
// represented by a real coordinator receipt, reversal, or restoration. The order/request locks held
// by callers serialize this item-level ledger with settlement and cancellation.
func HistoricalDeductionRemaining(ctx context.Context, tx *sql.Tx, agentID, orderItemID int64, target Target) (int, string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT reference_type, stock_type, quantity, COALESCE(note,'') FROM stock_movements
		WHERE reference_id = ? AND agent_id = ? AND type = 'adjustment'
		AND product_id <=> ? AND product_variation_id <=> ?
		AND reference_type IN (?, ?, ?) ORDER BY id`,
		orderItemID, agentID, nullableInt(target.ProductID), nullableInt(target.VariationID),
		HistoricalDeductionRef, HistoricalConsumedRef, HistoricalRestoredRef)
	if err != nil {
		return 0, "", err
	}
	defer rows.Close()
	var deducted, closed int
	var stockType string
	for rows.Next() {
		var referenceType, rowStockType, note string
		var quantity int
		if err := rows.Scan(&referenceType, &rowStockType, &quantity, &note); err != nil {
			return 0, "", err
		}
		switch referenceType {
		case HistoricalDeductionRef:
			if quantity >= 0 || (rowStockType != "legacy" && rowStockType != "transit") ||
				(stockType != "" && stockType != rowStockType) {
				return 0, "", fmt.Errorf("invalid ODL-36 deduction ledger for order item %d", orderItemID)
			}
			stockType = rowStockType
			deducted -= quantity
		case HistoricalConsumedRef, HistoricalRestoredRef:
			lifecycleQuantity, ok := historicalLifecycleQuantity(note)
			if quantity != 0 || !ok || (stockType != "" && stockType != rowStockType) {
				return 0, "", fmt.Errorf("invalid ODL-36 lifecycle ledger for order item %d", orderItemID)
			}
			closed += lifecycleQuantity
		}
	}
	if err := rows.Err(); err != nil {
		return 0, "", err
	}
	if deducted == 0 {
		return 0, "", nil
	}
	remaining, err := remainingHistoricalDeduction(deducted, closed)
	if err != nil {
		return 0, "", fmt.Errorf("ODL-36 lifecycle ledger for order item %d: %w", orderItemID, err)
	}
	return remaining, stockType, nil
}

func remainingHistoricalDeduction(deducted, closed int) (int, error) {
	if deducted < 0 || closed < 0 || closed > deducted {
		return 0, errors.New("lifecycle exceeds the administrative deduction")
	}
	return deducted - closed, nil
}

// settlementDebits removes only ordinary units from Transit and from the reservation ledger.
// Historical deductions release their matching reservation when the administrative deduction is
// applied; a later receipt must not release those units a second time.
func settlementDebits(accepted, historicallyDeducted int) (transitDebit, reservationDebit int) {
	if historicallyDeducted < 0 {
		historicallyDeducted = 0
	}
	if historicallyDeducted > accepted {
		historicallyDeducted = accepted
	}
	ordinary := accepted - historicallyDeducted
	return ordinary, ordinary
}

func historicalLifecycleQuantity(note string) (int, bool) {
	field := "odl36_qty="
	for _, part := range strings.Split(note, ";") {
		if strings.HasPrefix(part, field) {
			quantity, err := strconv.Atoi(strings.TrimPrefix(part, field))
			return quantity, err == nil && quantity > 0
		}
	}
	return 0, false
}

// RecordHistoricalLifecycle records zero-stock-delta evidence that an already-deducted unit was
// either admitted through a real receipt or restored before receipt. The paired physical operation
// is performed by the caller in the same SQL transaction.
func RecordHistoricalLifecycle(ctx context.Context, tx *sql.Tx, actorID, agentID, orderItemID int64,
	productID, variationID *int64, stockType, referenceType string, quantity int, note string) error {
	if quantity <= 0 || (referenceType != HistoricalConsumedRef && referenceType != HistoricalRestoredRef) {
		return errors.New("invalid ODL-36 lifecycle record")
	}
	product, variation := stockMovementTarget(Target{ProductID: productID, VariationID: variationID})
	_, err := tx.ExecContext(ctx, `INSERT INTO stock_movements
		(agent_id, product_id, product_variation_id, type, quantity, stock_type, sub_location_id,
		 reference_type, reference_id, note, created_by, created_at)
		VALUES (?, ?, ?, 'adjustment', 0, ?, NULL, ?, ?, ?, ?, UTC_TIMESTAMP())`,
		agentID, product, variation, stockType, referenceType, orderItemID,
		fmt.Sprintf("odl36_qty=%d;%s", quantity, note), actorID)
	return err
}

// RestoreHistoricalDeduction returns unadmitted units to the source bucket and closes their marker.
// The returned quantity is the physical amount restored; callers release only any ordinary reservation
// remainder because the historical deduction admission already released its reservation.
func RestoreHistoricalDeduction(ctx context.Context, tx *sql.Tx, actorID, agentID, orderItemID int64,
	productID, variationID *int64, quantity int, note string) (int, error) {
	target := Target{ProductID: productID, VariationID: variationID}
	remaining, stockType, err := HistoricalDeductionRemaining(ctx, tx, agentID, orderItemID, target)
	if err != nil || remaining == 0 || quantity <= 0 {
		return 0, err
	}
	if quantity > remaining {
		quantity = remaining
	}
	if stockType == "legacy" {
		var warehouseBacked bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM warehouse_stocks WHERE agent_id = ?
			AND sub_location_id IS NULL AND `+targetClauseRaw(target)+`)`,
			targetMutationArgs(0, agentID, target)[1:]...).Scan(&warehouseBacked); err != nil {
			return 0, err
		}
		if warehouseBacked {
			if _, err := tx.ExecContext(ctx, `INSERT INTO warehouse_stocks
				(agent_id, product_id, product_variation_id, stock_type, quantity, created_at, updated_at)
				VALUES (?, ?, ?, 'transit', 0, UTC_TIMESTAMP(), UTC_TIMESTAMP())
				ON DUPLICATE KEY UPDATE updated_at = VALUES(updated_at)`,
				agentID, nullableInt(productID), nullableInt(variationID)); err != nil {
				return 0, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE warehouse_stocks SET quantity = quantity + ?, updated_at = UTC_TIMESTAMP()
				WHERE agent_id = ? AND stock_type = 'transit' AND sub_location_id IS NULL AND `+targetClauseRaw(target),
				targetMutationArgs(quantity, agentID, target)...); err != nil {
				return 0, err
			}
			goto recordRestore
		}
		table, column, id := "product_stocks", "product_id", productID
		if variationID != nil {
			table, column, id = "product_variation_stocks", "product_variation_id", variationID
		}
		if id == nil {
			return 0, errors.New("ODL-36 legacy marker has no inventory target")
		}
		query := fmt.Sprintf("UPDATE %s SET quantity_on_hand = quantity_on_hand + ?, updated_at = UTC_TIMESTAMP() WHERE agent_id = ? AND %s = ?", table, column)
		result, execErr := tx.ExecContext(ctx, query, quantity, agentID, *id)
		if execErr != nil {
			return 0, execErr
		}
		if affected, _ := result.RowsAffected(); affected != 1 {
			return 0, fmt.Errorf("ODL-36 legacy inventory row missing for order item %d", orderItemID)
		}
	} else if stockType == "transit" {
		target := Target{ProductID: productID, VariationID: variationID}
		if _, err := tx.ExecContext(ctx, `INSERT INTO warehouse_stocks
			(agent_id, product_id, product_variation_id, stock_type, quantity, created_at, updated_at)
			VALUES (?, ?, ?, 'transit', 0, UTC_TIMESTAMP(), UTC_TIMESTAMP())
			ON DUPLICATE KEY UPDATE updated_at = VALUES(updated_at)`,
			agentID, nullableInt(productID), nullableInt(variationID)); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE warehouse_stocks SET quantity = quantity + ?, updated_at = UTC_TIMESTAMP()
			WHERE agent_id = ? AND stock_type = 'transit' AND sub_location_id IS NULL AND `+targetClauseRaw(target),
			targetMutationArgs(quantity, agentID, target)...); err != nil {
			return 0, err
		}
	} else {
		return 0, fmt.Errorf("unsupported ODL-36 stock source %q", stockType)
	}
recordRestore:
	if err := RecordHistoricalLifecycle(ctx, tx, actorID, agentID, orderItemID, productID, variationID,
		stockType, HistoricalRestoredRef, quantity, note); err != nil {
		return 0, err
	}
	return quantity, nil
}
