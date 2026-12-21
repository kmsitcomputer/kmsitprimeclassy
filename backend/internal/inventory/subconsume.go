package inventory

// Sub stock consumption — SubStockService::consume.
//
// Consumption is the physical handover of Sub-sourced goods. It is driven ONLY by the order item's active Sub
// reservation: the reservation quantity already tracks every later quantity change (ReduceSubReservation /
// IncreaseSubReservation), so it — not order_items.original_quantity — is the authoritative amount to debit.
//
// LOCK ORDER (AGENTS.md §11): WarehouseSubLocation parent → Sub WarehouseStock target → Sub reservation rows.
// Reservation consumption, the physical debit and the stock_movements ledger row are written by the caller's
// transaction, so a failure anywhere rolls back all three.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// SubStockError is a business-rule refusal while consuming Sub stock (maps to HTTP 422 in the API layer).
type SubStockError struct{ Message string }

func (e *SubStockError) Error() string { return e.Message }

// ConsumeSubReservation consumes the order item's ACTIVE Sub reservation and debits the same quantity from the
// Sub Location's physical stock, recording one stock_movements row. It returns the quantity debited.
//
// It is idempotent: an already-consumed reservation returns (0, nil) without touching stock, so a retry or a
// second handover pass can never debit twice. A missing or released reservation is refused rather than guessed.
func ConsumeSubReservation(ctx context.Context, tx *sql.Tx, orderItemID, actorID int64) (int, error) {
	var (
		reservationID, agentID, subLocationID int64
		productID, variationID                sql.NullInt64
	)
	err := tx.QueryRowContext(ctx, `SELECT id, agent_id, sub_location_id, product_id, product_variation_id
		FROM sub_stock_reservations WHERE order_item_id = ?`, orderItemID).
		Scan(&reservationID, &agentID, &subLocationID, &productID, &variationID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, &SubStockError{Message: "Reservasi stok Sub tidak ditemukan; stok tidak dapat dikonsumsi."}
	}
	if err != nil {
		return 0, err
	}

	// 1) parent location (exclusive), 2) stock row, 3) reservation rows.
	var locID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM warehouse_sub_locations WHERE id = ? FOR UPDATE`, subLocationID).
		Scan(&locID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, &SubStockError{Message: "Lokasi Sub tidak ditemukan."}
		}
		return 0, err
	}
	target := Target{ProductID: nullPtr(productID), VariationID: nullPtr(variationID)}
	clause, args := subStockClause(target.ProductID, target.VariationID)
	var stockID, physical int64
	err = tx.QueryRowContext(ctx, `SELECT id, quantity FROM warehouse_stocks
		WHERE sub_location_id = ? AND stock_type = 'sub' AND `+clause+` FOR UPDATE`,
		append([]any{subLocationID}, args...)...).Scan(&stockID, &physical)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, &SubStockError{Message: "Stok Sub tidak tersedia."}
	}
	if err != nil {
		return 0, err
	}

	// Re-read the reservation under lock: a concurrent consumer/canceller may have moved it since the probe.
	var qty int64
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT quantity, status FROM sub_stock_reservations WHERE id = ? FOR UPDATE`,
		reservationID).Scan(&qty, &status); err != nil {
		return 0, err
	}
	switch status {
	case "consumed":
		return 0, nil
	case "active":
	default:
		return 0, &SubStockError{Message: "Reservasi stok Sub sudah dilepas; stok tidak dapat dikonsumsi."}
	}
	if qty < 1 {
		return 0, nil
	}

	var otherReserved int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(quantity),0) FROM sub_stock_reservations
		WHERE sub_location_id = ? AND status = 'active' AND id <> ? AND `+clause+` FOR UPDATE`,
		append([]any{subLocationID, reservationID}, args...)...).Scan(&otherReserved); err != nil {
		return 0, err
	}
	if physical-qty < otherReserved {
		return 0, &SubStockError{Message: "Stok Sub tidak mencukupi; reservasi aktif menghalangi pengiriman."}
	}

	res, err := tx.ExecContext(ctx, `UPDATE sub_stock_reservations SET status = 'consumed',
		consumed_at = UTC_TIMESTAMP(6), updated_at = UTC_TIMESTAMP(6) WHERE id = ? AND status = 'active'`, reservationID)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return 0, &SubStockError{Message: "Reservasi stok Sub tidak lagi aktif."}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE warehouse_stocks SET quantity = quantity - ?, updated_at = UTC_TIMESTAMP()
		WHERE id = ?`, qty, stockID); err != nil {
		return 0, err
	}

	var orderID int64
	if err := tx.QueryRowContext(ctx, `SELECT order_id FROM order_items WHERE id = ?`, orderItemID).Scan(&orderID); err != nil {
		return 0, err
	}
	if err := writeMovement(ctx, tx, movement{
		AgentID: agentID, ProductID: target.ProductID, VariationID: target.VariationID,
		Type: "fulfillment", Quantity: -qty, StockType: "sub", SubLocationID: &subLocationID,
		ReferenceType: `App\Models\Order`, ReferenceID: &orderID, CreatedBy: actorID,
		Note: fmt.Sprintf("sub_consume;order_item=%d", orderItemID),
	}); err != nil {
		return 0, err
	}
	return int(qty), nil
}
