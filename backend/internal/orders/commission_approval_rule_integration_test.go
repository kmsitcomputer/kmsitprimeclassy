package orders

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/commission"
)

// TestCommissionApprovedOnlyWhenDeliveredAndSettled pins the Owner rule of 2026-12-18: a pending commission
// turns approved only while the order is BOTH terkirim and paid. Every other combination must leave the row
// pending, and an already approved row must never be reverted by a later no-op call.
//
// Real database, synthetic fixture, single transaction rolled back at the end (docs/14 lock policy).
func TestCommissionApprovedOnlyWhenDeliveredAndSettled(t *testing.T) {
	database := openDisposableOrdersDB(t)
	defer database.Close()
	ctx := context.Background()

	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	var agentID int64
	if err := tx.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='agen' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&agentID); err != nil {
		t.Skipf("no active synthetic Agent fixture: %v", err)
	}
	var productID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM products ORDER BY id LIMIT 1`).Scan(&productID); err != nil {
		t.Skipf("no product fixture: %v", err)
	}

	tag := fmt.Sprintf("CAR-%x", time.Now().UTC().UnixNano())
	res, err := tx.ExecContext(ctx, `INSERT INTO orders
		(order_no,agent_id,status,payment_status,subtotal_amount,total_amount,
		recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,created_at,updated_at)
		VALUES (?,?,'diproses','unpaid',100,100,'Synthetic Approval Rule','08000000000','Fixture',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		tag, agentID)
	if err != nil {
		t.Fatal(err)
	}
	orderID, _ := res.LastInsertId()

	res, err = tx.ExecContext(ctx, `INSERT INTO order_items
		(order_id,product_id,product_name_snapshot,unit_price_snapshot,subtotal_snapshot,
		original_quantity,fulfilled_quantity,status,created_at,updated_at)
		VALUES (?,?,'Synthetic Approval Product',100,100,1,0,'diproses',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		orderID, productID)
	if err != nil {
		t.Fatal(err)
	}
	itemID, _ := res.LastInsertId()

	if _, err := tx.ExecContext(ctx, `INSERT INTO commissions
		(order_id,order_item_id,beneficiary_user_id,beneficiary_role,amount,status,earned_at,created_at,updated_at)
		VALUES (?, ?, ?, 'sales', 10, 'pending', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`,
		orderID, itemID, agentID); err != nil {
		t.Fatal(err)
	}

	status := func() string {
		var s string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM commissions WHERE order_item_id = ? AND beneficiary_role='sales'`, itemID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	setOrder := func(orderStatus, paymentStatus string) {
		if _, err := tx.ExecContext(ctx, `UPDATE orders SET status=?, payment_status=? WHERE id=?`,
			orderStatus, paymentStatus, orderID); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name, orderStatus, paymentStatus, want string
	}{
		{"in-progress and unpaid", "diproses", "unpaid", "pending"},
		{"delivered but unpaid", "terkirim", "unpaid", "pending"},
		{"settled but not delivered", "diproses", "paid", "pending"},
		{"partially paid delivered", "terkirim", "partially_paid", "pending"},
		{"delivered and settled", "terkirim", "paid", "approved"},
	} {
		setOrder(tc.orderStatus, tc.paymentStatus)
		if err := commission.ApproveIfSettled(ctx, tx, orderID); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := status(); got != tc.want {
			t.Errorf("%s: commission status = %q, want %q", tc.name, got, tc.want)
		}
	}

	// Idempotency and no-reversal: a settled, delivered order called again must not change or revert anything.
	setOrder("terkirim", "paid")
	for i := 0; i < 2; i++ {
		if err := commission.ApproveIfSettled(ctx, tx, orderID); err != nil {
			t.Fatalf("repeat %d: %v", i, err)
		}
	}
	if got := status(); got != "approved" {
		t.Errorf("repeat calls changed status to %q, want approved", got)
	}
	var rows int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM commissions WHERE order_id = ?`, orderID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Errorf("helper created extra commission rows: %d", rows)
	}
}

// TestCommissionApproveIfSettledIgnoresForeignOrders guards against the helper widening its scope beyond the
// given order, which would approve unrelated commissions on shared item ids.
func TestCommissionApproveIfSettledIgnoresForeignOrders(t *testing.T) {
	database := openDisposableOrdersDB(t)
	defer database.Close()
	ctx := context.Background()

	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	var agentID int64
	if err := tx.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='agen' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&agentID); err != nil {
		t.Skipf("no active synthetic Agent fixture: %v", err)
	}
	var productID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM products ORDER BY id LIMIT 1`).Scan(&productID); err != nil {
		t.Skipf("no product fixture: %v", err)
	}

	tag := fmt.Sprintf("CAR2-%x", time.Now().UTC().UnixNano())
	own, err := tx.ExecContext(ctx, `INSERT INTO orders
		(order_no,agent_id,status,payment_status,subtotal_amount,total_amount,
		recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,created_at,updated_at)
		VALUES (?,?,'diproses','unpaid',100,100,'A','08000000000','F',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, tag, agentID)
	if err != nil {
		t.Fatal(err)
	}
	ownID, _ := own.LastInsertId()
	other, err := tx.ExecContext(ctx, `INSERT INTO orders
		(order_no,agent_id,status,payment_status,subtotal_amount,total_amount,
		recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,created_at,updated_at)
		VALUES (?,?,'terkirim','paid',100,100,'B','08000000001','F',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, tag+"-B", agentID)
	if err != nil {
		t.Fatal(err)
	}
	otherID, _ := other.LastInsertId()

	for _, id := range []int64{ownID, otherID} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO order_items
			(order_id,product_id,product_name_snapshot,unit_price_snapshot,subtotal_snapshot,
			original_quantity,fulfilled_quantity,status,created_at,updated_at)
			VALUES (?,?,'P',100,100,1,1,'terkirim',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, id, productID); err != nil {
			t.Fatal(err)
		}
	}
	var ownItem, otherItem int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM order_items WHERE order_id=?`, ownID).Scan(&ownItem); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT id FROM order_items WHERE order_id=?`, otherID).Scan(&otherItem); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]int64{{ownID, ownItem}, {otherID, otherItem}} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO commissions
			(order_id,order_item_id,beneficiary_user_id,beneficiary_role,amount,status,earned_at,created_at,updated_at)
			VALUES (?, ?, ?, 'sales', 10, 'pending', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`,
			pair[0], pair[1], agentID); err != nil {
			t.Fatal(err)
		}
	}

	// Approving the unpaid order must leave the unrelated settled order's commission untouched.
	if err := commission.ApproveIfSettled(ctx, tx, ownID); err != nil {
		t.Fatal(err)
	}
	var ownStatus, otherStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM commissions WHERE order_item_id=?`, ownItem).Scan(&ownStatus); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT status FROM commissions WHERE order_item_id=?`, otherItem).Scan(&otherStatus); err != nil {
		t.Fatal(err)
	}
	if ownStatus != "pending" {
		t.Errorf("unpaid order commission became %q", ownStatus)
	}
	if otherStatus != "pending" {
		t.Errorf("helper touched a foreign order's commission (%q)", otherStatus)
	}
}
