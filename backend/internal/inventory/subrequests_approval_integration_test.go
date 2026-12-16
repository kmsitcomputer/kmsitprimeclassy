package inventory_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

// This uses the isolated seeded test DB. It proves per-item approval, Admin adjustment before execution,
// and that Gudang moves only the final positive approved quantity.
func TestSubRequestApprovesAndExecutesPerItemQuantity(t *testing.T) {
	database := openTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	const agentID, subID, adminID, warehouseID int64 = 10, 16, 11, 15
	const productID int64 = 1
	const variationID int64 = 2
	const locationID int64 = 3

	var sourceStockID int64
	var sourceStockCreated bool
	var sourceBefore int
	var sourceUpdatedBefore sql.NullTime
	if err := database.QueryRowContext(ctx, `SELECT id, quantity, updated_at FROM warehouse_stocks
		WHERE agent_id=? AND stock_type='transit' AND sub_location_id IS NULL AND product_id=? AND product_variation_id IS NULL
		ORDER BY id LIMIT 1`, agentID, productID).Scan(&sourceStockID, &sourceBefore, &sourceUpdatedBefore); errors.Is(err, sql.ErrNoRows) {
		result, insertErr := database.ExecContext(ctx, `INSERT INTO warehouse_stocks
			(agent_id,product_id,product_variation_id,stock_type,sub_location_id,quantity,created_at,updated_at)
			VALUES (?, ?, NULL, 'transit', NULL, 12, UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`, agentID, productID)
		if insertErr != nil {
			t.Fatalf("create isolated Transit stock fixture: %v", insertErr)
		}
		sourceStockID, insertErr = result.LastInsertId()
		if insertErr != nil {
			t.Fatalf("read isolated Transit stock id: %v", insertErr)
		}
		sourceBefore = 12
		sourceStockCreated = true
	} else if err != nil {
		t.Fatalf("load seeded Transit stock: %v", err)
	}
	var destinationStockID sql.NullInt64
	var destinationBefore sql.NullInt64
	var destinationUpdatedBefore sql.NullTime
	if err := database.QueryRowContext(ctx, `SELECT id, quantity, updated_at FROM warehouse_stocks
		WHERE agent_id=? AND stock_type='sub' AND sub_location_id=? AND product_id=? AND product_variation_id IS NULL
		ORDER BY id LIMIT 1`, agentID, locationID, productID).Scan(&destinationStockID, &destinationBefore, &destinationUpdatedBefore); err != nil && err != sql.ErrNoRows {
		t.Fatalf("load Sub stock: %v", err)
	}

	var requestID, transferID int64
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if requestID != 0 {
			if transferID == 0 {
				var found sql.NullInt64
				if err := database.QueryRowContext(ctx, `SELECT stock_transfer_id FROM sub_stock_requests WHERE id=?`, requestID).Scan(&found); err != nil {
					t.Errorf("find transfer for cleanup: %v", err)
				}
				transferID = found.Int64
			}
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
		if sourceStockCreated {
			_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_stocks WHERE id=?`, sourceStockID)
		} else {
			_, _ = database.ExecContext(ctx, `UPDATE warehouse_stocks SET quantity=?, updated_at=? WHERE id=?`, sourceBefore, sourceUpdatedBefore, sourceStockID)
		}
		if destinationStockID.Valid {
			_, _ = database.ExecContext(ctx, `UPDATE warehouse_stocks SET quantity=?, updated_at=? WHERE id=?`, destinationBefore.Int64, destinationUpdatedBefore, destinationStockID.Int64)
		} else {
			_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_stocks WHERE agent_id=? AND stock_type='sub'
				AND sub_location_id=? AND product_id=? AND product_variation_id IS NULL`, agentID, locationID, productID)
		}
	})

	// Other synthetic orders in the audit DB can reserve this seeded product.
	// Give the test three free Transit units without touching their reservations.
	var reserved int
	if err := database.QueryRowContext(ctx, `SELECT COALESCE(MAX(quantity_reserved),0)
		FROM product_stocks WHERE agent_id=? AND product_id=?`, agentID, productID).Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	sourceAtExecution := max(sourceBefore, reserved+3)
	if sourceAtExecution != sourceBefore {
		if _, err := database.ExecContext(ctx, `UPDATE warehouse_stocks SET quantity=? WHERE id=?`, sourceAtExecution, sourceStockID); err != nil {
			t.Fatal(err)
		}
	}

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
	if request.Items[0].ExecutedQuantity != nil || request.Items[1].ExecutedQuantity != nil {
		t.Fatalf("unexecuted request reported physical movement: %+v", request.Items)
	}

	adjusted := []inventory.SubRequestItemApproval{
		{ItemID: firstItemID, Quantity: 3}, {ItemID: secondItemID, Quantity: 0},
	}
	if _, err := inventory.ApproveSubRequest(ctx, database, adminID, agentID+1, requestID, adjusted); !errors.Is(err, inventory.ErrStockRequestNotFound) {
		t.Fatalf("approval outside Agent branch = %v, want not found", err)
	}
	if _, err := inventory.ExecuteSubRequest(ctx, database, warehouseID, agentID+1, requestID); !errors.Is(err, inventory.ErrStockRequestNotFound) {
		t.Fatalf("execution outside Agent branch = %v, want not found", err)
	}
	parallel := func(operation func() (*inventory.SubRequest, error)) []*inventory.SubRequest {
		t.Helper()
		type result struct {
			request *inventory.SubRequest
			err     error
		}
		start := make(chan struct{})
		results := make(chan result, 2)
		for range 2 {
			go func() {
				<-start
				request, err := operation()
				results <- result{request, err}
			}()
		}
		close(start)
		first, second := <-results, <-results
		if first.err != nil || second.err != nil {
			t.Fatalf("concurrent calls returned errors: %v, %v", first.err, second.err)
		}
		return []*inventory.SubRequest{first.request, second.request}
	}

	for _, result := range parallel(func() (*inventory.SubRequest, error) {
		return inventory.ApproveSubRequest(ctx, database, adminID, agentID, requestID, adjusted)
	}) {
		if result.Status != "approved" || result.Items[0].ApprovedQuantity == nil || *result.Items[0].ApprovedQuantity != 3 {
			t.Fatalf("unexpected adjustment result: %+v", result)
		}
	}

	for _, result := range parallel(func() (*inventory.SubRequest, error) {
		return inventory.ExecuteSubRequest(ctx, database, warehouseID, agentID, requestID)
	}) {
		if result.Status != "executed" || result.StockTransferID == nil {
			t.Fatalf("execution state missing transfer: %+v", result)
		}
		if transferID != 0 && *result.StockTransferID != transferID {
			t.Fatalf("execution retry returned another transfer: %d, want %d", *result.StockTransferID, transferID)
		}
		transferID = *result.StockTransferID
	}
	if _, err := inventory.ApproveSubRequest(ctx, database, adminID, agentID, requestID, adjusted); err == nil {
		t.Fatal("approval unexpectedly allowed after execution")
	}
	request, err = inventory.LoadSubRequest(ctx, database, requestID)
	if err != nil {
		t.Fatalf("reload executed request detail: %v", err)
	}
	if request.Items[0].Quantity != 4 || request.Items[0].ApprovedQuantity == nil || *request.Items[0].ApprovedQuantity != 3 ||
		request.Items[0].ExecutedQuantity == nil || *request.Items[0].ExecutedQuantity != 3 ||
		request.Items[1].Quantity != 5 || request.Items[1].ApprovedQuantity == nil || *request.Items[1].ApprovedQuantity != 0 ||
		request.Items[1].ExecutedQuantity == nil || *request.Items[1].ExecutedQuantity != 0 {
		t.Fatalf("detail must distinguish requested, approved, and physically executed quantities: %+v", request.Items)
	}
	listed, _, err := inventory.ListSubStockRequests(ctx, database, agentID, inventory.SubStockRequestFilter{
		Status: "executed", Page: 1, PerPage: 100,
	})
	if err != nil {
		t.Fatalf("load executed request list: %v", err)
	}
	foundListItem := false
	for _, listedRequest := range listed {
		if listedRequest["id"] != requestID {
			continue
		}
		lines, ok := listedRequest["items"].([]map[string]any)
		if !ok {
			t.Fatalf("list request items have unexpected type: %T", listedRequest["items"])
		}
		if len(lines) != 2 || lines[0]["admin_approved_quantity"] != int64(3) || lines[0]["executed_quantity"] != int64(3) ||
			lines[1]["admin_approved_quantity"] != int64(0) || lines[1]["executed_quantity"] != int64(0) {
			t.Fatalf("list request must agree with detail quantities: %+v", lines)
		}
		foundListItem = true
	}
	if !foundListItem {
		t.Fatalf("executed request %d not found in list projection", requestID)
	}

	if _, err := inventory.ReceiveSubRequest(ctx, database, subID+1, agentID, requestID); err == nil {
		t.Fatal("receipt allowed for a user other than the requester")
	}
	for _, result := range parallel(func() (*inventory.SubRequest, error) {
		return inventory.ReceiveSubRequest(ctx, database, subID, agentID, requestID)
	}) {
		if result.Status != "received" || result.StockTransferID == nil || *result.StockTransferID != transferID {
			t.Fatalf("unexpected receipt result: %+v", result)
		}
	}
	for _, event := range []string{"approved", "approval_adjusted", "executed", "received"} {
		var count int
		if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_logs WHERE subject_id=? AND event=?`, requestID, "sub_stock_request."+event).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Errorf("activity %s recorded %d times, want exactly once", event, count)
		}
	}
	var transferLines, movedProductQuantity, movedVariationLines int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(quantity),0),
		SUM(product_variation_id IS NOT NULL) FROM stock_transfer_items WHERE stock_transfer_id=?`, transferID).
		Scan(&transferLines, &movedProductQuantity, &movedVariationLines); err != nil {
		t.Fatalf("read transfer result: %v", err)
	}
	if transferLines != 1 || movedProductQuantity != 3 || movedVariationLines != 0 {
		t.Fatalf("transfer moved lines=%d product_qty=%d variation_lines=%d, want 1/3/0", transferLines, movedProductQuantity, movedVariationLines)
	}
	var sourceAfter, destinationAfter int
	if err := database.QueryRowContext(ctx, `SELECT quantity FROM warehouse_stocks WHERE id=?`, sourceStockID).Scan(&sourceAfter); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRowContext(ctx, `SELECT quantity FROM warehouse_stocks
		WHERE agent_id=? AND stock_type='sub' AND sub_location_id=? AND product_id=? AND product_variation_id IS NULL`,
		agentID, locationID, productID).Scan(&destinationAfter); err != nil {
		t.Fatal(err)
	}
	if sourceAfter != sourceAtExecution-3 || destinationAfter != int(destinationBefore.Int64)+3 {
		t.Errorf("stock after transfer: Transit %d → %d, Sub %d → %d; want exactly three units transferred",
			sourceAtExecution, sourceAfter, destinationBefore.Int64, destinationAfter)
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
