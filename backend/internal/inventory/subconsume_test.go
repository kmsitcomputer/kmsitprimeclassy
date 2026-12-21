package inventory_test

// ConsumeSubReservation regression: the physical debit comes from the ACTIVE RESERVATION quantity (not the
// order item's original quantity), is written with a stock_movements row in the same transaction, and a replay
// can never debit twice.

import (
	"context"
	"errors"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

func TestConsumeSubReservationUsesReservationQuantityAndIsIdempotent(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	agentID := int64(940)
	subUserID := agentID + 1
	var orderID, itemID, missingItemID int64

	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM stock_movements WHERE agent_id=? AND stock_type='sub'`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM sub_stock_reservations WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE agent_id=?)`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_stocks WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_sub_locations WHERE agent_id=?`, agentID)
		_, _ = database.ExecContext(ctx, `DELETE FROM users WHERE id IN (?,?)`, agentID, subUserID)
	}
	cleanup()
	t.Cleanup(cleanup)

	for _, step := range []struct {
		stmt string
		args []any
	}{
		{`INSERT INTO users (id, role_id, name, status, password, created_at, updated_at)
		  SELECT ?, r.id, 'Consume Test Agent', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='agen'`, []any{agentID}},
		{`INSERT INTO users (id, role_id, agent_id, name, status, password, created_at, updated_at)
		  SELECT ?, r.id, ?, 'Consume Test Sub', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='sales-kurir-sub'`, []any{subUserID, agentID}},
		{`INSERT INTO warehouse_sub_locations (id, agent_id, owner_user_id, code, name, address, is_active, created_by, created_at, updated_at)
		  VALUES (?, ?, ?, 'SUB-CONSUME', 'Consume Sub', 'Jl. Consume', 1, ?, NOW(), NOW())`, []any{agentID, agentID, subUserID, agentID}},
		{`INSERT INTO warehouse_stocks (agent_id, product_id, stock_type, sub_location_id, quantity, created_at, updated_at)
		  VALUES (?, 1, 'sub', ?, 10, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, []any{agentID, agentID}},
		{`INSERT INTO orders (order_no, agent_id, subtotal_amount, total_amount, recipient_name_snapshot,
		  recipient_phone_snapshot, address_snapshot, created_at, updated_at)
		  VALUES ('CONSUME-940', ?, 1000, 1000, 'R', '0800', 'Jl', NOW(), NOW())`, []any{agentID}},
	} {
		if _, err := database.ExecContext(ctx, step.stmt, step.args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	if err := database.QueryRowContext(ctx, `SELECT id FROM orders WHERE order_no='CONSUME-940'`).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	insertItem := func(qty int) int64 {
		res, err := database.ExecContext(ctx, `INSERT INTO order_items (order_id, product_id, product_name_snapshot,
			unit_price_snapshot, subtotal_snapshot, original_quantity, fulfilled_quantity, stock_source, sub_location_id,
			created_at, updated_at) VALUES (?, 1, 'P', 100, ?, ?, ?, 'sub', ?, NOW(), NOW())`,
			orderID, qty*100, qty, qty, agentID)
		if err != nil {
			t.Fatalf("insert item: %v", err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	itemID = insertItem(5)
	missingItemID = insertItem(2)

	// Reserve 5, then the line is reduced by 2 → the reservation (3), not original_quantity (5), is what ships.
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	pid := int64(1)
	if err := inventory.ReserveSubStock(ctx, tx, inventory.SubReservationInput{
		AgentID: agentID, SubLocationID: agentID, OrderItemID: itemID, ProductID: &pid, Quantity: 5, ItemName: "P"}); err != nil {
		_ = tx.Rollback()
		t.Fatalf("reserve: %v", err)
	}
	if err := inventory.ReduceSubReservation(ctx, tx, itemID, 2, nil, "qty change"); err != nil {
		_ = tx.Rollback()
		t.Fatalf("reduce: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	consume := func(id int64) (int, error) {
		tx, err := database.BeginTx(ctx, nil)
		if err != nil {
			return 0, err
		}
		n, err := inventory.ConsumeSubReservation(ctx, tx, id, agentID)
		if err != nil {
			_ = tx.Rollback()
			return 0, err
		}
		return n, tx.Commit()
	}
	physical := func() int {
		var q int
		if err := database.QueryRowContext(ctx, `SELECT quantity FROM warehouse_stocks WHERE agent_id=? AND stock_type='sub'`, agentID).Scan(&q); err != nil {
			t.Fatal(err)
		}
		return q
	}

	n, err := consume(itemID)
	if err != nil || n != 3 {
		t.Fatalf("consume = %d, %v; want 3 (reservation quantity), nil", n, err)
	}
	if got := physical(); got != 7 {
		t.Fatalf("physical = %d; want 7 (10 - 3)", got)
	}
	var status string
	if err := database.QueryRowContext(ctx, `SELECT status FROM sub_stock_reservations WHERE order_item_id=?`, itemID).Scan(&status); err != nil || status != "consumed" {
		t.Fatalf("reservation status = %q, %v; want consumed", status, err)
	}
	var movements, movedQty int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(quantity),0) FROM stock_movements
		WHERE agent_id=? AND stock_type='sub' AND sub_location_id=? AND reference_id=?`, agentID, agentID, orderID).
		Scan(&movements, &movedQty); err != nil || movements != 1 || movedQty != -3 {
		t.Fatalf("movements = %d qty %d, %v; want exactly one movement of -3", movements, movedQty, err)
	}

	// Replay must not debit again and must not write another movement.
	if n, err := consume(itemID); err != nil || n != 0 {
		t.Fatalf("replay consume = %d, %v; want 0, nil", n, err)
	}
	if got := physical(); got != 7 {
		t.Fatalf("physical after replay = %d; want 7", got)
	}
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM stock_movements WHERE agent_id=? AND stock_type='sub'`, agentID).Scan(&movements); err != nil || movements != 1 {
		t.Fatalf("movements after replay = %d, %v; want 1", movements, err)
	}

	// An item with no reservation is refused (never guessed from original_quantity) and stock is untouched.
	_, err = consume(missingItemID)
	var se *inventory.SubStockError
	if !errors.As(err, &se) {
		t.Fatalf("consume without reservation err = %v; want *SubStockError", err)
	}
	if got := physical(); got != 7 {
		t.Fatalf("physical after refused consume = %d; want 7", got)
	}
}
