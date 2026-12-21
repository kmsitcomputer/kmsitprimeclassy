package dispatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

func openAdminDeliverDB(t *testing.T) *db.DB {
	t.Helper()
	envPath := os.Getenv("GO_ENV_FILE")
	if envPath == "" {
		envPath = filepath.Join("..", "..", ".env")
	}
	if _, err := os.Stat(envPath); err != nil {
		t.Skipf("no %s; isolated test database unavailable", envPath)
	}
	cfg, err := config.Load(config.FileGetter(envPath))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Env != config.EnvTesting || !config.IsTestingDatabase(cfg.DB.Database) {
		t.Fatalf("refusing non-testing database %q", cfg.DB.Database)
	}
	database, err := db.Open(context.Background(), cfg.DB)
	if err != nil {
		t.Skipf("isolated test database unavailable: %v", err)
	}
	return database
}

// TestAdminMarkOrderDeliveredRunsTheRealLifecycle drives a Sub-sourced self_sub order through the Admin action
// and proves the whole lifecycle happened atomically: statuses, one reservation consumption with ONE ledger row,
// the Owner's historical date, an Admin audit row — and that replay, wrong branch and bad dates are refused
// without moving stock.
func TestAdminMarkOrderDeliveredRunsTheRealLifecycle(t *testing.T) {
	database := openAdminDeliverDB(t)
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()

	const agentID, subUserID, adminUserID = int64(970), int64(971), int64(972)
	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM activity_logs WHERE subject_type='App\\Models\\Order' AND event='order.admin_marked_delivered'
			AND subject_id IN (SELECT id FROM orders WHERE order_no='ADM-DELIVER-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM stock_movements WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM sub_stock_reservations WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `UPDATE order_items SET shipment_id=NULL WHERE order_id IN (SELECT id FROM orders WHERE order_no='ADM-DELIVER-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM shipments WHERE order_id IN (SELECT id FROM orders WHERE order_no='ADM-DELIVER-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE order_no='ADM-DELIVER-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM activity_logs WHERE causer_id IN (?,?)`, adminUserID, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE order_no='ADM-DELIVER-1'`)
		_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_stocks WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_sub_locations WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM users WHERE id IN (?,?,?)`, agentID, subUserID, adminUserID)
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
		SELECT ?, r.id, 'Adm Deliver Agent', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='agen'`, agentID)
	mustExec(`INSERT INTO users (id, role_id, agent_id, name, status, password, created_at, updated_at)
		SELECT ?, r.id, ?, 'Adm Deliver KKS', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='korsal-kurir-sub'`, subUserID, agentID)
	mustExec(`INSERT INTO users (id, role_id, agent_id, name, status, password, created_at, updated_at)
		SELECT ?, r.id, ?, 'Adm Deliver Admin', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='admin'`, adminUserID, agentID)
	mustExec(`INSERT INTO warehouse_sub_locations (id, agent_id, owner_user_id, code, name, address, is_active, created_by, created_at, updated_at)
		VALUES (?, ?, ?, 'SUB-ADM', 'Adm Sub', 'Jl', 1, ?, NOW(), NOW())`, agentID, agentID, subUserID, agentID)
	mustExec(`INSERT INTO warehouse_stocks (agent_id, product_id, stock_type, sub_location_id, quantity, created_at, updated_at)
		VALUES (?, 1, 'sub', ?, 10, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, agentID, agentID)
	created := time.Now().UTC().AddDate(0, 0, -5).Format("2006-01-02 15:04:05")
	res, err := database.ExecContext(ctx, `INSERT INTO orders (order_no, agent_id, status, payment_status, subtotal_amount, total_amount,
		recipient_name_snapshot, recipient_phone_snapshot, address_snapshot, created_at, updated_at)
		VALUES ('ADM-DELIVER-1', ?, 'diproses', 'unpaid', 400, 400, 'R', '0800', 'Jl', ?, ?)`, agentID, created, created)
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
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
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
	admin := Actor{ID: adminUserID, Role: "admin", AgentID: agentID, Status: "active"}
	yesterday := time.Now().In(jakarta).AddDate(0, 0, -1).Format("2006-01-02")
	physical := func() int {
		var q int
		if err := database.QueryRowContext(ctx, `SELECT quantity FROM warehouse_stocks WHERE agent_id=? AND stock_type='sub'`, agentID).Scan(&q); err != nil {
			t.Fatal(err)
		}
		return q
	}
	domainStatus := func(err error) int {
		var de *DomainError
		if errors.As(err, &de) {
			return de.Status
		}
		return 0
	}

	// Refusals first: none of them may move stock or change state.
	if _, err := svc.AdminMarkOrderDelivered(ctx, Actor{ID: 1, Role: "admin", AgentID: agentID + 100000, Status: "active"},
		AdminDeliverInput{OrderID: orderID, DeliveredOn: yesterday}); domainStatus(err) != 404 {
		t.Fatalf("other-branch Admin: %v; want 404", err)
	}
	if _, err := svc.AdminMarkOrderDelivered(ctx, Actor{ID: 1, Role: "koordinator-kurir", AgentID: agentID, Status: "active"},
		AdminDeliverInput{OrderID: orderID, DeliveredOn: yesterday}); domainStatus(err) != 404 {
		t.Fatalf("non-Admin role: %v; want 404", err)
	}
	if _, err := svc.AdminMarkOrderDelivered(ctx, admin,
		AdminDeliverInput{OrderID: orderID, DeliveredOn: time.Now().In(jakarta).AddDate(0, 0, 3).Format("2006-01-02")}); domainStatus(err) != 422 {
		t.Fatalf("future date: %v; want 422", err)
	}
	if _, err := svc.AdminMarkOrderDelivered(ctx, admin,
		AdminDeliverInput{OrderID: orderID, DeliveredOn: time.Now().In(jakarta).AddDate(0, 0, -30).Format("2006-01-02")}); domainStatus(err) != 422 {
		t.Fatalf("date before the order: %v; want 422", err)
	}
	if got := physical(); got != 10 {
		t.Fatalf("physical after refusals = %d; want 10", got)
	}

	if _, err := svc.AdminMarkOrderDelivered(ctx, admin, AdminDeliverInput{OrderID: orderID, DeliveredOn: yesterday}); err != nil {
		t.Fatalf("admin mark delivered: %v", err)
	}
	var orderStatus, shipStatus, itemStatus string
	if err := database.QueryRowContext(ctx, `SELECT o.status, sh.status, i.status FROM orders o
		JOIN shipments sh ON sh.order_id=o.id JOIN order_items i ON i.shipment_id=sh.id WHERE o.id=?`, orderID).
		Scan(&orderStatus, &shipStatus, &itemStatus); err != nil {
		t.Fatal(err)
	}
	if orderStatus != "terkirim" || shipStatus != "delivered" || itemStatus != "terkirim" {
		t.Fatalf("statuses = order %s / shipment %s / item %s; want terkirim/delivered/terkirim", orderStatus, shipStatus, itemStatus)
	}
	if got := physical(); got != 6 {
		t.Fatalf("physical = %d; want 6 (10 - reservation 4)", got)
	}
	var moves int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM stock_movements WHERE agent_id=? AND stock_type='sub' AND quantity=-4`, agentID).Scan(&moves); err != nil || moves != 1 {
		t.Fatalf("sub ledger rows = %d, %v; want exactly 1", moves, err)
	}
	var deliveredDay string
	if err := database.QueryRowContext(ctx, `SELECT DATE_FORMAT(CONVERT_TZ(delivered_at,'+00:00','+07:00'),'%Y-%m-%d') FROM shipments WHERE id=?`, shipmentID).Scan(&deliveredDay); err != nil {
		t.Fatal(err)
	}
	if deliveredDay != yesterday {
		t.Fatalf("shipment delivered day (WIB) = %s; want the Owner's date %s", deliveredDay, yesterday)
	}
	var audits int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_logs WHERE event='order.admin_marked_delivered' AND subject_id=? AND causer_id=?`,
		orderID, admin.ID).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("admin audit rows = %d, %v; want 1", audits, err)
	}

	// Replay: the order is terminal, the Admin is told so, and nothing moves or duplicates.
	if _, err := svc.AdminMarkOrderDelivered(ctx, admin, AdminDeliverInput{OrderID: orderID, DeliveredOn: yesterday}); domainStatus(err) != 422 {
		t.Fatalf("replay: %v; want 422", err)
	}
	if got := physical(); got != 6 {
		t.Fatalf("physical after replay = %d; want 6", got)
	}
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM stock_movements WHERE agent_id=? AND stock_type='sub'`, agentID).Scan(&moves); err != nil || moves != 1 {
		t.Fatalf("ledger rows after replay = %d, %v; want 1", moves, err)
	}
}
