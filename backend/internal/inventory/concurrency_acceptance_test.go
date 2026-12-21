package inventory_test

// Final-completion concurrency acceptance (real MariaDB, independent transactions released together).
//
// Covers what concurrency_test.go / reserve_test.go do not: the VARIATION target, the Sub Location target, a Sub
// consume racing a Sub release (cancellation), and a Sub consume replayed concurrently. Results are asserted on
// the database rows, not on HTTP responses.

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

func raceTx(t *testing.T, d *db.DB, fns ...func(ctx context.Context, tx *sql.Tx) error) []error {
	t.Helper()
	ctx := context.Background()
	res := make([]error, len(fns))
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, fn := range fns {
		wg.Add(1)
		go func(i int, fn func(ctx context.Context, tx *sql.Tx) error) {
			defer wg.Done()
			<-start
			tx, err := d.BeginTx(ctx, nil)
			if err != nil {
				res[i] = err
				return
			}
			if err := fn(ctx, tx); err != nil {
				_ = tx.Rollback()
				res[i] = err
				return
			}
			res[i] = tx.Commit()
		}(i, fn)
	}
	close(start)
	wg.Wait()
	return res
}

func countOK(errs []error) int {
	n := 0
	for _, e := range errs {
		if e == nil {
			n++
		}
	}
	return n
}

// Variation 2 has 9 available (see reserve_test.go header).
func TestTwoConnectionsVariationCapacity(t *testing.T) {
	d := openTestDB(t)
	reserve := func(qty int) func(context.Context, *sql.Tx) error {
		return func(ctx context.Context, tx *sql.Tx) error {
			return inventory.ReserveForVariation(ctx, tx, 10, 2, qty, orderRef(), "Var")
		}
	}

	resetReservations(t, d)
	if got := countOK(raceTx(t, d, reserve(5), reserve(5))); got != 1 {
		t.Fatalf("5+5 of 9: exactly one may succeed, got %d", got)
	}
	if got := reservedVariation(t, d, 2); got != 5 {
		t.Fatalf("reserved = %d, want 5 (a lost update would show 10)", got)
	}
	if got := movementCount(t, d, "reserve"); got != 1 {
		t.Fatalf("reserve movements = %d, want 1", got)
	}

	resetReservations(t, d)
	if got := countOK(raceTx(t, d, reserve(5), reserve(4))); got != 2 {
		t.Fatalf("5+4 of 9 must both succeed, got %d", got)
	}
	if got := reservedVariation(t, d, 2); got != 9 {
		t.Fatalf("reserved = %d, want 9", got)
	}
	resetReservations(t, d)
}

type subFixture struct {
	agentID, locationID int64
	orderID             int64
	items               []int64
}

