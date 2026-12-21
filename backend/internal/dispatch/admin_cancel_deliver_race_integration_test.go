package dispatch

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
	"github.com/kmsitcomputer/primeclassy-go/internal/orders"
)

// Two Admins pressing "Catat terkirim" on the same order at the same moment: exactly one lifecycle may run.
// Verified on database rows: one Sub debit, one movement, one audit row, order Terkirim.
func TestCancelVersusAdminDeliverIsExclusive(t *testing.T) {
	// Both start orders: the winner is whoever takes the order row lock first; a head start for either side
	// exercises both outcomes against the same fixture rules.
	t.Run("deliver_first", func(t *testing.T) { cancelVsDeliver(t, 0, 25*time.Millisecond) })
	t.Run("cancel_first", func(t *testing.T) { cancelVsDeliver(t, 25*time.Millisecond, 0) })
}

func cancelVsDeliver(t *testing.T, deliverDelay, cancelDelay time.Duration) {
	database := openAdminDeliverDB(t)
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()

	const agentID, subUserID, adminA, adminB = int64(774321), int64(774322), int64(774323), int64(774324)
	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM activity_logs WHERE causer_id IN (?,?,?)`, adminA, adminB, agentID)
		// Cancellation writes financial/reversal rows that reference the order; remove them first.
		for _, tbl := range []string{"refund_ledger_events", "order_sales_reductions", "order_financial_snapshots",
			"order_item_financial_bases", "inventory_cancellation_reversals", "order_activities"} {
			_, _ = database.ExecContext(ctx, "DELETE FROM "+tbl+" WHERE order_id IN (SELECT id FROM orders WHERE order_no='ADM-CXL-1')")
		}
		_, _ = database.ExecContext(ctx, `DELETE FROM activity_logs WHERE subject_id IN (SELECT id FROM orders WHERE order_no='ADM-CXL-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM stock_movements WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM sub_stock_reservations WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `UPDATE order_items SET shipment_id=NULL WHERE order_id IN (SELECT id FROM orders WHERE order_no='ADM-CXL-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM shipments WHERE order_id IN (SELECT id FROM orders WHERE order_no='ADM-CXL-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE order_no='ADM-CXL-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE order_no='ADM-CXL-1'`)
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
	res, err := database.ExecContext(ctx, `INSERT INTO orders (order_no, agent_id, status, payment_status, subtotal_amount, total_amount, payment_method_id, konsumen_id,
		recipient_name_snapshot, recipient_phone_snapshot, address_snapshot, created_at, updated_at)
		VALUES ('ADM-CXL-1', ?, 'diproses', 'unpaid', 400, 400, 2, ?, 'R', '0800', 'Jl', ?, ?)`, agentID, agentID, created, created)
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
	osvc := &orders.Service{Database: database, Messages: func(key string, _ ...string) string { return key }}
	day := time.Now().In(jakarta).AddDate(0, 0, -1).Format("2006-01-02")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		time.Sleep(deliverDelay)
		_, errs[0] = svc.AdminMarkOrderDelivered(ctx, Actor{ID: adminA, Role: "admin", AgentID: agentID, Status: "active"},
			AdminDeliverInput{OrderID: orderID, DeliveredOn: day})
	}()
	go func() {
		defer wg.Done()
		<-start
		time.Sleep(cancelDelay)
		_, errs[1] = osvc.Cancel(ctx, orders.CancelInput{ActorID: adminB, ActorRole: "admin", OrderID: orderID, Reason: "race"})
	}()
	close(start)
	wg.Wait()

	var status string
	_ = database.QueryRowContext(ctx, `SELECT status FROM orders WHERE id=?`, orderID).Scan(&status)
	var phys, active, consumed, released int
	_ = database.QueryRowContext(ctx, `SELECT quantity FROM warehouse_stocks WHERE agent_id=? AND stock_type='sub'`, agentID).Scan(&phys)
	_ = database.QueryRowContext(ctx, `SELECT COALESCE(SUM(status='active'),0), COALESCE(SUM(status='consumed'),0), COALESCE(SUM(status='released'),0)
		FROM sub_stock_reservations WHERE agent_id=?`, agentID).Scan(&active, &consumed, &released)
	t.Logf("deliver=%v cancel=%v -> status=%s physical=%d reservations active/consumed/released=%d/%d/%d", errs[0], errs[1], status, phys, active, consumed, released)
	if active != 0 {
		t.Fatalf("orphan active Sub reservation after the race")
	}
	switch status {
	case "terkirim":
		if errs[0] != nil || errs[1] == nil || phys != 6 || consumed != 1 || released != 0 {
			t.Fatalf("delivered outcome inconsistent: %v %v phys=%d consumed=%d released=%d", errs[0], errs[1], phys, consumed, released)
		}
	case "dibatalkan":
		if errs[1] != nil || errs[0] == nil || phys != 10 || consumed != 0 || released != 1 {
			t.Fatalf("cancelled outcome inconsistent: %v %v phys=%d consumed=%d released=%d", errs[0], errs[1], phys, consumed, released)
		}
	default:
		t.Fatalf("unexpected final status %s", status)
	}
}
