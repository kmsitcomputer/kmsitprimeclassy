package orders

import (
	"context"
	"testing"
)

// TestProofAttachesToTheOpenManualTransaction pins the upload target: when a confirmed (paid) installment is the
// NEWEST manual transaction but an earlier one is still open, the proof must attach to the open one instead of
// hitting `proof_locked`. With nothing open the newest row is returned so the existing refusal is unchanged.
func TestProofAttachesToTheOpenManualTransaction(t *testing.T) {
	database := openDisposableOrdersDB(t)
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()

	var agentID int64
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='agen' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&agentID); err != nil {
		t.Skipf("no synthetic Agent fixture: %v", err)
	}
	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM payment_transactions WHERE order_id IN (SELECT id FROM orders WHERE order_no='SUBMIT-PT-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE order_no='SUBMIT-PT-1'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	res, err := database.ExecContext(ctx, `INSERT INTO orders (order_no, agent_id, status, payment_status, subtotal_amount, total_amount,
		recipient_name_snapshot, recipient_phone_snapshot, address_snapshot, created_at, updated_at)
		VALUES ('SUBMIT-PT-1', ?, 'diproses', 'partially_paid', 300, 300, 'R', '0800', 'Jl', NOW(), NOW())`, agentID)
	if err != nil {
		t.Fatal(err)
	}
	orderID, _ := res.LastInsertId()
	insertTx := func(status string) int64 {
		r, err := database.ExecContext(ctx, `INSERT INTO payment_transactions (order_id, payment_method_id, type, amount, status, created_at, updated_at)
			VALUES (?, 1, 'payment', 100, ?, NOW(), NOW())`, orderID, status)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := r.LastInsertId()
		return id
	}
	open := insertTx("pending")
	paid := insertTx("paid") // newest, but already confirmed

	svc := &Service{Database: database, Messages: func(key string, _ ...string) string { return key }}
	got, err := svc.latestSubmittableManualTransaction(ctx, orderID)
	if err != nil || got.ID != open {
		t.Fatalf("picked %v, %v; want the open transaction %d (not the newest paid %d)", got, err, open, paid)
	}

	if _, err := database.ExecContext(ctx, `UPDATE payment_transactions SET status='paid' WHERE id=?`, open); err != nil {
		t.Fatal(err)
	}
	got, err = svc.latestSubmittableManualTransaction(ctx, orderID)
	if err != nil || got.ID != paid {
		t.Fatalf("with nothing open picked %v, %v; want the newest %d so the existing refusal applies", got, err, paid)
	}
}
