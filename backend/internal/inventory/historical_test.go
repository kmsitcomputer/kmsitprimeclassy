package inventory

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

func TestHistoricalLifecycleQuantity(t *testing.T) {
	for _, tc := range []struct {
		name string
		note string
		want int
		ok   bool
	}{
		{name: "recorded quantity", note: "odl36_qty=4;proposal=18", want: 4, ok: true},
		{name: "other field order", note: "proposal=18;odl36_qty=2", want: 2, ok: true},
		{name: "missing", note: "proposal=18", ok: false},
		{name: "zero", note: "odl36_qty=0", ok: false},
		{name: "malformed", note: "odl36_qty=two", ok: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := historicalLifecycleQuantity(tc.note)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("historicalLifecycleQuantity(%q) = (%d, %t), want (%d, %t)",
					tc.note, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestRemainingHistoricalDeduction(t *testing.T) {
	for _, tc := range []struct {
		name      string
		deducted  int
		closed    int
		want      int
		wantError bool
	}{
		{name: "unadmitted", deducted: 5, want: 5},
		{name: "partially admitted and restored", deducted: 5, closed: 3, want: 2},
		{name: "fully closed", deducted: 5, closed: 5},
		{name: "over closed fails", deducted: 4, closed: 5, wantError: true},
		{name: "negative fails", deducted: -1, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := remainingHistoricalDeduction(tc.deducted, tc.closed)
			if (err != nil) != tc.wantError || got != tc.want {
				t.Fatalf("remainingHistoricalDeduction(%d, %d) = (%d, %v), want (%d, error=%t)",
					tc.deducted, tc.closed, got, err, tc.want, tc.wantError)
			}
		})
	}
}

func TestSettlementDebitsKeepReservationLifecycleBalanced(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		accepted, historical         int
		wantTransit, wantReservation int
	}{
		{name: "ordinary fulfillment", accepted: 5, wantTransit: 5, wantReservation: 5},
		{name: "historically deducted fulfillment", accepted: 5, historical: 5},
		{name: "mixed fulfillment", accepted: 7, historical: 3, wantTransit: 4, wantReservation: 4},
		{name: "coverage capped at accepted", accepted: 2, historical: 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transit, reservation := settlementDebits(tc.accepted, tc.historical)
			if transit != tc.wantTransit || reservation != tc.wantReservation {
				t.Fatalf("settlementDebits(%d, %d) = (%d, %d), want (%d, %d)",
					tc.accepted, tc.historical, transit, reservation, tc.wantTransit, tc.wantReservation)
			}
		})
	}
}

func TestHistoricalDeductionLedgerAndRestoreAreTransactional(t *testing.T) {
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
	defer database.Close()
	ctx := context.Background()
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	const agentID, actorID, productID int64 = 10, 10, 3
	itemID := time.Now().UnixNano()
	note := "ODL36 synthetic regression fixture"
	if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements
		(agent_id, product_id, product_variation_id, type, quantity, stock_type, reference_type,
		 reference_id, note, created_by, created_at)
		VALUES (?, ?, NULL, 'adjustment', -5, 'legacy', ?, ?, ?, ?, UTC_TIMESTAMP())`,
		agentID, productID, HistoricalDeductionRef, itemID, note, actorID); err != nil {
		t.Fatalf("insert synthetic historical deduction: %v", err)
	}
	target := ProductTarget(productID)
	remaining, source, err := HistoricalDeductionRemaining(ctx, tx, agentID, itemID, target)
	if err != nil || remaining != 5 || source != "legacy" {
		t.Fatalf("initial historical coverage = (%d, %q, %v), want (5, legacy, nil)", remaining, source, err)
	}
	if got, _, err := HistoricalDeductionRemaining(ctx, tx, agentID+1, itemID, target); err != nil || got != 0 {
		t.Fatalf("marker crossed Agent scope: (%d, %v)", got, err)
	}
	if got, _, err := HistoricalDeductionRemaining(ctx, tx, agentID, itemID, ProductTarget(productID+1)); err != nil || got != 0 {
		t.Fatalf("marker crossed target scope: (%d, %v)", got, err)
	}
	if err := RecordHistoricalLifecycle(ctx, tx, actorID, agentID, itemID, target.ProductID, target.VariationID,
		source, HistoricalConsumedRef, 2, "proposal=fixture"); err != nil {
		t.Fatalf("record consumed history: %v", err)
	}
	remaining, _, err = HistoricalDeductionRemaining(ctx, tx, agentID, itemID, target)
	if err != nil || remaining != 3 {
		t.Fatalf("post-receipt outstanding coverage = (%d, %v), want (3, nil)", remaining, err)
	}
	if restored, err := RestoreHistoricalDeduction(ctx, tx, actorID, agentID, itemID,
		target.ProductID, target.VariationID, 1, "synthetic cancellation"); err != nil || restored != 1 {
		t.Fatalf("restore historical unit = (%d, %v), want (1, nil)", restored, err)
	}
	remaining, _, err = HistoricalDeductionRemaining(ctx, tx, agentID, itemID, target)
	if err != nil || remaining != 2 {
		t.Fatalf("post-restoration outstanding coverage = (%d, %v), want (2, nil)", remaining, err)
	}
	var restoredOnHand int
	if err := tx.QueryRowContext(ctx, `SELECT quantity_on_hand FROM product_stocks WHERE agent_id=? AND product_id=?`,
		agentID, productID).Scan(&restoredOnHand); err != nil {
		t.Fatal(err)
	}
	if restoredOnHand < 26 {
		t.Fatalf("legacy on-hand was not restored in the transaction: %d", restoredOnHand)
	}
}

func TestHistoricalRestoreIsPartialAndDoesNotRepeat(t *testing.T) {
	database := openTestingDatabase(t)
	defer database.Close()
	ctx := context.Background()
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	const agentID, actorID, productID int64 = 10, 10, 3
	itemID := time.Now().UnixNano()
	if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements
		(agent_id, product_id, product_variation_id, type, quantity, stock_type, reference_type,
		 reference_id, note, created_by, created_at)
		VALUES (?, ?, NULL, 'adjustment', -4, 'legacy', ?, ?, 'partial restore fixture', ?, UTC_TIMESTAMP())`,
		agentID, productID, HistoricalDeductionRef, itemID, actorID); err != nil {
		t.Fatalf("insert deduction: %v", err)
	}
	var before int
	if err := tx.QueryRowContext(ctx, `SELECT quantity_on_hand FROM product_stocks WHERE agent_id=? AND product_id=?`,
		agentID, productID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	target := ProductTarget(productID)
	restored, err := RestoreHistoricalDeduction(ctx, tx, actorID, agentID, itemID, target.ProductID, target.VariationID, 1, "partial")
	if err != nil || restored != 1 {
		t.Fatalf("partial restore = (%d, %v), want (1, nil)", restored, err)
	}
	restored, err = RestoreHistoricalDeduction(ctx, tx, actorID, agentID, itemID, target.ProductID, target.VariationID, 10, "remainder")
	if err != nil || restored != 3 {
		t.Fatalf("capped restore = (%d, %v), want (3, nil)", restored, err)
	}
	restored, err = RestoreHistoricalDeduction(ctx, tx, actorID, agentID, itemID, target.ProductID, target.VariationID, 1, "repeat")
	if err != nil || restored != 0 {
		t.Fatalf("repeated restore = (%d, %v), want (0, nil)", restored, err)
	}
	remaining, _, err := HistoricalDeductionRemaining(ctx, tx, agentID, itemID, target)
	if err != nil || remaining != 0 {
		t.Fatalf("remaining after full restore = (%d, %v), want (0, nil)", remaining, err)
	}
	var after int
	if err := tx.QueryRowContext(ctx, `SELECT quantity_on_hand FROM product_stocks WHERE agent_id=? AND product_id=?`,
		agentID, productID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before+4 {
		t.Fatalf("legacy on-hand delta = %d, want 4", after-before)
	}
}

func TestHistoricalConsumeDoesNotDeductAgain(t *testing.T) {
	database := openTestingDatabase(t)
	defer database.Close()
	ctx := context.Background()
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	const agentID, actorID, productID int64 = 10, 10, 3
	itemID := time.Now().UnixNano()
	target := ProductTarget(productID)
	if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements
		(agent_id, product_id, product_variation_id, type, quantity, stock_type, reference_type,
		 reference_id, note, created_by, created_at)
		VALUES (?, ?, NULL, 'adjustment', -5, 'legacy', ?, ?, 'consume fixture', ?, UTC_TIMESTAMP())`,
		agentID, productID, HistoricalDeductionRef, itemID, actorID); err != nil {
		t.Fatalf("insert deduction: %v", err)
	}
	var before int
	if err := tx.QueryRowContext(ctx, `SELECT quantity_on_hand FROM product_stocks WHERE agent_id=? AND product_id=?`,
		agentID, productID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := RecordHistoricalLifecycle(ctx, tx, actorID, agentID, itemID, target.ProductID, target.VariationID,
		"legacy", HistoricalConsumedRef, 2, "receipt"); err != nil {
		t.Fatal(err)
	}
	if err := RecordHistoricalLifecycle(ctx, tx, actorID, agentID, itemID, target.ProductID, target.VariationID,
		"legacy", HistoricalConsumedRef, 3, "second receipt"); err != nil {
		t.Fatal(err)
	}
	var after int
	if err := tx.QueryRowContext(ctx, `SELECT quantity_on_hand FROM product_stocks WHERE agent_id=? AND product_id=?`,
		agentID, productID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("consumption changed on-hand by %d", after-before)
	}
	remaining, _, err := HistoricalDeductionRemaining(ctx, tx, agentID, itemID, target)
	if err != nil || remaining != 0 {
		t.Fatalf("remaining after two receipts = (%d, %v), want (0, nil)", remaining, err)
	}
}

func TestHistoricalVariationRestoreAndConcurrentLock(t *testing.T) {
	database := openTestingDatabase(t)
	defer database.Close()
	ctx := context.Background()
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	var variationID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM product_variations ORDER BY id LIMIT 1`).Scan(&variationID); err != nil {
		t.Skipf("testing database has no product variation: %v", err)
	}
	const agentID, actorID int64 = 10, 10
	itemID := time.Now().UnixNano()
	if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements
		(agent_id, product_id, product_variation_id, type, quantity, stock_type, reference_type,
		 reference_id, note, created_by, created_at)
		VALUES (?, NULL, ?, 'adjustment', -3, 'transit', ?, ?, 'variation fixture', ?, UTC_TIMESTAMP())`,
		agentID, variationID, HistoricalDeductionRef, itemID, actorID); err != nil {
		t.Fatalf("insert variation deduction: %v", err)
	}
	var before int
	err = tx.QueryRowContext(ctx, `SELECT quantity FROM warehouse_stocks
		WHERE agent_id=? AND stock_type='transit' AND sub_location_id IS NULL AND product_id IS NULL AND product_variation_id=?`,
		agentID, variationID).Scan(&before)
	if err == sql.ErrNoRows {
		before = 0
	} else if err != nil {
		t.Fatal(err)
	}
	target := VariationTarget(variationID)
	restored, err := RestoreHistoricalDeduction(ctx, tx, actorID, agentID, itemID, target.ProductID, target.VariationID, 3, "variation")
	if err != nil || restored != 3 {
		t.Fatalf("variation restore = (%d, %v), want (3, nil)", restored, err)
	}
	restored, err = RestoreHistoricalDeduction(ctx, tx, actorID, agentID, itemID, target.ProductID, target.VariationID, 1, "variation repeat")
	if err != nil || restored != 0 {
		t.Fatalf("repeated variation restore = (%d, %v), want (0, nil)", restored, err)
	}
	var after int
	if err := tx.QueryRowContext(ctx, `SELECT quantity FROM warehouse_stocks
		WHERE agent_id=? AND stock_type='transit' AND sub_location_id IS NULL AND product_id IS NULL AND product_variation_id=?`,
		agentID, variationID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before+3 {
		t.Fatalf("variation transit delta = %d, want 3", after-before)
	}

	// A second transaction must wait on the warehouse row while this restore transaction is open.
	held := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		tx2, err := database.BeginTx(ctx, nil)
		if err != nil {
			done <- err
			return
		}
		defer func() { _ = tx2.Rollback() }()
		if _, err := tx2.ExecContext(ctx, `SET innodb_lock_wait_timeout=1`); err != nil {
			done <- err
			return
		}
		close(held)
		_, err = tx2.ExecContext(ctx, `UPDATE warehouse_stocks SET quantity=quantity
			WHERE agent_id=? AND stock_type='transit' AND sub_location_id IS NULL AND product_id IS NULL AND product_variation_id=?`,
			agentID, variationID)
		done <- err
	}()
	<-held
	err = <-done
	if err == nil {
		t.Fatal("concurrent warehouse update did not wait on the open restore transaction")
	}
}

func openTestingDatabase(t *testing.T) *db.DB {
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
