package inventory_test

// Final-completion: checkout (reservation) racing the corrective writes — stock opname (physical + Factory Plan
// reconciliation) and Transit transfers. Real MariaDB, independent transactions released together; the verdict is
// the database state, never an HTTP response.
//
// Fixture (reserve_test.go header): product 2 = transit 12 + factory_plan 4, plan enabled → available 16.

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

func planOpnameReady(t *testing.T, d *dbHandle, counted int64) int64 {
	t.Helper()
	ctx := context.Background()
	row, err := inventory.CreateOpname(ctx, d.db, gudangActor(), "plan_reconciliation",
		strPtr("factory_plan"), nil, []inventory.OpnameItemInput{{ProductID: int64Ptr(2)}}, strPtr("race"))
	if err != nil {
		t.Fatalf("create plan opname: %v", err)
	}
	id := row["id"].(int64)
	items := row["items"].([]map[string]any)
	if _, err := inventory.CountOpname(ctx, d.db, gudangActor(), id,
		[]inventory.CountInput{{ItemID: items[0]["id"].(int64), CountedQuantity: counted}}); err != nil {
		t.Fatalf("count: %v", err)
	}
	if _, err := inventory.SubmitOpname(ctx, d.db, gudangActor(), id); err != nil {
		t.Fatalf("submit: %v", err)
	}
	return id
}

// A Factory-Plan reconciliation that lowers plan 4→0 must never commit together with a reservation of 14 (base
// would be 12 < 14). Exactly one of the two may win; the loser sees the winner's committed state.
func TestCheckoutVsPlanOpnameNeverOvercommits(t *testing.T) {
	d := &dbHandle{openTestDB(t)}
	ctx := context.Background()

	for i := 0; i < 40; i++ {
		resetTransfers(t, d.db)
		resetOpnames(t, d)
		resetReservations(t, d.db)
		id := planOpnameReady(t, d, 0)

		var opErr error
		errs := raceTx(t, d.db,
			func(ctx context.Context, tx *sql.Tx) error {
				return inventory.ReserveForProduct(ctx, tx, 10, 2, 14, orderRef(), "P2")
			},
			func(ctx context.Context, tx *sql.Tx) error {
				_ = tx.Rollback() // ApproveOpname owns its own transaction
				_, opErr = inventory.ApproveOpname(ctx, d.db, adminActor(), id)
				return opErr
			},
		)
		_ = errs
		reserved := reservedProduct(t, d.db, 2)
		plan := transferQuantity(t, d.db, inventory.ProductTarget(2), "factory_plan")
		transit := transferQuantity(t, d.db, inventory.ProductTarget(2), "transit")
		if int64(reserved) > transit+plan {
			t.Fatalf("iteration %d: OVERCOMMITTED reserved=%d > transit %d + plan %d (reserve err=%v, opname err=%v)",
				i, reserved, transit, plan, errs[0], opErr)
		}
		// ledger agrees with the counters
		if got := movementCount(t, d.db, "reserve"); (got == 1) != (reserved == 14) {
			t.Fatalf("iteration %d: reserve movements=%d but reserved=%d", i, got, reserved)
		}
	}
	resetOpnames(t, d)
	resetReservations(t, d.db)
	_ = ctx
}

