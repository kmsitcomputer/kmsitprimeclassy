package dispatch

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

// Two Admins pressing "Catat terkirim" on the same order at the same moment: exactly one lifecycle may run.
// Verified on database rows: one Sub debit, one movement, one audit row, order Terkirim.
func TestTwoAdminsMarkDeliveredConcurrentlyRunOnce(t *testing.T) {
	database := openAdminDeliverDB(t)
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()

	const agentID, subUserID, adminA, adminB = int64(774301), int64(774302), int64(774303), int64(774304)
	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM activity_logs WHERE causer_id IN (?,?,?)`, adminA, adminB, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM stock_movements WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM sub_stock_reservations WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `UPDATE order_items SET shipment_id=NULL WHERE order_id IN (SELECT id FROM orders WHERE order_no='ADM-RACE-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM shipments WHERE order_id IN (SELECT id FROM orders WHERE order_no='ADM-RACE-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE order_no='ADM-RACE-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE order_no='ADM-RACE-1'`)
		_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_stocks WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_sub_locations WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM users WHERE id IN (?,?,?,?)`, agentID, subUserID, adminA, adminB)
	}
	cleanup()
	t.Cleanup(cleanup)
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	mustExec(`INSERT INTO users (id, role_id, name, status, password, created_at, updated_at)
		SELECT ?, r.id, 'Race Agent', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='agen'`, agentID)
	mustExec(`INSERT INTO users (id, role_id, agent_id, name, status, password, created_at, updated_at)
		SELECT ?, r.id, ?, 'Race KKS', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='korsal-kurir-sub'`, subUserID, agentID)
	for _, id := range []int64{adminA, adminB} {
		mustExec(`INSERT INTO users (id, role_id, agent_id, name, status, password, created_at, updated_at)
			SELECT ?, r.id, ?, 'Race Admin', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='admin'`, id, agentID)
	}
	mustExec(`INSERT INTO warehouse_sub_locations (id, agent_id, owner_user_id, code, name, address, is_active, created_by, created_at, updated_at)
		VALUES (?, ?, ?, 'SUB-RACE', 'Race Sub', 'Jl', 1, ?, NOW(), NOW())`, agentID, agentID, subUserID, agentID)
	mustExec(`INSERT INTO warehouse_stocks (agent_id, product_id, stock_type, sub_location_id, quantity, created_at, updated_at)
		VALUES (?, 1, 'sub', ?, 10, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, agentID, agentID)
	created := time.Now().UTC().AddDate(0, 0, -5).Format("2006-01-02 15:04:05")
	res, err := database.ExecContext(ctx, `INSERT INTO orders (order_no, agent_id, status, payment_status, subtotal_amount, total_amount,
		recipient_name_snapshot, recipient_phone_snapshot, address_snapshot, created_at, updated_at)
		VALUES ('ADM-RACE-1', ?, 'diproses', 'unpaid', 400, 400, 'R', '0800', 'Jl', ?, ?)`, agentID, created, created)
	if err != nil {
		t.Fatal(err)
	}
	orderID, _ := res.LastInsertId()
	res, err = database.ExecContext(ctx, `INSERT INTO shipments (order_id, shipping_provider_code, status, delivery_mode, self_delivered_by_user_id, provider_meta, created_at, updated_at)
		VALUES (?, 'pickup', 'pending', 'self_sub', ?, '{}', NOW(), NOW())`, orderID, subUserID)
	if err != nil {
		t.Fatal(err)
	}
	shipmentID, _ := res.LastInsertId()
	res, err = database.ExecContext(ctx, `INSERT INTO order_items (order_id, shipment_id, product_id, product_name_snapshot, unit_price_snapshot,
		subtotal_snapshot, original_quantity, fulfilled_quantity, status, stock_source, sub_location_id, created_at, updated_at)
		VALUES (?, ?, 1, 'P', 100, 400, 4, 4, 'diproses', 'sub', ?, NOW(), NOW())`, orderID, shipmentID, agentID)
	if err != nil {
		t.Fatal(err)
	}
	itemID, _ := res.LastInsertId()
	tx, _ := database.BeginTx(ctx, nil)
	pid := int64(1)
	if err := inventory.ReserveSubStock(ctx, tx, inventory.SubReservationInput{AgentID: agentID, SubLocationID: agentID,
		OrderItemID: itemID, ProductID: &pid, Quantity: 4, ItemName: "P"}); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	svc := New(database)
	day := time.Now().In(jakarta).AddDate(0, 0, -1).Format("2006-01-02")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, id := range []int64{adminA, adminB} {
		wg.Add(1)
		go func(i int, id int64) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.AdminMarkOrderDelivered(ctx, Actor{ID: id, Role: "admin", AgentID: agentID, Status: "active"},
				AdminDeliverInput{OrderID: orderID, DeliveredOn: day})
		}(i, id)
	}
	close(start)
	wg.Wait()

	ok := 0
	for _, e := range errs {
		if e == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("exactly one Admin may succeed, got %d (%v | %v)", ok, errs[0], errs[1])
	}
	var status string
	_ = database.QueryRowContext(ctx, `SELECT status FROM orders WHERE id=?`, orderID).Scan(&status)
	var phys, moves, audits int
	_ = database.QueryRowContext(ctx, `SELECT quantity FROM warehouse_stocks WHERE agent_id=? AND stock_type='sub'`, agentID).Scan(&phys)
	_ = database.QueryRowContext(ctx, `SELECT COUNT(*) FROM stock_movements WHERE agent_id=? AND stock_type='sub'`, agentID).Scan(&moves)
	_ = database.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_logs WHERE event='order.admin_marked_delivered' AND subject_id=?`, orderID).Scan(&audits)
	if status != "terkirim" || phys != 6 || moves != 1 || audits != 1 {
		t.Fatalf("status=%s physical=%d movements=%d audits=%d; want terkirim/6/1/1", status, phys, moves, audits)
	}
}
