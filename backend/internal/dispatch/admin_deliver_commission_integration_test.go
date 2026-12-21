package dispatch

import (
	"context"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/commission"
	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

// The Owner commission rule (approve only when delivered AND settled) through the Admin delivery path, in both
// event orders: payment first then Admin delivery, and Admin delivery first then payment. No early approval,
// no duplicate rows, and replaying the approval changes nothing.
func TestAdminDeliveryCommissionBothEventOrders(t *testing.T) {
	database := openAdminDeliverDB(t)
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()

	const agentID, subUserID, adminID = int64(774311), int64(774312), int64(774313)
	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM commissions WHERE order_id IN (SELECT id FROM orders WHERE agent_id=?)`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM activity_logs WHERE causer_id IN (?,?)`, adminID, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM stock_movements WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM sub_stock_reservations WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `UPDATE order_items SET shipment_id=NULL WHERE order_id IN (SELECT id FROM orders WHERE agent_id=?)`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM shipments WHERE order_id IN (SELECT id FROM orders WHERE agent_id=?)`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE agent_id=?)`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_stocks WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_sub_locations WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM users WHERE id IN (?,?,?)`, agentID, subUserID, adminID)
	}
	cleanup()
	t.Cleanup(cleanup)
	mustExec := func(q string, args ...any) int64 {
		t.Helper()
		r, err := database.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		id, _ := r.LastInsertId()
		return id
	}
	mustExec(`INSERT INTO users (id, role_id, name, status, password, created_at, updated_at)
		SELECT ?, r.id, 'Comm Agent', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='agen'`, agentID)
	mustExec(`INSERT INTO users (id, role_id, agent_id, name, status, password, created_at, updated_at)
		SELECT ?, r.id, ?, 'Comm KKS', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='korsal-kurir-sub'`, subUserID, agentID)
	mustExec(`INSERT INTO users (id, role_id, agent_id, name, status, password, created_at, updated_at)
		SELECT ?, r.id, ?, 'Comm Admin', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='admin'`, adminID, agentID)
	mustExec(`INSERT INTO warehouse_sub_locations (id, agent_id, owner_user_id, code, name, address, is_active, created_by, created_at, updated_at)
		VALUES (?, ?, ?, 'SUB-COMM', 'Comm Sub', 'Jl', 1, ?, NOW(), NOW())`, agentID, agentID, subUserID, agentID)
	mustExec(`INSERT INTO warehouse_stocks (agent_id, product_id, stock_type, sub_location_id, quantity, created_at, updated_at)
		VALUES (?, 1, 'sub', ?, 20, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, agentID, agentID)

	created := time.Now().UTC().AddDate(0, 0, -5).Format("2006-01-02 15:04:05")
	type fx struct{ order, item int64 }
	mk := func(no, payStatus string) fx {
		oid := mustExec(`INSERT INTO orders (order_no, agent_id, status, payment_status, subtotal_amount, total_amount,
			recipient_name_snapshot, recipient_phone_snapshot, address_snapshot, created_at, updated_at)
			VALUES (?, ?, 'diproses', ?, 400, 400, 'R', '0800', 'Jl', ?, ?)`, no, agentID, payStatus, created, created)
		sid := mustExec(`INSERT INTO shipments (order_id, shipping_provider_code, status, delivery_mode, self_delivered_by_user_id, provider_meta, created_at, updated_at)
			VALUES (?, 'pickup', 'pending', 'self_sub', ?, '{}', NOW(), NOW())`, oid, subUserID)
		iid := mustExec(`INSERT INTO order_items (order_id, shipment_id, product_id, product_name_snapshot, unit_price_snapshot,
			subtotal_snapshot, original_quantity, fulfilled_quantity, status, stock_source, sub_location_id, created_at, updated_at)
			VALUES (?, ?, 1, 'P', 100, 400, 4, 4, 'diproses', 'sub', ?, NOW(), NOW())`, oid, sid, agentID)
		mustExec(`INSERT INTO commissions (order_id, order_item_id, beneficiary_user_id, beneficiary_role, amount, status, earned_at, created_at, updated_at)
			VALUES (?, ?, ?, 'sales', 10, 'pending', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`, oid, iid, agentID)
		tx, _ := database.BeginTx(ctx, nil)
		pid := int64(1)
		if err := inventory.ReserveSubStock(ctx, tx, inventory.SubReservationInput{AgentID: agentID, SubLocationID: agentID,
			OrderItemID: iid, ProductID: &pid, Quantity: 4, ItemName: "P"}); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return fx{oid, iid}
	}
	commStatus := func(f fx) (string, int) {
		var s string
		var n int
		_ = database.QueryRowContext(ctx, `SELECT status, COUNT(*) OVER () FROM commissions WHERE order_id=?`, f.order).Scan(&s, &n)
		return s, n
	}
	settle := func(f fx) {
		mustExec(`UPDATE orders SET payment_status='paid', paid_amount=total_amount, remaining_amount=0 WHERE id=?`, f.order)
		tx, _ := database.BeginTx(ctx, nil)
		if err := commission.ApproveIfSettled(ctx, tx, f.order); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	svc := New(database)
	admin := Actor{ID: adminID, Role: "admin", AgentID: agentID, Status: "active"}
	day := time.Now().In(jakarta).AddDate(0, 0, -1).Format("2006-01-02")
	deliver := func(f fx) {
		if _, err := svc.AdminMarkOrderDelivered(ctx, admin, AdminDeliverInput{OrderID: f.order, DeliveredOn: day}); err != nil {
			t.Fatalf("admin deliver: %v", err)
		}
	}

	// Order 1: payment FIRST, then Admin delivery -> approved only after delivery.
	a := mk("COMM-PAYFIRST", "unpaid")
	settle(a)
	if s, _ := commStatus(a); s != "pending" {
		t.Fatalf("paid but not delivered: commission %q, want pending", s)
	}
	deliver(a)
	if s, n := commStatus(a); s != "approved" || n != 1 {
		t.Fatalf("pay-first then deliver: commission %q rows %d, want approved/1", s, n)
	}

	// Order 2: Admin delivery FIRST on an unpaid order -> still pending; payment later approves.
	b := mk("COMM-DELIVERFIRST", "unpaid")
	deliver(b)
	if s, _ := commStatus(b); s != "pending" {
		t.Fatalf("delivered but unpaid: commission %q, want pending", s)
	}
	settle(b)
	if s, n := commStatus(b); s != "approved" || n != 1 {
		t.Fatalf("deliver-first then pay: commission %q rows %d, want approved/1", s, n)
	}
	// Replay is a no-op.
	settle(b)
	if s, n := commStatus(b); s != "approved" || n != 1 {
		t.Fatalf("replay changed commission to %q rows %d", s, n)
	}
	var amount float64
	_ = database.QueryRowContext(ctx, `SELECT amount FROM commissions WHERE order_id=?`, b.order).Scan(&amount)
	if amount != 10 {
		t.Fatalf("commission amount changed to %v", amount)
	}
}
