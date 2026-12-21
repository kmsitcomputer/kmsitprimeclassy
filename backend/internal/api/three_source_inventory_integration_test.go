package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/dispatch"
	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
	"github.com/kmsitcomputer/primeclassy-go/internal/orders"
)

// TestThreeSourceInventoryReservationAndDispatchIsolation exercises one synthetic
// 1000/100/50 inventory setup against the real test database and the canonical
// reservation/dispatch services. The fixture is removed and the seeded Agent
// commitment is restored even when an assertion fails.
func TestThreeSourceInventoryReservationAndDispatchIsolation(t *testing.T) {
	envPath := os.Getenv("GO_ENV_FILE")
	if envPath == "" {
		t.Fatal("GO_ENV_FILE required for isolated MariaDB integration")
	}
	fileEnv := config.FileGetter(envPath)
	cfg, err := config.Load(func(key string) string {
		switch key {
		case "APP_ENV":
			return "testing"
		case "DB_DATABASE":
			return "primeclassy_testing"
		default:
			return fileEnv(key)
		}
	})
	if err != nil || cfg.Env != config.EnvTesting || !config.IsTestingDatabase(cfg.DB.Database) {
		t.Fatal("requires isolated primeclassy_testing database configuration")
	}
	database, err := db.Open(context.Background(), cfg.DB)
	if err != nil {
		t.Fatal("open isolated test DB:", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	lockConn, err := database.Conn(context.Background())
	if err != nil {
		t.Fatal("open test DB lock connection:", err)
	}
	defer lockConn.Close()
	var acquired sql.NullInt64
	if err := lockConn.QueryRowContext(context.Background(), `SELECT GET_LOCK('primeclassy:testrun:primeclassy_testing',0)`).Scan(&acquired); err != nil {
		t.Fatal(err)
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		t.Fatal("test database is already owned by another runner")
	}
	defer func() {
		_, _ = lockConn.ExecContext(context.Background(), `SELECT RELEASE_LOCK('primeclassy:testrun:primeclassy_testing')`)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	var agentID, sksID, sksLocationID, kksRoleID, productID int64
	if err := database.QueryRowContext(ctx, `SELECT id FROM users WHERE id=10 AND status='active'`).Scan(&agentID); err != nil {
		t.Fatal("synthetic Agent fixture unavailable:", err)
	}
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id WHERE r.slug='sales-kurir-sub' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&sksID); err != nil {
		t.Fatal("synthetic SKS fixture unavailable:", err)
	}
	if err := database.QueryRowContext(ctx, `SELECT id FROM warehouse_sub_locations WHERE owner_user_id=? AND is_active=1 ORDER BY id LIMIT 1`, sksID).Scan(&sksLocationID); err != nil {
		t.Fatal("synthetic SKS Sub Location unavailable:", err)
	}
	if err := database.QueryRowContext(ctx, `SELECT id FROM roles WHERE slug='korsal-kurir-sub'`).Scan(&kksRoleID); err != nil {
		t.Fatal("KKS role fixture unavailable:", err)
	}
	productID = 3 // synthetic, simple, active product from seed_test_fixtures.sql

	suffix := fmt.Sprintf("%08x", time.Now().UTC().UnixNano())
	kksEmail := "three-source-kks-" + suffix + "@test.invalid"
	kksPhone := fmt.Sprintf("08%010d", time.Now().UTC().UnixNano()%10_000_000_000)
	orderPrefix := "3S" + suffix[:5]
	var kksID, kksLocationID, transitStockID, kksStockID, sksStockID int64
	var agentReservedBefore int64
	if err := database.QueryRowContext(ctx, `SELECT quantity_reserved FROM product_stocks WHERE agent_id=? AND product_id=?`, agentID, productID).Scan(&agentReservedBefore); err != nil {
		t.Fatal("read Agent commitment baseline:", err)
	}
	var orderIDs, itemIDs, shipmentIDs, returnIDs, returnItemIDs []int64

	// This database is explicitly isolated and synthetic. Restore every row written
	// by this test; never reset or reseed the shared test schema here.
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanCancel()
		if len(orderIDs) > 0 {
			for _, id := range orderIDs {
				_, _ = database.ExecContext(cleanCtx, `DELETE FROM activity_logs WHERE subject_id=? OR (event='shipment.status_changed' AND JSON_EXTRACT(properties,'$.order_id')=?)`, id, id)
				_, _ = database.ExecContext(cleanCtx, `DELETE FROM stock_movements WHERE reference_type='order' AND reference_id=?`, id)
				_, _ = database.ExecContext(cleanCtx, `DELETE FROM stock_movements WHERE reference_type='App\\Models\\Order' AND reference_id=?`, id)
				_, _ = database.ExecContext(cleanCtx, `DELETE FROM stock_requests WHERE order_id=?`, id)
			}
		}
		for _, id := range returnIDs {
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM activity_logs WHERE subject_type='App\\Models\\ReturnRequest' AND subject_id=?`, id)
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM refund_payouts WHERE order_id IN (SELECT order_id FROM returns WHERE id=?)`, id)
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM refund_attempts WHERE obligation_id IN (SELECT id FROM refund_obligations WHERE order_id IN (SELECT order_id FROM returns WHERE id=?))`, id)
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM refund_ledger_events WHERE order_id IN (SELECT order_id FROM returns WHERE id=?)`, id)
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM refund_obligations WHERE order_id IN (SELECT order_id FROM returns WHERE id=?)`, id)
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM order_sales_reductions WHERE order_id IN (SELECT order_id FROM returns WHERE id=?)`, id)
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM order_item_financial_bases WHERE order_id IN (SELECT order_id FROM returns WHERE id=?)`, id)
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM order_financial_snapshot_units WHERE snapshot_id IN (SELECT id FROM order_financial_snapshots WHERE order_id IN (SELECT order_id FROM returns WHERE id=?))`, id)
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM order_financial_snapshots WHERE order_id IN (SELECT order_id FROM returns WHERE id=?)`, id)
		}
		for _, id := range returnItemIDs {
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM stock_movements WHERE reference_type='App\\Models\\ReturnItem' AND reference_id=?`, id)
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM return_items WHERE id=?`, id)
		}
		for _, id := range returnIDs {
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM returns WHERE id=?`, id)
		}
		if len(itemIDs) > 0 {
			for _, id := range itemIDs {
				_, _ = database.ExecContext(cleanCtx, `DELETE FROM sub_stock_reservations WHERE order_item_id=?`, id)
				_, _ = database.ExecContext(cleanCtx, `DELETE FROM order_items WHERE id=?`, id)
			}
		}
		if len(shipmentIDs) > 0 {
			for _, id := range shipmentIDs {
				_, _ = database.ExecContext(cleanCtx, `DELETE FROM shipments WHERE id=?`, id)
			}
		}
		if len(orderIDs) > 0 {
			for _, id := range orderIDs {
				_, _ = database.ExecContext(cleanCtx, `DELETE FROM orders WHERE id=?`, id)
			}
		}
		_, _ = database.ExecContext(cleanCtx, `UPDATE product_stocks SET quantity_reserved=? WHERE agent_id=? AND product_id=?`, agentReservedBefore, agentID, productID)
		if transitStockID != 0 {
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM warehouse_stocks WHERE id=?`, transitStockID)
		}
		if kksStockID != 0 {
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM warehouse_stocks WHERE id=?`, kksStockID)
		}
		if sksStockID != 0 {
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM warehouse_stocks WHERE id=?`, sksStockID)
		}
		if kksLocationID != 0 {
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM warehouse_sub_locations WHERE id=?`, kksLocationID)
		}
		if kksID != 0 {
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM user_closures WHERE ancestor_id=? OR descendant_id=?`, kksID, kksID)
			_, _ = database.ExecContext(cleanCtx, `DELETE FROM users WHERE id=?`, kksID)
		}
		var left int
		if err := database.QueryRowContext(cleanCtx, `SELECT
			(SELECT COUNT(*) FROM users WHERE email=?)+
			(SELECT COUNT(*) FROM warehouse_sub_locations WHERE owner_user_id=?)+
			(SELECT COUNT(*) FROM orders WHERE order_no LIKE ?)+
			(SELECT COUNT(*) FROM returns r JOIN orders o ON o.id=r.order_id WHERE o.order_no LIKE ?)`, kksEmail, kksID, orderPrefix+"%", orderPrefix+"%").Scan(&left); err != nil {
			t.Errorf("verify synthetic cleanup: %v", err)
		} else if left != 0 {
			t.Errorf("synthetic three-source fixture left %d rows", left)
		}
	})

	res, err := database.ExecContext(ctx, `INSERT INTO users(role_id,parent_id,agent_id,name,email,phone,password,status,created_at,updated_at)
		VALUES (?, ?, ?, 'Three-source KKS', ?, ?, 'synthetic-test-hash', 'active', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`,
		kksRoleID, agentID, agentID, kksEmail, kksPhone)
	if err != nil {
		t.Fatal("create synthetic KKS account:", err)
	}
	kksID, err = res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO user_closures(ancestor_id,descendant_id,depth) VALUES (?,?,0),(?,?,1),(1,?,2)`, kksID, kksID, agentID, kksID, kksID); err != nil {
		t.Fatal("create KKS hierarchy fixture:", err)
	}
	res, err = database.ExecContext(ctx, `INSERT INTO warehouse_sub_locations(agent_id,owner_user_id,code,name,is_active,created_by,created_at,updated_at)
		VALUES (?,?,?,? ,1,?,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, agentID, kksID, "3SRC-KKS-"+suffix, "Three-source KKS", agentID)
	if err != nil {
		t.Fatal("create synthetic KKS Sub Location:", err)
	}
	kksLocationID, _ = res.LastInsertId()
	for _, row := range []struct {
		locationID int64
		quantity   int
		out        *int64
	}{{0, 1000, &transitStockID}, {kksLocationID, 100, &kksStockID}, {sksLocationID, 50, &sksStockID}} {
		stockType := "sub"
		var loc any = row.locationID
		if row.locationID == 0 {
			stockType, loc = "transit", nil
		}
		stockRes, insertErr := database.ExecContext(ctx, `INSERT INTO warehouse_stocks(agent_id,product_id,stock_type,sub_location_id,quantity,created_at,updated_at)
			VALUES (?,?, ?, ?, ?, UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`, agentID, productID, stockType, loc, row.quantity)
		if insertErr != nil {
			t.Fatal("create synthetic stock target:", insertErr)
		}
		*row.out, _ = stockRes.LastInsertId()
	}

	createOrder := func(label string, source string, subLocationID, ownerID *int64, quantity int) (int64, int64, int64) {
		t.Helper()
		orderNo := orderPrefix + "-" + label
		res, err := database.ExecContext(ctx, `INSERT INTO orders(order_no,agent_id,status,payment_status,subtotal_amount,total_amount,
			recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,created_at,updated_at)
			VALUES (?,?,'diproses','unpaid',?,?,'Synthetic workflow','08123456789','Test-only fixture',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
			orderNo, agentID, quantity*100, quantity*100)
		if err != nil {
			t.Fatal("create synthetic order:", err)
		}
		orderID, _ := res.LastInsertId()
		orderIDs = append(orderIDs, orderID)
		deliveryMode := "standard"
		if source == "sub" {
			deliveryMode = "self_sub"
		}
		var selfDelivered any
		if ownerID != nil {
			selfDelivered = *ownerID
		}
		res, err = database.ExecContext(ctx, `INSERT INTO shipments(order_id,shipping_provider_code,status,delivery_mode,self_delivered_by_user_id,provider_meta,created_at,updated_at)
			VALUES (?,'pickup','pending',?,?, '{}',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, orderID, deliveryMode, selfDelivered)
		if err != nil {
			t.Fatal("create synthetic shipment:", err)
		}
		shipmentID, _ := res.LastInsertId()
		shipmentIDs = append(shipmentIDs, shipmentID)
		res, err = database.ExecContext(ctx, `INSERT INTO order_items(order_id,shipment_id,product_id,stock_source,sub_location_id,
			product_name_snapshot,unit_price_snapshot,subtotal_snapshot,original_quantity,fulfilled_quantity,status,created_at,updated_at)
			VALUES (?,?,?,?,?,'Three-source product',100,?, ?, ?, 'diproses',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
			orderID, shipmentID, productID, source, subLocationID, quantity*100, quantity, quantity)
		if err != nil {
			t.Fatal("create synthetic order item:", err)
		}
		itemID, _ := res.LastInsertId()
		itemIDs = append(itemIDs, itemID)
		return orderID, itemID, shipmentID
	}

	actorID := agentID
	agentOrder, _, _ := createOrder("AGENT", "agent", nil, nil, 15)
	lockTx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := inventory.LockReservationTargets(ctx, lockTx, agentID, []inventory.Target{inventory.ProductTarget(productID)}); err == nil {
		err = inventory.ReserveForProduct(ctx, lockTx, agentID, productID, 15, inventory.ReservationReference{Type: "order", ID: agentOrder, CreatedBy: &actorID}, "Three-source product")
	}
	if err != nil {
		_ = lockTx.Rollback()
		t.Fatal("reserve Agent Transit order:", err)
	}
	if err := lockTx.Commit(); err != nil {
		t.Fatal(err)
	}

	createSubOrder := func(label string, ownerID, locationID int64, quantity int) (int64, int64, int64) {
		t.Helper()
		location := locationID
		_, itemID, shipmentID := createOrder(label, "sub", &location, &ownerID, quantity)
		tx, err := database.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := inventory.ReserveSubStock(ctx, tx, inventory.SubReservationInput{
			AgentID: agentID, SubLocationID: locationID, OrderItemID: itemID,
			ProductID: &productID, Quantity: quantity, ReservedBy: &ownerID, ItemName: "Three-source product",
		}); err != nil {
			_ = tx.Rollback()
			t.Fatalf("reserve %s Sub stock: %v", label, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return itemID, shipmentID, locationID
	}
	_, kksShipmentID, _ := createSubOrder("KKS", kksID, kksLocationID, 10)
	_, sksShipmentID, _ := createSubOrder("SKS", sksID, sksLocationID, 5)

	assertInt := func(label string, query string, args ...any) int64 {
		t.Helper()
		var got int64
		if err := database.QueryRowContext(ctx, query, args...).Scan(&got); err != nil {
			t.Fatalf("read %s: %v", label, err)
		}
		return got
	}
	if got := assertInt("Agent Transit baseline", `SELECT quantity FROM warehouse_stocks WHERE id=?`, transitStockID); got != 1000 {
		t.Fatalf("Agent Transit quantity=%d, want 1000", got)
	}
	if got := assertInt("Agent reserved", `SELECT quantity_reserved FROM product_stocks WHERE agent_id=? AND product_id=?`, agentID, productID); got != agentReservedBefore+15 {
		t.Fatalf("Agent reservation=%d, baseline %d + 15", got, agentReservedBefore)
	}
	for _, tc := range []struct {
		name string
		id   int64
		want int64
	}{{"KKS active reservation", itemIDs[1], 10}, {"SKS active reservation", itemIDs[2], 5}} {
		if got := assertInt(tc.name, `SELECT quantity FROM sub_stock_reservations WHERE order_item_id=? AND status='active'`, tc.id); got != tc.want {
			t.Fatalf("%s=%d, want %d", tc.name, got, tc.want)
		}
	}

	dispatcher := dispatch.New(database)
	if err := dispatcher.TransitionShipment(ctx, dispatch.Actor{ID: agentID, Role: "agen", AgentID: agentID, Status: "active"}, kksShipmentID, "dikirim"); err != nil {
		t.Fatal("dispatch KKS self-delivery:", err)
	}
	if err := dispatcher.TransitionShipment(ctx, dispatch.Actor{ID: agentID, Role: "agen", AgentID: agentID, Status: "active"}, sksShipmentID, "dikirim"); err != nil {
		t.Fatal("dispatch SKS self-delivery:", err)
	}
	if got := assertInt("KKS Sub physical stock after dispatch", `SELECT quantity FROM warehouse_stocks WHERE id=?`, kksStockID); got != 90 {
		t.Fatalf("KKS physical stock=%d, want 90", got)
	}
	if got := assertInt("SKS Sub physical stock after dispatch", `SELECT quantity FROM warehouse_stocks WHERE id=?`, sksStockID); got != 45 {
		t.Fatalf("SKS physical stock=%d, want 45", got)
	}
	// Every physical Sub debit must be reconcilable: one ledger row per consumed line, with the debited quantity.
	if got := assertInt("KKS Sub ledger debit", `SELECT COALESCE(SUM(quantity),0) FROM stock_movements WHERE stock_type='sub' AND sub_location_id=? AND type='fulfillment'`, kksLocationID); got != -10 {
		t.Fatalf("KKS Sub ledger debit=%d, want -10", got)
	}
	for _, tc := range []struct {
		name string
		id   int64
	}{{"KKS consumed reservation", itemIDs[1]}, {"SKS consumed reservation", itemIDs[2]}} {
		if got := assertInt(tc.name, `SELECT COUNT(*) FROM sub_stock_reservations WHERE order_item_id=? AND status='consumed'`, tc.id); got != 1 {
			t.Fatalf("%s count=%d, want 1", tc.name, got)
		}
	}
	if err := dispatcher.TransitionShipment(ctx, dispatch.Actor{ID: agentID, Role: "agen", AgentID: agentID, Status: "active"}, kksShipmentID, "dikirim"); err == nil {
		t.Fatal("replayed KKS dispatch unexpectedly succeeded")
	}
	if got := assertInt("KKS Sub physical stock after dispatch replay", `SELECT quantity FROM warehouse_stocks WHERE id=?`, kksStockID); got != 90 {
		t.Fatalf("replayed KKS dispatch changed physical stock to %d", got)
	}

	// Separate KKS and SKS cancellations release only their own active reservations.
	cancelledKKSItem, _, _ := createSubOrder("KKS-CANCEL", kksID, kksLocationID, 2)
	cancelledSKSItem, _, _ := createSubOrder("SKS-CANCEL", sksID, sksLocationID, 2)
	for _, tc := range []struct {
		itemID int64
		owner  int64
		name   string
	}{{cancelledKKSItem, kksID, "KKS"}, {cancelledSKSItem, sksID, "SKS"}} {
		tx, err := database.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := inventory.ReleaseSubStock(ctx, tx, tc.itemID, &tc.owner, "synthetic three-source cancellation"); err != nil {
			_ = tx.Rollback()
			t.Fatalf("release cancelled %s Sub reservation: %v", tc.name, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if got := assertInt(tc.name+" released reservation", `SELECT COUNT(*) FROM sub_stock_reservations WHERE order_item_id=? AND status='released'`, tc.itemID); got != 1 {
			t.Fatalf("%s released reservation count=%d, want 1", tc.name, got)
		}
	}
	if got := assertInt("KKS stock after cancelled Sub order", `SELECT quantity FROM warehouse_stocks WHERE id=?`, kksStockID); got != 90 {
		t.Fatalf("cancelled KKS Sub order changed physical stock to %d", got)
	}
	if got := assertInt("SKS stock after cancelled Sub order", `SELECT quantity FROM warehouse_stocks WHERE id=?`, sksStockID); got != 45 {
		t.Fatalf("cancelled SKS Sub order changed physical stock to %d", got)
	}

	// A cancelled Agent order releases the reservation once without changing Transit;
	// delivered Sub stock remains isolated at its own source throughout.
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := inventory.ReleaseForProduct(ctx, tx, agentID, productID, 15, inventory.ReservationReference{Type: "order", ID: agentOrder, CreatedBy: &actorID}); err != nil {
		_ = tx.Rollback()
		t.Fatal("release cancelled Agent reservation:", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := assertInt("KKS stock after fulfilled quantity", `SELECT quantity FROM warehouse_stocks WHERE id=?`, kksStockID); got != 90 {
		t.Fatalf("KKS fulfilled stock=%d, want 90", got)
	}
	if got := assertInt("KKS active reservation after fulfillment", `SELECT COUNT(*) FROM sub_stock_reservations WHERE order_item_id=? AND status='active'`, itemIDs[1]); got != 0 {
		t.Fatalf("KKS reservation still active after fulfillment: %d", got)
	}
	if got := assertInt("KKS consumed reservation after fulfillment", `SELECT COUNT(*) FROM sub_stock_reservations WHERE order_item_id=? AND status='consumed'`, itemIDs[1]); got != 1 {
		t.Fatalf("KKS consumed reservation count=%d, want 1", got)
	}

	// Compose a KKS Sub-sourced delivered order with review, warehouse inspection,
	// one physical return restock, and replay protection. Refund ledger behavior is
	// covered by TestKKSReturnReviewInspectionAndRestockAreScopedAndIdempotent.
	var returnOrderID int64
	if err := database.QueryRowContext(ctx, `SELECT order_id FROM order_items WHERE id=?`, itemIDs[1]).Scan(&returnOrderID); err != nil {
		t.Fatal("read dispatched KKS order for return:", err)
	}
	if _, err := database.ExecContext(ctx, `UPDATE orders SET status='terkirim',payment_status='paid',paid_amount=1000,remaining_amount=0 WHERE id=?`, returnOrderID); err != nil {
		t.Fatal("mark synthetic KKS return order delivered:", err)
	}
	if _, err := database.ExecContext(ctx, `UPDATE order_items SET fulfilled_quantity=10,returned_quantity=1,status='pengembalian' WHERE id=?`, itemIDs[1]); err != nil {
		t.Fatal("mark synthetic KKS return item fulfilled:", err)
	}
	ret, err := database.ExecContext(ctx, `INSERT INTO returns(order_id,requested_by,reason,evidence_path,status,total_refund_amount,created_at,updated_at)
		VALUES (?,?,'Synthetic integrated return','returns/test-only.png','requested',100,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, returnOrderID, kksID)
	if err != nil {
		t.Fatal("create synthetic KKS return:", err)
	}
	returnID, _ := ret.LastInsertId()
	returnIDs = append(returnIDs, returnID)
	retItem, err := database.ExecContext(ctx, `INSERT INTO return_items(return_id,order_item_id,quantity_returned,refund_amount,restock,status,refund_status,created_at,updated_at)
		VALUES (?,?,1,100,1,'pending','not_required',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, returnID, itemIDs[1])
	if err != nil {
		t.Fatal("create synthetic KKS return item:", err)
	}
	returnItemID, _ := retItem.LastInsertId()
	returnItemIDs = append(returnItemIDs, returnItemID)
	admin, err := auth.FindUserByID(ctx, database, 11)
	if err != nil {
		t.Fatal("load isolated admin actor:", err)
	}
	warehouse, err := auth.FindUserByID(ctx, database, 15)
	if err != nil {
		t.Fatal("load isolated warehouse actor:", err)
	}
	server := &Server{database: database}
	invoke := func(handler http.HandlerFunc, actor *auth.User, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/warehouse/returns/"+fmt.Sprint(returnItemID)+"/finalize", strings.NewReader(body))
		req.SetPathValue("item", fmt.Sprint(returnItemID))
		req = req.WithContext(withState(req.Context(), &requestState{User: actor, Locale: "id"}))
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec
	}
	admin.Role = "admin"
	warehouse.Role = "gudang"
	warehouse.AgentID = &agentID
	returnSvc := &orders.Service{Database: database, Messages: func(string, ...string) string { return "test" }}
	if err := returnSvc.ReviewReturn(ctx, orders.ReturnReviewInput{ReturnID: returnID, ActorID: admin.ID, ActorRole: "admin", Approved: true}); err != nil {
		t.Fatal("approve synthetic KKS return:", err)
	}
	var ownerID, obligationID int64
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id WHERE r.slug='super_admin' ORDER BY u.id LIMIT 1`).Scan(&ownerID); err != nil {
		t.Fatal("load isolated super-admin actor:", err)
	}
	if err := database.QueryRowContext(ctx, `SELECT id FROM refund_obligations WHERE order_id=? AND source_type='return_stage'`, returnOrderID).Scan(&obligationID); err != nil {
		t.Fatal("load synthetic return refund obligation:", err)
	}
	if err := returnSvc.ApproveRefundObligation(ctx, obligationID, ownerID); err != nil {
		t.Fatal("approve synthetic return refund obligation:", err)
	}
	attemptID, err := returnSvc.CreateRefundAttempt(ctx, obligationID, ownerID, orders.CreateRefundAttemptInput{
		AmountCents: 10000, Method: "cash", IdempotencyKey: "three-source-return:" + suffix,
	})
	if err != nil {
		t.Fatal("create synthetic return payout attempt:", err)
	}
	if err := returnSvc.InitiateRefundAttempt(ctx, attemptID, ownerID, nil); err != nil {
		t.Fatal("initiate synthetic return payout attempt:", err)
	}
	if _, err := returnSvc.CompleteRefundAttempt(ctx, attemptID, ownerID, nil, nil, nil); err != nil {
		t.Fatal("record synthetic return payout ledger:", err)
	}
	var payoutCount int
	var payoutAmount string
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*),CAST(COALESCE(SUM(amount),0) AS CHAR) FROM refund_payouts WHERE obligation_id=?`, obligationID).Scan(&payoutCount, &payoutAmount); err != nil {
		t.Fatal("read synthetic return payout:", err)
	}
	if payoutCount != 1 || payoutAmount != "100.00" {
		t.Fatalf("synthetic return payout count=%d amount=%s, want 1 / 100.00", payoutCount, payoutAmount)
	}
	if got := invoke(server.handleWarehouseReturnInspect, warehouse, `{"received_quantity":1,"good_quantity":1,"damaged_quantity":0}`); got.Code != http.StatusOK {
		t.Fatalf("KKS return inspection status=%d body=%s", got.Code, got.Body.String())
	}
	if got := invoke(server.handleWarehouseReturnInspect, warehouse, `{"received_quantity":1,"good_quantity":1,"damaged_quantity":0}`); got.Code != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate KKS return inspection status=%d, want 422", got.Code)
	}
	if got := invoke(server.handleWarehouseReturnFinalize, admin, `{}`); got.Code != http.StatusOK {
		t.Fatalf("KKS return finalize status=%d body=%s", got.Code, got.Body.String())
	}
	if got := invoke(server.handleWarehouseReturnFinalize, admin, `{}`); got.Code != http.StatusOK {
		t.Fatalf("KKS return finalize replay status=%d body=%s", got.Code, got.Body.String())
	}
	if got := assertInt("KKS stock after return", `SELECT quantity FROM warehouse_stocks WHERE id=?`, kksStockID); got != 91 {
		t.Fatalf("KKS return quantity=%d, want 91", got)
	}
	if got := assertInt("KKS return restock movement count", `SELECT COUNT(*) FROM stock_movements WHERE reference_type='App\\Models\\ReturnItem' AND reference_id=? AND type='return_restock' AND stock_type='sub'`, returnItemID); got != 1 {
		t.Fatalf("KKS return movement count=%d, want 1", got)
	}
	if got := assertInt("Agent reservation after cancellation", `SELECT quantity_reserved FROM product_stocks WHERE agent_id=? AND product_id=?`, agentID, productID); got != agentReservedBefore {
		t.Fatalf("Agent reservation after cancellation=%d, want baseline %d", got, agentReservedBefore)
	}
	if got := assertInt("Agent Transit after cancellation", `SELECT quantity FROM warehouse_stocks WHERE id=?`, transitStockID); got != 1000 {
		t.Fatalf("Agent Transit after cancellation=%d, want 1000", got)
	}
	if got := assertInt("KKS stock remains isolated after cancellation and return", `SELECT quantity FROM warehouse_stocks WHERE id=?`, kksStockID); got != 91 {
		t.Fatalf("KKS stock changed after Agent cancellation and KKS return: %d", got)
	}
	if got := assertInt("SKS stock remains isolated", `SELECT quantity FROM warehouse_stocks WHERE id=?`, sksStockID); got != 45 {
		t.Fatalf("SKS stock changed after Agent cancellation: %d", got)
	}
}
