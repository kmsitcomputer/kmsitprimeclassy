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
