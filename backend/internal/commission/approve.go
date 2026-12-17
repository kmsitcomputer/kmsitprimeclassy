// Package commission centralises the Owner rule for when an earned commission becomes payable.
//
// Rule (Owner, 2026-12-18): a commission is approved only when the order is BOTH delivered
// (orders.status = 'terkirim') AND fully paid (orders.payment_status = 'paid'). Before this rule the
// delivery transition approved every pending commission of the order without looking at payment, so
// undelivered-vs-unpaid states could not be told apart in the commission ledger.
//
// Every code path that can satisfy one half of the condition (a status write or a settlement write) calls
// ApproveIfSettled inside its own transaction; the statement is self-guarding, so calling it when the
// condition does not hold is a no-op.
package commission

import (
	"context"
	"database/sql"
)

// ApproveIfSettled flips the order's pending commissions to approved, but only while the persisted order row
// reads terkirim AND paid. Reading orders inside the same transaction is deliberate: callers update that row
// immediately before calling, so the just-written status is what gets evaluated.
func ApproveIfSettled(ctx context.Context, tx *sql.Tx, orderID int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE commissions
		SET status='approved', updated_at=UTC_TIMESTAMP(6)
		WHERE status='pending' AND order_item_id IN (SELECT id FROM order_items WHERE order_id = ?)
		  AND EXISTS (SELECT 1 FROM orders o WHERE o.id = ? AND o.status='terkirim' AND o.payment_status='paid')`,
		orderID, orderID)
	return err
}