func newSubFixture(t *testing.T, d *db.DB, agentID int64, stock int, itemQtys ...int) *subFixture {
	t.Helper()
	ctx := context.Background()
	subUser := agentID + 1
	cleanup := func() {
		_, _ = d.ExecContext(ctx, `DELETE FROM stock_movements WHERE agent_id=? AND stock_type='sub'`, agentID)
		_, _ = d.ExecContext(ctx, `DELETE FROM sub_stock_reservations WHERE agent_id=?`, agentID)
		_, _ = d.ExecContext(ctx, `DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE agent_id=?)`, agentID)
		_, _ = d.ExecContext(ctx, `DELETE FROM orders WHERE agent_id=?`, agentID)
		_, _ = d.ExecContext(ctx, `DELETE FROM warehouse_stocks WHERE agent_id=?`, agentID)
		_, _ = d.ExecContext(ctx, `DELETE FROM warehouse_sub_locations WHERE agent_id=?`, agentID)
		_, _ = d.ExecContext(ctx, `DELETE FROM users WHERE id IN (?,?)`, agentID, subUser)
	}
	cleanup()
	t.Cleanup(func() { cleanup() })
	for _, step := range []struct {
		stmt string
		args []any
	}{
		{`INSERT INTO users (id, role_id, name, status, password, created_at, updated_at)
		  SELECT ?, r.id, 'Race Agent', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='agen'`, []any{agentID}},
		{`INSERT INTO users (id, role_id, agent_id, name, status, password, created_at, updated_at)
		  SELECT ?, r.id, ?, 'Race Sub', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug='sales-kurir-sub'`, []any{subUser, agentID}},
		{`INSERT INTO warehouse_sub_locations (id, agent_id, owner_user_id, code, name, address, is_active, created_by, created_at, updated_at)
		  VALUES (?, ?, ?, CONCAT('RACE-', ?), 'Race Sub', 'Jl', 1, ?, NOW(), NOW())`, []any{agentID, agentID, subUser, agentID, agentID}},
		{`INSERT INTO warehouse_stocks (agent_id, product_id, stock_type, sub_location_id, quantity, created_at, updated_at)
		  VALUES (?, 1, 'sub', ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, []any{agentID, agentID, stock}},
		{`INSERT INTO orders (order_no, agent_id, subtotal_amount, total_amount, recipient_name_snapshot,
		  recipient_phone_snapshot, address_snapshot, created_at, updated_at)
		  VALUES (CONCAT('RACE-', ?), ?, 1000, 1000, 'R', '0800', 'Jl', NOW(), NOW())`, []any{agentID, agentID}},
	} {
		if _, err := d.ExecContext(ctx, step.stmt, step.args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	f := &subFixture{agentID: agentID, locationID: agentID}
	if err := d.QueryRowContext(ctx, `SELECT id FROM orders WHERE agent_id=?`, agentID).Scan(&f.orderID); err != nil {
		t.Fatal(err)
	}
	for _, q := range itemQtys {
		res, err := d.ExecContext(ctx, `INSERT INTO order_items (order_id, product_id, product_name_snapshot,
			unit_price_snapshot, subtotal_snapshot, original_quantity, fulfilled_quantity, stock_source, sub_location_id,
			created_at, updated_at) VALUES (?, 1, 'P', 100, ?, ?, ?, 'sub', ?, NOW(), NOW())`,
			f.orderID, q*100, q, q, agentID)
		if err != nil {
			t.Fatalf("item: %v", err)
		}
		id, _ := res.LastInsertId()
		f.items = append(f.items, id)
	}
	return f
}

func (f *subFixture) reserve(item int64, qty int) func(context.Context, *sql.Tx) error {
	pid := int64(1)
	return func(ctx context.Context, tx *sql.Tx) error {
		return inventory.ReserveSubStock(ctx, tx, inventory.SubReservationInput{
			AgentID: f.agentID, SubLocationID: f.locationID, OrderItemID: item, ProductID: &pid, Quantity: qty, ItemName: "P"})
	}
}

func (f *subFixture) activeReserved(t *testing.T, d *db.DB) int {
	t.Helper()
	var n int
	if err := d.QueryRow(`SELECT COALESCE(SUM(quantity),0) FROM sub_stock_reservations WHERE agent_id=? AND status='active'`, f.agentID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *subFixture) physical(t *testing.T, d *db.DB) int {
	t.Helper()
	var n int
	if err := d.QueryRow(`SELECT quantity FROM warehouse_stocks WHERE agent_id=? AND stock_type='sub'`, f.agentID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTwoConnectionsSameSubLocationCapacity(t *testing.T) {
	d := openTestDB(t)
	f := newSubFixture(t, d, 774210, 10, 6, 6)
	errs := raceTx(t, d, f.reserve(f.items[0], 6), f.reserve(f.items[1], 6))
	if got := countOK(errs); got != 1 {
		t.Fatalf("6+6 of 10 Sub units: exactly one may succeed, got %d (%v)", got, errs)
	}
	var ise *inventory.InsufficientStockError
	for _, e := range errs {
		if e != nil && !errors.As(e, &ise) {
			t.Fatalf("loser must fail with InsufficientStockError, got %v", e)
		}
	}
	if got := f.activeReserved(t, d); got != 6 {
		t.Fatalf("active reserved = %d, want 6", got)
	}

	g := newSubFixture(t, d, 774212, 10, 5, 5)
	if got := countOK(raceTx(t, d, g.reserve(g.items[0], 5), g.reserve(g.items[1], 5))); got != 2 {
		t.Fatalf("5+5 of 10 must both succeed, got %d", got)
	}
	if got := g.activeReserved(t, d); got != 10 {
		t.Fatalf("active reserved = %d, want 10", got)
	}

	// The same order item reserved twice concurrently must produce ONE reservation (idempotent per item).
	h := newSubFixture(t, d, 774214, 10, 4)
	raceTx(t, d, h.reserve(h.items[0], 4), h.reserve(h.items[0], 4))
	var rows int
	if err := d.QueryRow(`SELECT COUNT(*) FROM sub_stock_reservations WHERE order_item_id=?`, h.items[0]).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("reservation rows for one item = %d, %v; want 1", rows, err)
	}
	if got := h.activeReserved(t, d); got != 4 {
		t.Fatalf("active reserved = %d, want 4 (double reservation would show 8)", got)
	}
}

func TestConcurrentSubConsumeDebitsOnce(t *testing.T) {
	d := openTestDB(t)
	f := newSubFixture(t, d, 774220, 10, 5)
	ctx := context.Background()
	tx, _ := d.BeginTx(ctx, nil)
	if err := f.reserve(f.items[0], 5)(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	consume := func(ctx context.Context, tx *sql.Tx) error {
		_, err := inventory.ConsumeSubReservation(ctx, tx, f.items[0], f.agentID)
		return err
	}
	errs := raceTx(t, d, consume, consume, consume)
	if got := countOK(errs); got != 3 {
		t.Fatalf("every retry must return cleanly (idempotent), got errors %v", errs)
	}
	if got := f.physical(t, d); got != 5 {
		t.Fatalf("physical = %d, want 5 (debited exactly once)", got)
	}
	var moves int
	if err := d.QueryRow(`SELECT COUNT(*) FROM stock_movements WHERE agent_id=? AND stock_type='sub'`, f.agentID).Scan(&moves); err != nil || moves != 1 {
		t.Fatalf("movements = %d, %v; want 1", moves, err)
	}
}

// Fulfilment (consume) racing a cancellation (release): exactly one outcome, and stock matches it.
func TestSubConsumeVersusReleaseIsExclusive(t *testing.T) {
	d := openTestDB(t)
	for i := 0; i < 5; i++ {
		f := newSubFixture(t, d, int64(774230+2*i), 10, 5)
		ctx := context.Background()
		tx, _ := d.BeginTx(ctx, nil)
		if err := f.reserve(f.items[0], 5)(ctx, tx); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		consume := func(ctx context.Context, tx *sql.Tx) error {
			_, err := inventory.ConsumeSubReservation(ctx, tx, f.items[0], f.agentID)
			return err
		}
		release := func(ctx context.Context, tx *sql.Tx) error {
			return inventory.ReleaseSubStock(ctx, tx, f.items[0], nil, "race cancel")
		}
		raceTx(t, d, consume, release)

		var status string
		if err := d.QueryRow(`SELECT status FROM sub_stock_reservations WHERE order_item_id=?`, f.items[0]).Scan(&status); err != nil {
			t.Fatal(err)
		}
		phys := f.physical(t, d)
		switch status {
		case "consumed":
			if phys != 5 {
				t.Fatalf("iter %d: consumed but physical=%d, want 5", i, phys)
			}
		case "released":
			if phys != 10 {
				t.Fatalf("iter %d: released but physical=%d, want 10 (no debit)", i, phys)
			}
			var moves int
			_ = d.QueryRow(`SELECT COUNT(*) FROM stock_movements WHERE agent_id=? AND stock_type='sub'`, f.agentID).Scan(&moves)
			if moves != 0 {
				t.Fatalf("iter %d: released but %d movements written", i, moves)
			}
		default:
			t.Fatalf("iter %d: unexpected status %q", i, status)
		}
	}
}
