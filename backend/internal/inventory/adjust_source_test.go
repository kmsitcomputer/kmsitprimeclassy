package inventory_test

// AdjustStock must write the stock source the canonical sellable projection reads. A warehouse-authoritative
// target (any warehouse_stocks row) is adjusted on its `transit` row; a legacy-only target on quantity_on_hand.
// Writing legacy for a warehouse-authoritative target made the Owner's stock input invisible to the sellable
// stock — these tests pin both the visibility and the "exactly one source written" guarantee.

import (
	"context"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

func TestAdjustStockWritesTheSourceSellableReads(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	warehouseAgent := int64(950)
	legacyAgent := int64(951)
	productID := int64(1)
	agents := []int64{warehouseAgent, legacyAgent}

	cleanup := func() {
		for _, id := range agents {
			_, _ = database.ExecContext(ctx, `DELETE FROM stock_movements WHERE agent_id=?`, id)
			_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_stocks WHERE agent_id=?`, id)
			_, _ = database.ExecContext(ctx, `DELETE FROM product_stocks WHERE agent_id=?`, id)
			_, _ = database.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id)
		}
	}
	cleanup()
	t.Cleanup(cleanup)

	for _, id := range agents {
		if _, err := database.ExecContext(ctx, `INSERT INTO users (id, role_id, name, status, password, created_at, updated_at)
			SELECT ?, r.id, 'Adjust Test Agent', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='agen'`, id); err != nil {
			t.Fatalf("setup user: %v", err)
		}
	}
	// Warehouse-authoritative: a transit row of 5 plus a legacy row that must NOT move.
	if _, err := database.ExecContext(ctx, `INSERT INTO warehouse_stocks (agent_id, product_id, stock_type, sub_location_id, quantity, created_at, updated_at)
		VALUES (?, ?, 'transit', NULL, 5, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, warehouseAgent, productID); err != nil {
		t.Fatalf("setup transit: %v", err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO product_stocks (agent_id, product_id, quantity_on_hand, quantity_reserved, created_at, updated_at)
		VALUES (?, ?, 3, 0, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, warehouseAgent, productID); err != nil {
		t.Fatalf("setup legacy: %v", err)
	}

	out, err := inventory.AdjustStock(ctx, database, inventory.Actor{ID: warehouseAgent, AgentID: warehouseAgent, Role: "agen"},
		&productID, nil, 7, "owner stock input")
	if err != nil {
		t.Fatalf("adjust warehouse-authoritative: %v", err)
	}
	if got := out["quantity_on_hand"]; got != int64(12) {
		t.Fatalf("response quantity_on_hand = %v; want 12 (the transit source)", got)
	}

	sell, err := inventory.ForProduct(ctx, database, warehouseAgent, productID)
	if err != nil {
		t.Fatal(err)
	}
	if sell.Source != "warehouse" || sell.Available != 12 || sell.PhysicalStock != 12 {
		t.Fatalf("sellable = %+v; want warehouse source, available 12, physical 12", sell)
	}
	var legacy int
	if err := database.QueryRowContext(ctx, `SELECT quantity_on_hand FROM product_stocks WHERE agent_id=? AND product_id=?`,
		warehouseAgent, productID).Scan(&legacy); err != nil || legacy != 3 {
		t.Fatalf("legacy quantity_on_hand = %d, %v; want untouched 3 (one source only)", legacy, err)
	}
	var stockType string
	var qty int
	if err := database.QueryRowContext(ctx, `SELECT stock_type, quantity FROM stock_movements WHERE agent_id=? AND type='adjustment'`,
		warehouseAgent).Scan(&stockType, &qty); err != nil || stockType != "transit" || qty != 7 {
		t.Fatalf("movement = %q/%d, %v; want transit/7", stockType, qty, err)
	}

	// Negative guard applies to the warehouse source too.
	if _, err := inventory.AdjustStock(ctx, database, inventory.Actor{ID: warehouseAgent, AgentID: warehouseAgent, Role: "agen"},
		&productID, nil, -13, "too much"); err == nil {
		t.Fatal("adjusting below zero must be refused")
	}

	// Legacy-only target keeps the legacy behaviour (and is visible through the legacy sellable source).
	if _, err := inventory.AdjustStock(ctx, database, inventory.Actor{ID: legacyAgent, AgentID: legacyAgent, Role: "agen"},
		&productID, nil, 4, "legacy input"); err != nil {
		t.Fatalf("adjust legacy-only: %v", err)
	}
	sell, err = inventory.ForProduct(ctx, database, legacyAgent, productID)
	if err != nil {
		t.Fatal(err)
	}
	if sell.Source != "legacy" || sell.Available != 4 {
		t.Fatalf("legacy sellable = %+v; want legacy source, available 4", sell)
	}
	var wh int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM warehouse_stocks WHERE agent_id=?`, legacyAgent).Scan(&wh); err != nil || wh != 0 {
		t.Fatalf("legacy-only adjust created %d warehouse rows, %v; want 0", wh, err)
	}
}
