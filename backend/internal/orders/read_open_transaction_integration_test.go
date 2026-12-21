package orders

import (
	"context"
	"testing"
)

// The detail page must expose the OPEN payment transaction even when a confirmed installment is newer by id,
// identically for an order that was created by the new flow and one that was imported historically.
func TestOrderDetailExposesTheOpenPaymentTransaction(t *testing.T) {
	database := openDisposableOrdersDB(t)
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()

	var agentID int64
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='agen' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&agentID); err != nil {
		t.Skipf("no synthetic Agent fixture: %v", err)
	}
	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM payment_transactions WHERE order_id IN (SELECT id FROM orders WHERE order_no LIKE 'OPEN-PT-%')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE order_no LIKE 'OPEN-PT-%'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	mk := func(no string, statuses ...string) int64 {
		res, err := database.ExecContext(ctx, `INSERT INTO orders (order_no, agent_id, status, payment_status, subtotal_amount, total_amount,
			recipient_name_snapshot, recipient_phone_snapshot, address_snapshot, created_at, updated_at)
			VALUES (?, ?, 'diproses', 'partially_paid', 300, 300, 'R', '0800', 'Jl', NOW(), NOW())`, no, agentID)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		for _, st := range statuses {
			if _, err := database.ExecContext(ctx, `INSERT INTO payment_transactions (order_id, payment_method_id, type, amount, status, created_at, updated_at)
				VALUES (?, 2, 'payment', 100, ?, NOW(), NOW())`, id, st); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	svc := &Service{Database: database, Messages: func(key string, _ ...string) string { return key }}
	statusOf := func(orderID int64) string {
		o, err := svc.LoadOrderForRead(ctx, orderID, true)
		if err != nil || o.Payment == nil {
			t.Fatalf("load: %v payment=%v", err, o != nil && o.Payment != nil)
		}
		return o.Payment.Status
	}
	// older pending, newer paid -> the pending one is shown
	if got := statusOf(mk("OPEN-PT-1", "pending", "paid")); got != "pending" {
		t.Fatalf("open transaction not preferred: %s", got)
	}
	// nothing open -> newest row, as before
	if got := statusOf(mk("OPEN-PT-2", "failed", "paid")); got != "paid" {
		t.Fatalf("fallback to newest broken: %s", got)
	}
	// single transaction unchanged
	if got := statusOf(mk("OPEN-PT-3", "paid")); got != "paid" {
		t.Fatalf("single transaction changed: %s", got)
	}
}