// Deterministic lock-order proof for the physical path: a reservation that arrives while an opname approval holds
// the Transit row must WAIT, and afterwards decide on the committed (lower) quantity.
func TestReserveWaitsForOpnameThenSeesNewQuantity(t *testing.T) {
	d := &dbHandle{openTestDB(t)}
	ctx := context.Background()
	resetTransfers(t, d.db)
	resetOpnames(t, d)
	resetReservations(t, d.db)
	defer resetOpnames(t, d)
	defer resetReservations(t, d.db)

	// Open transaction holding the Transit row exactly as ApproveOpname does.
	holder, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.ExecContext(ctx, `SELECT id FROM warehouse_stocks WHERE id = 2 FOR UPDATE`); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		tx, err := d.db.BeginTx(ctx, nil)
		if err != nil {
			done <- err
			return
		}
		err = inventory.ReserveForProduct(ctx, tx, 10, 2, 14, orderRef(), "P2")
		if err != nil {
			_ = tx.Rollback()
			done <- err
			return
		}
		done <- tx.Commit()
	}()

	time.Sleep(400 * time.Millisecond) // observation window only; the assertion is the blocked state
	select {
	case err := <-done:
		_ = holder.Rollback()
		t.Fatalf("reservation must block on the held Transit row, returned %v", err)
	default:
	}
	// Lower transit 12→2 (opname outcome) and commit; the reservation then must fail on 6 available.
	if _, err := holder.ExecContext(ctx, `UPDATE warehouse_stocks SET quantity = 2 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if err := holder.Commit(); err != nil {
		t.Fatal(err)
	}
	err = <-done
	if _, ok := err.(*inventory.InsufficientStockError); !ok {
		t.Fatalf("reservation must see the committed quantity and fail with InsufficientStock, got %v", err)
	}
	if got := reservedProduct(t, d.db, 2); got != 0 {
		t.Fatalf("reserved = %d, want 0", got)
	}
}

// Checkout racing a Transit→Sub transfer approval on the same target: whichever wins, the committed state may
// never hold more reserved units than the Agent still owns in Transit (+Factory Plan).
func TestCheckoutVsTransitToSubTransferNeverOvercommits(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	target := inventory.ProductTarget(2) // transit 12, plan 4 (enabled) → base 16
	for i := 0; i < 30; i++ {
		resetTransfers(t, d)
		resetReservations(t, d)
		id := createTransfer(t, d, "transit", "sub", int64Ptr(4), target, 10)

		var trErr error
		errs := raceTx(t, d,
			func(ctx context.Context, tx *sql.Tx) error {
				return inventory.ReserveForProduct(ctx, tx, 10, 2, 10, orderRef(), "P2")
			},
			func(ctx context.Context, tx *sql.Tx) error {
				_ = tx.Rollback()
				_, trErr = inventory.ApproveTransfer(ctx, d, adminActor(), id)
				return trErr
			},
		)
		reserved := int64(reservedProduct(t, d, 2))
		transit := transferQuantity(t, d, target, "transit")
		plan := transferQuantity(t, d, target, "factory_plan")
		if reserved > transit+plan {
			t.Fatalf("iteration %d: OVERCOMMITTED reserved=%d > transit %d + plan %d (reserve=%v transfer=%v)",
				i, reserved, transit, plan, errs[0], trErr)
		}
		if got := movementCount(t, d, "reserve"); (got == 1) != (reserved == 10) {
			t.Fatalf("iteration %d: reserve movements=%d reserved=%d", i, got, reserved)
		}
	}
	resetTransfers(t, d)
	resetReservations(t, d)
	_ = ctx
}

// Checkout racing a legacy stock adjustment: both take the commitment row first, so they serialise; the result is
// always one of the two serial orders, on-hand never negative, ledger == counters.
func TestCheckoutVsLegacyAdjustSerialises(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	pid := int64(3) // legacy-only: on hand 25, reserved 3
	actor := inventory.Actor{ID: 10, AgentID: 10, Role: "agen"}
	for i := 0; i < 30; i++ {
		resetReservations(t, d)
		_, _ = d.ExecContext(ctx, `UPDATE product_stocks SET quantity_on_hand = 25 WHERE agent_id = 10 AND product_id = 3`)
		_, _ = d.ExecContext(ctx, `DELETE FROM stock_movements WHERE type='adjustment'`)

		var adjErr error
		errs := raceTx(t, d,
			func(ctx context.Context, tx *sql.Tx) error {
				return inventory.ReserveForProduct(ctx, tx, 10, 3, 20, orderRef(), "P3")
			},
			func(ctx context.Context, tx *sql.Tx) error {
				_ = tx.Rollback()
				_, adjErr = inventory.AdjustStock(ctx, d, actor, &pid, nil, -10, "race")
				return adjErr
			},
		)
		var onHand, reserved int
		_ = d.QueryRow(`SELECT quantity_on_hand, quantity_reserved FROM product_stocks WHERE agent_id=10 AND product_id=3`).Scan(&onHand, &reserved)
		if adjErr != nil {
			t.Fatalf("iteration %d: adjust failed unexpectedly: %v", i, adjErr)
		}
		if onHand != 15 {
			t.Fatalf("iteration %d: on hand %d, want 15 (lost update?)", i, onHand)
		}
		reservedOK := errs[0] == nil
		if reservedOK != (reserved == 23) {
			t.Fatalf("iteration %d: reserve ok=%v but reserved=%d", i, reservedOK, reserved)
		}
		if got := movementCount(t, d, "adjustment"); got != 1 {
			t.Fatalf("iteration %d: adjustment movements %d, want 1", i, got)
		}
	}
	resetReservations(t, d)
	_, _ = d.ExecContext(ctx, `UPDATE product_stocks SET quantity_on_hand = 25 WHERE agent_id = 10 AND product_id = 3`)
	_, _ = d.ExecContext(ctx, `DELETE FROM stock_movements WHERE type='adjustment'`)
}

// Two adjustments racing on the same legacy target can never push on-hand below zero or lose an update.
func TestTwoLegacyAdjustmentsNeverGoNegative(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	pid := int64(3)
	actor := inventory.Actor{ID: 10, AgentID: 10, Role: "agen"}
	for i := 0; i < 20; i++ {
		_, _ = d.ExecContext(ctx, `UPDATE product_stocks SET quantity_on_hand = 25 WHERE agent_id = 10 AND product_id = 3`)
		_, _ = d.ExecContext(ctx, `DELETE FROM stock_movements WHERE type='adjustment'`)
		adj := func(delta int64) func(context.Context, *sql.Tx) error {
			return func(ctx context.Context, tx *sql.Tx) error {
				_ = tx.Rollback()
				_, err := inventory.AdjustStock(ctx, d, actor, &pid, nil, delta, "race")
				return err
			}
		}
		// the Rollback()'d tx makes raceTx report ErrTxDone for success; count real outcomes from the DB instead.
		_ = raceTx(t, d, adj(-20), adj(-20))
		var onHand int
		_ = d.QueryRow(`SELECT quantity_on_hand FROM product_stocks WHERE agent_id=10 AND product_id=3`).Scan(&onHand)
		moves := movementCount(t, d, "adjustment")
		if onHand != 5 || moves != 1 {
			t.Fatalf("iteration %d: on hand %d (want 5), adjustment movements %d (want 1)", i, onHand, moves)
		}
	}
	_, _ = d.ExecContext(ctx, `UPDATE product_stocks SET quantity_on_hand = 25 WHERE agent_id = 10 AND product_id = 3`)
	_, _ = d.ExecContext(ctx, `DELETE FROM stock_movements WHERE type='adjustment'`)
}
