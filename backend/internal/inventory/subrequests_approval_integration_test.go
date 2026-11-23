package inventory_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

// This uses the isolated seeded test DB. It proves per-item approval, Admin adjustment before execution,
// and that Gudang moves only the final positive approved quantity.
func TestSubRequestApprovesAndExecutesPerItemQuantity(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()
	const agentID, subID, adminID, warehouseID int64 = 10, 16, 11, 15
	const productID int64 = 1
	const variationID int64 = 2
	const locationID int64 = 3

	var sourceStockID int64
	var sourceBefore int
	if err := database.QueryRowContext(ctx, `SELECT id, quantity FROM warehouse_stocks
		WHERE agent_id=? AND stock_type='transit' AND sub_location_id IS NULL AND product_id=? AND product_variation_id IS NULL
		ORDER BY id LIMIT 1`, agentID, productID).Scan(&sourceStockID, &sourceBefore); err != nil {
		t.Fatalf("load seeded Transit stock: %v", err)
	}
	var destinationStockID sql.NullInt64
	var destinationBefore sql.NullInt64
	if err := database.QueryRowContext(ctx, `SELECT id, quantity FROM warehouse_stocks
		WHERE agent_id=? AND stock_type='sub' AND sub_location_id=? AND product_id=? AND product_variation_id IS NULL
		ORDER BY id LIMIT 1`, agentID, locationID, productID).Scan(&destinationStockID, &destinationBefore); err != nil && err != sql.ErrNoRows {
		t.Fatalf("load Sub stock: %v", err)
	}

	var requestID, transferID int64
	t.Cleanup(func() {
		if requestID != 0 {
			_, _ = database.ExecContext(ctx, `DELETE FROM activity_logs WHERE subject_id=? AND event LIKE 'sub_stock_request.%'`, requestID)
			_, _ = database.ExecContext(ctx, `DELETE FROM sub_stock_request_items WHERE sub_stock_request_id=?`, requestID)
			_, _ = database.ExecContext(ctx, `DELETE FROM sub_stock_requests WHERE id=?`, requestID)
		}
		if transferID != 0 {
			_, _ = database.ExecContext(ctx, `DELETE FROM stock_movements WHERE transfer_id=?`, transferID)
			_, _ = database.ExecContext(ctx, `DELETE FROM stock_handovers WHERE stock_transfer_id=?`, transferID)
			_, _ = database.ExecContext(ctx, `DELETE FROM stock_transfer_items WHERE stock_transfer_id=?`, transferID)
			_, _ = database.ExecContext(ctx, `DELETE FROM stock_transfers WHERE id=?`, transferID)
		}
		_, _ = database.ExecContext(ctx, `UPDATE warehouse_stocks SET quantity=?, updated_at=UTC_TIMESTAMP() WHERE id=?`, sourceBefore, sourceStockID)
		if destinationStockID.Valid {
			_, _ = database.ExecContext(ctx, `UPDATE warehouse_stocks SET quantity=?, updated_at=UTC_TIMESTAMP() WHERE id=?`, destinationBefore.Int64, destinationStockID.Int64)
		} else {
			_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_stocks WHERE agent_id=? AND stock_type='sub'
				AND sub_location_id=? AND product_id=? AND product_variation_id IS NULL`, agentID, locationID, productID)
		}
	})

	agentScope := agentID
	request, err := inventory.CreateSubRequest(ctx, database, inventory.SubRequestInput{
		ActorID: subID, ActorRole: "sales-kurir-sub", ActorAgentID: &agentScope,
		Direction: "replenish", IdempotencyKey: fmt.Sprintf("own002-%d", time.Now().UnixNano()),
		Items: []inventory.SubRequestItemLine{
			{ProductID: int64Ptr(productID), Quantity: 4},
			{VariationID: int64Ptr(variationID), Quantity: 5},
		},
	})
	if err != nil {
		t.Fatalf("create synthetic Sub stock request: %v", err)
	}
	requestID = request.ID
	if len(request.Items) != 2 {
		t.Fatalf("created %d request items, want 2", len(request.Items))
	}
	firstItemID, secondItemID := request.Items[0].ID, request.Items[1].ID

	request, err = inventory.ApproveSubRequest(ctx, database, adminID, agentID, requestID, []inventory.SubRequestItemApproval{
		{ItemID: firstItemID, Quantity: 2}, {ItemID: secondItemID, Quantity: 0},
	})
	if err != nil {
		t.Fatalf("approve request per item: %v", err)
	}
	if request.Status != "approved" || request.Items[0].ApprovedQuantity == nil || *request.Items[0].ApprovedQuantity != 2 ||
		request.Items[1].ApprovedQuantity == nil || *request.Items[1].ApprovedQuantity != 0 {
		t.Fatalf("unexpected first approval projection: status=%s items=%+v", request.Status, request.Items)
	}

	request, err = inventory.ApproveSubRequest(ctx, database, adminID, agentID, requestID, []inventory.SubRequestItemApproval{
		{ItemID: firstItemID, Quantity: 3}, {ItemID: secondItemID, Quantity: 0},
	})
	if err != nil {
		t.Fatalf("adjust approved quantity before execution: %v", err)
	}
	if request.Items[0].ApprovedQuantity == nil || *request.Items[0].ApprovedQuantity != 3 {
		t.Fatalf("adjusted quantity not returned: %+v", request.Items[0])
	}

	request, err = inventory.ExecuteSubRequest(ctx, database, warehouseID, agentID, requestID)
	if err != nil {
		t.Fatalf("execute approved quantities: %v", err)
	}
	if request.Status != "executed" || request.StockTransferID == nil {
		t.Fatalf("execution state missing transfer: %+v", request)
	}
	transferID = *request.StockTransferID
	var transferLines, movedProductQuantity, movedVariationLines int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(quantity),0),
		SUM(product_variation_id IS NOT NULL) FROM stock_transfer_items WHERE stock_transfer_id=?`, transferID).
		Scan(&transferLines, &movedProductQuantity, &movedVariationLines); err != nil {
		t.Fatalf("read transfer result: %v", err)
	}
	if transferLines != 1 || movedProductQuantity != 3 || movedVariationLines != 0 {
		t.Fatalf("transfer moved lines=%d product_qty=%d variation_lines=%d, want 1/3/0", transferLines, movedProductQuantity, movedVariationLines)
	}
	var movementCount, movementQuantity int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(ABS(quantity)),0) FROM stock_movements WHERE transfer_id=?`, transferID).
		Scan(&movementCount, &movementQuantity); err != nil {
		t.Fatalf("read movement ledger: %v", err)
	}
	if movementCount != 2 || movementQuantity != 6 {
		t.Fatalf("movement rows=%d absolute quantity=%d, want paired movements 2/6", movementCount, movementQuantity)
	}
}
