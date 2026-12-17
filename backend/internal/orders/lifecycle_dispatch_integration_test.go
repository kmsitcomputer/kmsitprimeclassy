package orders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

// TestAssertDispatchReadyUsesCanonicalProviderAndHandoverGates exercises the
// office order transition guard on a real disposable DB transaction. All rows
// are rolled back; no canonical or application database state is retained.
func TestAssertDispatchReadyUsesCanonicalProviderAndHandoverGates(t *testing.T) {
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
		t.Fatalf("refusing non-testing database: env=%q database=%q", cfg.Env, cfg.DB.Database)
	}
	database, err := db.Open(context.Background(), cfg.DB)
	if err != nil {
		t.Skipf("isolated test database unavailable: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	lockConn, err := database.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lockConn.Close()
	lockName := "primeclassy:testrun:" + cfg.DB.Database
	var acquired sql.NullInt64
	if err := lockConn.QueryRowContext(ctx, "SELECT GET_LOCK(?,0)", lockName).Scan(&acquired); err != nil {
		t.Fatal(err)
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		t.Fatal("test database is already owned by another runner")
	}
	defer func() { _, _ = lockConn.ExecContext(ctx, "SELECT RELEASE_LOCK(?)", lockName) }()

	var agentID, productID int64
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='agen' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&agentID); err != nil {
		t.Skipf("no active synthetic Agent fixture: %v", err)
	}
	if err := database.QueryRowContext(ctx, `SELECT id FROM products ORDER BY id LIMIT 1`).Scan(&productID); err != nil {
		t.Skipf("no product fixture: %v", err)
	}

	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	orderNo := fmt.Sprintf("IG-%x", time.Now().UTC().UnixNano())
	res, err := tx.ExecContext(ctx, `INSERT INTO orders
		(order_no,agent_id,status,payment_status,subtotal_amount,total_amount,
		recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,created_at,updated_at)
		VALUES (?,?,'diproses','unpaid',100,100,'Synthetic Dispatch Test','081234567890','Test fixture',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		orderNo, agentID)
	if err != nil {
		t.Fatal(err)
	}
	orderID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO couriers (type,agent_id,name,is_active,created_at,updated_at)
		VALUES ('internal',?,'Synthetic Dispatch Test',1,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, agentID)
	if err != nil {
		t.Fatal(err)
	}
	courierID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO shipments
		(order_id,courier_id,shipping_provider_code,status,delivery_mode,provider_meta,created_at,updated_at)
		VALUES (?,NULL,'openroute','pending','standard','{}',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, orderID)
	if err != nil {
		t.Fatal(err)
	}
	shipmentID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO order_items
		(order_id,shipment_id,product_id,product_name_snapshot,unit_price_snapshot,subtotal_snapshot,
		original_quantity,fulfilled_quantity,status,created_at,updated_at)
		VALUES (?,?,?,'Synthetic Dispatch Product',100,100,1,1,'diproses',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		orderID, shipmentID, productID)
	if err != nil {
		t.Fatal(err)
	}
	itemID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO stock_requests (agent_id,order_id,request_number,status,created_at,updated_at)
		VALUES (?,?,?,'pending',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, agentID, orderID, orderNo)
	if err != nil {
		t.Fatal(err)
	}
	requestID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO stock_request_items
		(stock_request_id,order_item_id,product_id,requested_qty,fulfilled_qty,remaining_qty,created_at,updated_at)
		VALUES (?,?,?,1,0,1,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, requestID, itemID, productID); err != nil {
		t.Fatal(err)
	}
	service := &Service{Database: database, Messages: func(key string, _ ...string) string { return key }}
	assertProblem := func(want string) {
		t.Helper()
		err := service.assertDispatchReady(ctx, tx, orderID)
		var problem *Problem
		if !errors.As(err, &problem) || problem.Status != 422 || !strings.Contains(problem.Message, want) {
			t.Fatalf("dispatch guard error=%v, want 422 containing %q", err, want)
		}
	}

	assertProblem("Kurir Toko") // openroute cannot be marked sent without Coordinator assignment.
	if _, err := tx.ExecContext(ctx, `UPDATE shipments SET courier_id=? WHERE id=?`, courierID, shipmentID); err != nil {
		t.Fatal(err)
	}
	assertProblem("belum diterima valid") // assigned courier is not enough without accepted stock.
	if _, err := tx.ExecContext(ctx, `UPDATE stock_request_items SET fulfilled_qty=1,remaining_qty=0 WHERE stock_request_id=?`, requestID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE stock_requests SET status='fulfilled' WHERE id=?`, requestID); err != nil {
		t.Fatal(err)
	}
	if err := service.assertDispatchReady(ctx, tx, orderID); err != nil {
		t.Fatalf("assigned and accepted Kurir Toko shipment was rejected: %v", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE shipments SET shipping_provider_code='pickup',courier_id=NULL WHERE id=?`, shipmentID); err != nil {
		t.Fatal(err)
	}
	if err := service.assertDispatchReady(ctx, tx, orderID); err != nil {
		t.Fatalf("pickup must not require a courier assignment: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE shipments SET shipping_provider_code='rajaongkir' WHERE id=?`, shipmentID); err != nil {
		t.Fatal(err)
	}
	assertProblem("order.payment_not_verified")
	if _, err := tx.ExecContext(ctx, `UPDATE orders SET payment_status='paid' WHERE id=?`, orderID); err != nil {
		t.Fatal(err)
	}
	assertProblem("Catat resi dan bukti serah terima")
	if _, err := tx.ExecContext(ctx, `UPDATE shipments SET tracking_number='SYNTH-123456',
		provider_meta='{"handover":{"media_id":"synthetic-fixture"}}' WHERE id=?`, shipmentID); err != nil {
		t.Fatal(err)
	}
	if err := service.assertDispatchReady(ctx, tx, orderID); err != nil {
		t.Fatalf("paid, complete single-shipment expedition handover was rejected: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO shipments
		(order_id,shipping_provider_code,status,delivery_mode,provider_meta,created_at,updated_at)
		VALUES (?,'rajaongkir','pending','standard','{}',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, orderID); err != nil {
		t.Fatal(err)
	}
	assertProblem("tidak boleh parsial")
}

// TestOrderServiceCancellationRestoresEachStockClassOnce proves the order-service
// reversal used by cancellation. The fixture is synthetic and the transaction rolls back.
func TestOrderServiceCancellationRestoresEachStockClassOnce(t *testing.T) {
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
	if _, err := tx.ExecContext(ctx, `INSERT INTO product_stocks (agent_id,product_id,quantity_on_hand,quantity_reserved,created_at,updated_at)
		VALUES (?,?,20,2,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))
		ON DUPLICATE KEY UPDATE quantity_on_hand=20, quantity_reserved=2`, agentID, productID); err != nil {
		t.Fatal(err)
	}

	orderNo := fmt.Sprintf("ODL36-%x", time.Now().UTC().UnixNano())
	res, err := tx.ExecContext(ctx, `INSERT INTO orders
		(order_no,agent_id,status,payment_status,subtotal_amount,total_amount,
		recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,created_at,updated_at)
		VALUES (?,?,'diproses','unpaid',100,100,'Synthetic Lifecycle','08000000000','Fixture',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		orderNo, agentID)
	if err != nil {
		t.Fatal(err)
	}
	orderID, _ := res.LastInsertId()
	res, err = tx.ExecContext(ctx, `INSERT INTO order_items
		(order_id,product_id,product_name_snapshot,unit_price_snapshot,subtotal_snapshot,
		original_quantity,fulfilled_quantity,status,created_at,updated_at)
		VALUES (?,?,'Synthetic Lifecycle Product',50,100,2,0,'diproses',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		orderID, productID)
	if err != nil {
		t.Fatal(err)
	}
	itemID, _ := res.LastInsertId()
	res, err = tx.ExecContext(ctx, `INSERT INTO stock_requests (agent_id,order_id,request_number,status,created_at,updated_at)
		VALUES (?,?,?,'pending',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, agentID, orderID, orderNo)
	if err != nil {
		t.Fatal(err)
	}
	requestID, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `INSERT INTO stock_request_items
		(stock_request_id,order_item_id,product_id,requested_qty,fulfilled_qty,remaining_qty,created_at,updated_at)
		VALUES (?,?,?,2,0,2,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, requestID, itemID, productID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements
		(agent_id,product_id,product_variation_id,type,quantity,stock_type,reference_type,reference_id,note,created_by,created_at)
		VALUES (?, ?, NULL, 'adjustment', -2, 'legacy', ?, ?, 'order-service fixture', ?, UTC_TIMESTAMP())`,
		agentID, productID, inventory.HistoricalDeductionRef, itemID, agentID); err != nil {
		t.Fatal(err)
	}

	onHand := func() int {
		t.Helper()
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT quantity_on_hand FROM product_stocks WHERE agent_id=? AND product_id=?`,
			agentID, productID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	reserved := func() int {
		t.Helper()
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT quantity_reserved FROM product_stocks WHERE agent_id=? AND product_id=?`,
			agentID, productID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	beforeHand, beforeReserved := onHand(), reserved()
	service := &Service{Database: database, Messages: func(key string, _ ...string) string { return key }}
	if err := service.reverseOrderInventory(ctx, tx, orderID, agentID, agentID); err != nil {
		t.Fatalf("first cancellation reversal: %v", err)
	}
	if got := onHand() - beforeHand; got != 2 {
		t.Fatalf("historical restoration delta = %d, want 2", got)
	}
	if got := beforeReserved - reserved(); got != 0 {
		t.Fatalf("historical cancellation released an ordinary reservation: %d", got)
	}
	if err := service.reverseOrderInventory(ctx, tx, orderID, agentID, agentID); err != nil {
		t.Fatalf("repeated cancellation reversal: %v", err)
	}
	if onHand() != beforeHand+2 || reserved() != beforeReserved {
		t.Fatalf("repeated cancellation changed stock again: on_hand=%d reserved=%d", onHand(), reserved())
	}

	// A receipt of an already deducted historical unit must not move physical stock.
	// The following order is separate and is also rolled back.
	res, err = tx.ExecContext(ctx, `INSERT INTO orders
		(order_no,agent_id,status,payment_status,subtotal_amount,total_amount,
		recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,created_at,updated_at)
		VALUES (?,?,'diproses','unpaid',50,50,'Synthetic Receipt','08000000001','Fixture',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		orderNo+"R", agentID)
	if err != nil {
		t.Fatal(err)
	}
	receiptOrderID, _ := res.LastInsertId()
	res, err = tx.ExecContext(ctx, `INSERT INTO order_items
		(order_id,product_id,product_name_snapshot,unit_price_snapshot,subtotal_snapshot,
		original_quantity,fulfilled_quantity,status,created_at,updated_at)
		VALUES (?,?,'Synthetic Receipt Product',50,50,2,0,'diproses',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		receiptOrderID, productID)
	if err != nil {
		t.Fatal(err)
	}
	receiptItemID, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements
		(agent_id,product_id,product_variation_id,type,quantity,stock_type,reference_type,reference_id,note,created_by,created_at)
		VALUES (?, ?, NULL, 'adjustment', -2, 'legacy', ?, ?, 'receipt fixture', ?, UTC_TIMESTAMP())`,
		agentID, productID, inventory.HistoricalDeductionRef, receiptItemID, agentID); err != nil {
		t.Fatal(err)
	}
	handBeforeReceipt := onHand()
	target := inventory.ProductTarget(productID)
	if err := inventory.RecordHistoricalLifecycle(ctx, tx, agentID, agentID, receiptItemID, target.ProductID, target.VariationID,
		"legacy", inventory.HistoricalConsumedRef, 2, "order-service receipt"); err != nil {
		t.Fatal(err)
	}
	if onHand() != handBeforeReceipt {
		t.Fatalf("historical receipt changed on-hand by %d", onHand()-handBeforeReceipt)
	}
}

func TestOrderServiceCancellationRetryReturnsExistingCancellation(t *testing.T) {
	database := openDisposableOrdersDB(t)
	t.Cleanup(func() { _ = database.Close() })
	ctx := context.Background()
	if _, err := database.ExecContext(ctx, `DELETE FROM orders WHERE order_no LIKE 'CANCEL-RETRY-%'`); err != nil {
		t.Fatal("remove stale cancellation retry fixture:", err)
	}
	var agentID, superAdminID int64
	if err := database.QueryRowContext(ctx, `SELECT id FROM users WHERE status='active' AND agent_id IS NOT NULL ORDER BY id LIMIT 1`).Scan(&agentID); err != nil {
		t.Skipf("no active Agent fixture: %v", err)
	}
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='super_admin' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&superAdminID); err != nil {
		t.Skipf("no active Super Admin fixture: %v", err)
	}
	orderNo := fmt.Sprintf("CANCEL-RETRY-%x", time.Now().UTC().UnixNano())
	res, err := database.ExecContext(ctx, `INSERT INTO orders
		(order_no,agent_id,status,payment_status,subtotal_amount,total_amount,
		recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,
		notes,cancelled_at,cancelled_by,cancellation_reason,created_at,updated_at)
		VALUES (?,?,'dibatalkan','unpaid',0,0,'Synthetic Cancel Retry','08000000000','Fixture',
		'Leave at the front desk',UTC_TIMESTAMP(6),?,'Original cancellation reason',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		orderNo, agentID, superAdminID)
	if err != nil {
		t.Fatal("create cancelled order fixture:", err)
	}
	orderID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := database.ExecContext(context.Background(), `DELETE FROM orders WHERE id=?`, orderID); err != nil {
			t.Errorf("remove cancelled order fixture: %v", err)
		}
	})

	service := &Service{Database: database, Messages: func(key string, _ ...string) string { return key }}
	order, err := service.Cancel(ctx, CancelInput{ActorID: superAdminID, ActorRole: "super_admin", OrderID: orderID, Reason: "retry after response timeout"})
	if err != nil {
		t.Fatalf("retrying cancellation returned an error: %v", err)
	}
	if order.Status != "dibatalkan" {
		t.Fatalf("retry returned order status %q, want dibatalkan", order.Status)
	}
	if order.Notes == nil || *order.Notes != "Leave at the front desk" {
		t.Fatalf("order note was not loaded: %#v", order.Notes)
	}
	var reason string
	if err := database.QueryRowContext(ctx, `SELECT cancellation_reason FROM orders WHERE id=?`, orderID).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if reason != "Original cancellation reason" {
		t.Fatalf("retry overwrote the original cancellation reason: %q", reason)
	}
}

func openDisposableOrdersDB(t *testing.T) *db.DB {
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
		t.Fatalf("refusing non-testing database: env=%q database=%q", cfg.Env, cfg.DB.Database)
	}
	database, err := db.Open(context.Background(), cfg.DB)
	if err != nil {
		t.Skipf("isolated test database unavailable: %v", err)
	}
	return database
}
