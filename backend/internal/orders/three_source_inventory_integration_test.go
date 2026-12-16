package orders

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/dispatch"
	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

// TestThreeSourceInventoryReservationAndDispatchIsolation exercises one synthetic
// 1000/100/50 inventory setup against the real test database and the canonical
// reservation/dispatch services. The fixture is removed and the seeded Agent
// commitment is restored even when an assertion fails.
func TestThreeSourceInventoryReservationAndDispatchIsolation(t *testing.T) {
	database := openDisposableOrdersDB(t)
	t.Cleanup(func() { _ = database.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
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
	var orderIDs, itemIDs, shipmentIDs []int64

	// This database is explicitly isolated and synthetic. Restore every row written
	// by this test; never reset or reseed the shared test schema here.
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanCancel()
		if len(orderIDs) > 0 {
			for _, id := range orderIDs {
				_, _ = database.ExecContext(cleanCtx, `DELETE FROM activity_logs WHERE subject_id=? OR (event='shipment.status_changed' AND JSON_EXTRACT(properties,'$.order_id')=?)`, id, id)
				_, _ = database.ExecContext(cleanCtx, `DELETE FROM stock_movements WHERE reference_type='order' AND reference_id=?`, id)
				_, _ = database.ExecContext(cleanCtx, `DELETE FROM stock_requests WHERE order_id=?`, id)
			}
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
			(SELECT COUNT(*) FROM orders WHERE order_no LIKE ?)`, kksEmail, kksID, orderPrefix+"%").Scan(&left); err != nil {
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
	if got := assertInt("Agent reservation after cancellation", `SELECT quantity_reserved FROM product_stocks WHERE agent_id=? AND product_id=?`, agentID, productID); got != agentReservedBefore {
		t.Fatalf("Agent reservation after cancellation=%d, want baseline %d", got, agentReservedBefore)
	}
	if got := assertInt("Agent Transit after cancellation", `SELECT quantity FROM warehouse_stocks WHERE id=?`, transitStockID); got != 1000 {
		t.Fatalf("Agent Transit after cancellation=%d, want 1000", got)
	}
	if got := assertInt("KKS stock remains isolated", `SELECT quantity FROM warehouse_stocks WHERE id=?`, kksStockID); got != 90 {
		t.Fatalf("KKS stock changed after Agent cancellation: %d", got)
	}
	if got := assertInt("SKS stock remains isolated", `SELECT quantity FROM warehouse_stocks WHERE id=?`, sksStockID); got != 45 {
		t.Fatalf("SKS stock changed after Agent cancellation: %d", got)
	}
}
