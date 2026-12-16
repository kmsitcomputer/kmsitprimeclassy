package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/orders"
)

func TestKKSReturnReviewInspectionAndRestockAreScopedAndIdempotent(t *testing.T) {
	envPath := os.Getenv("GO_ENV_FILE")
	if envPath == "" {
		t.Skip("GO_ENV_FILE required for isolated MariaDB integration")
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	database, err := db.Open(ctx, cfg.DB)
	if err != nil {
		t.Fatal("open isolated database", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	lockConn, err := database.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lockConn.Close() })
	var acquired sql.NullInt64
	if err := lockConn.QueryRowContext(ctx, `SELECT GET_LOCK('primeclassy:testrun:primeclassy_testing',0)`).Scan(&acquired); err != nil {
		t.Fatal(err)
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		t.Fatal("test database is already owned by another runner")
	}
	t.Cleanup(func() {
		_, _ = lockConn.ExecContext(context.Background(), `SELECT RELEASE_LOCK('primeclassy:testrun:primeclassy_testing')`)
	})

	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(nonce[:])
	var kksRoleID int64
	if err := database.QueryRowContext(ctx, `SELECT id FROM roles WHERE slug='korsal-kurir-sub'`).Scan(&kksRoleID); err != nil {
		t.Fatal("KKS role fixture missing", err)
	}
	var productID int64
	if err := database.QueryRowContext(ctx, `SELECT id FROM products ORDER BY id LIMIT 1`).Scan(&productID); err != nil {
		t.Fatal("product fixture missing", err)
	}
	kksEmail := "kks-return-restock-" + suffix + "@test.invalid"
	orderNo := "KKS-RET-" + suffix
	var kksID, locationID, orderID, orderItemID, returnID, returnItemID int64
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		for _, stmt := range []struct {
			query string
			args  []any
		}{
			{`DELETE FROM admin_notifications WHERE order_id=?`, []any{orderID}},
			{`DELETE FROM whatsapp_messages WHERE order_id=?`, []any{orderID}},
			{`DELETE FROM email_messages WHERE order_id=?`, []any{orderID}},
			{`DELETE FROM activity_logs WHERE subject_type='App\\Models\\ReturnRequest' AND subject_id=?`, []any{returnID}},
			{`DELETE FROM refund_payouts WHERE order_id=?`, []any{orderID}},
			{`DELETE FROM refund_attempts WHERE obligation_id IN (SELECT id FROM refund_obligations WHERE order_id=?)`, []any{orderID}},
			{`DELETE FROM refund_ledger_events WHERE order_id=?`, []any{orderID}},
			{`DELETE FROM refund_obligations WHERE order_id=?`, []any{orderID}},
			{`DELETE FROM order_sales_reductions WHERE order_id=?`, []any{orderID}},
			{`DELETE FROM order_item_financial_bases WHERE order_id=?`, []any{orderID}},
			{`DELETE FROM order_financial_snapshot_units WHERE snapshot_id IN (SELECT id FROM order_financial_snapshots WHERE order_id=?)`, []any{orderID}},
			{`DELETE FROM order_financial_snapshots WHERE order_id=?`, []any{orderID}},
			{`DELETE FROM stock_movements WHERE reference_type='App\\Models\\ReturnItem' AND reference_id=?`, []any{returnItemID}},
			{`DELETE FROM return_items WHERE id=?`, []any{returnItemID}},
			{`DELETE FROM returns WHERE id=?`, []any{returnID}},
			{`DELETE FROM order_items WHERE id=?`, []any{orderItemID}},
			{`DELETE FROM orders WHERE id=?`, []any{orderID}},
			{`DELETE FROM warehouse_stocks WHERE sub_location_id=?`, []any{locationID}},
			{`DELETE FROM warehouse_sub_locations WHERE id=?`, []any{locationID}},
			{`DELETE FROM couriers WHERE user_id=?`, []any{kksID}},
			{`DELETE FROM user_closures WHERE ancestor_id=? OR descendant_id=?`, []any{kksID, kksID}},
			{`DELETE FROM users WHERE id=?`, []any{kksID}},
		} {
			if _, err := database.ExecContext(cleanupCtx, stmt.query, stmt.args...); err != nil {
				t.Errorf("cleanup return fixture: %v", err)
			}
		}
		var ordersLeft, usersLeft, locationsLeft, returnsLeft, payoutsLeft int
		if err := database.QueryRowContext(cleanupCtx, `SELECT
			(SELECT COUNT(*) FROM orders WHERE order_no=?),
			(SELECT COUNT(*) FROM users WHERE email=?),
			(SELECT COUNT(*) FROM warehouse_sub_locations WHERE owner_user_id=?),
			(SELECT COUNT(*) FROM returns WHERE id=?),
			(SELECT COUNT(*) FROM refund_payouts WHERE order_id=?)`, orderNo, kksEmail, kksID, returnID, orderID).
			Scan(&ordersLeft, &usersLeft, &locationsLeft, &returnsLeft, &payoutsLeft); err != nil {
			t.Errorf("verify synthetic return fixture cleanup: %v", err)
		} else if ordersLeft != 0 || usersLeft != 0 || locationsLeft != 0 || returnsLeft != 0 || payoutsLeft != 0 {
			t.Errorf("synthetic return fixture remains after cleanup: orders=%d users=%d locations=%d returns=%d payouts=%d",
				ordersLeft, usersLeft, locationsLeft, returnsLeft, payoutsLeft)
		}
	})
	res, err := database.ExecContext(ctx, `INSERT INTO users(role_id,parent_id,agent_id,name,email,password,status,created_at,updated_at)
		VALUES (?,10,10,?,?,'synthetic-test-hash','active',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		kksRoleID, "KKS return restock fixture", kksEmail)
	if err != nil {
		t.Fatal("insert synthetic KKS", err)
	}
	kksID, err = res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	res, err = database.ExecContext(ctx, `INSERT INTO warehouse_sub_locations
		(agent_id,owner_user_id,code,name,is_active,created_by,created_at,updated_at)
		VALUES (10,?,?,?,1,11,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		kksID, "KKS-RETURN-"+suffix, "KKS return restock "+suffix)
	if err != nil {
		t.Fatal("insert synthetic Sub Location", err)
	}
	locationID, err = res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	res, err = database.ExecContext(ctx, `INSERT INTO warehouse_stocks
		(agent_id,product_id,product_variation_id,stock_type,sub_location_id,quantity,created_at,updated_at)
		VALUES (10,?,NULL,'sub',?,7,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, productID, locationID)
	if err != nil {
		t.Fatal("insert synthetic Sub stock", err)
	}
	res, err = database.ExecContext(ctx, `INSERT INTO orders(order_no,agent_id,status,subtotal_amount,total_amount,paid_amount,remaining_amount,payment_status,
		recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,buyer_name_snapshot,created_at,updated_at)
		VALUES (?,10,'terkirim',100,100,100,0,'paid','Return test recipient','08000000000','Synthetic test address','Synthetic KKS buyer',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, orderNo)
	if err != nil {
		t.Fatal("insert synthetic delivered order", err)
	}
	orderID, err = res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	res, err = database.ExecContext(ctx, `INSERT INTO order_items(order_id,product_id,stock_source,sub_location_id,
		product_name_snapshot,unit_price_snapshot,subtotal_snapshot,original_quantity,fulfilled_quantity,returned_quantity,status,created_at,updated_at)
		VALUES (?,?, 'sub',?,'Synthetic Sub return item',100,100,1,1,1,'pengembalian',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, orderID, productID, locationID)
	if err != nil {
		t.Fatal("insert synthetic Sub order item", err)
	}
	orderItemID, err = res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	res, err = database.ExecContext(ctx, `INSERT INTO returns(order_id,requested_by,reason,evidence_path,status,total_refund_amount,created_at,updated_at)
		VALUES (?,?,'Synthetic return review','returns/test-only.png','requested',100,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, orderID, kksID)
	if err != nil {
		t.Fatal("insert synthetic return request", err)
	}
	returnID, err = res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	res, err = database.ExecContext(ctx, `INSERT INTO return_items(return_id,order_item_id,quantity_returned,refund_amount,restock,status,refund_status,created_at,updated_at)
		VALUES (?,?,1,100,1,'pending','not_required',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, returnID, orderItemID)
	if err != nil {
		t.Fatal("insert synthetic return item", err)
	}
	returnItemID, err = res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{database: database}
	admin, err := auth.FindUserByID(ctx, database, 11)
	if err != nil {
		t.Fatal("load synthetic-test Admin fixture", err)
	}
	warehouse, err := auth.FindUserByID(ctx, database, 15)
	if err != nil {
		t.Fatal("load synthetic-test Warehouse fixture", err)
	}
	invoke := func(handler http.HandlerFunc, actor *auth.User, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.SetPathValue("return", fmt.Sprint(returnID))
		req.SetPathValue("item", fmt.Sprint(returnItemID))
		req = req.WithContext(withState(req.Context(), &requestState{User: actor, Locale: "id"}))
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec
	}

	var stockBefore int
	if err := database.QueryRowContext(ctx, `SELECT quantity FROM warehouse_stocks WHERE sub_location_id=? AND product_id=?`, locationID, productID).Scan(&stockBefore); err != nil || stockBefore != 7 {
		t.Fatalf("initial Sub stock=(%d,%v), want 7", stockBefore, err)
	}
	foreignBranch := int64(999991)
	wrongScopeActor := *admin
	wrongScopeActor.AgentID = &foreignBranch
	if got := invoke(server.handleWarehouseReturnFinalize, &wrongScopeActor, http.MethodPost, "/returns/items/finalize", `{}`); got.Code != http.StatusForbidden {
		t.Fatalf("cross-branch finalization status=%d body=%s, want 403", got.Code, got.Body.String())
	}

	review := invoke(server.handleAdminReturnReview, admin, http.MethodPatch, "/admin/returns/review", `{"approved":true,"note":"synthetic test review"}`)
	if review.Code != http.StatusOK {
		t.Fatalf("review status=%d body=%s", review.Code, review.Body.String())
	}
	var obligationCount int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM refund_obligations WHERE order_id=? AND source_type='return_stage'`, orderID).Scan(&obligationCount); err != nil || obligationCount != 1 {
		t.Fatalf("return refund obligation count=(%d,%v), want one", obligationCount, err)
	}
	var ownerID int64
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id WHERE r.slug='super_admin' ORDER BY u.id LIMIT 1`).Scan(&ownerID); err != nil {
		t.Fatal("load synthetic-test Owner fixture", err)
	}
	refundService := &orders.Service{Database: database, Messages: func(string, ...string) string { return "test" }}
	var obligationID int64
	if err := database.QueryRowContext(ctx, `SELECT id FROM refund_obligations WHERE order_id=? AND source_type='return_stage'`, orderID).Scan(&obligationID); err != nil {
		t.Fatal(err)
	}
	if err := refundService.ApproveRefundObligation(ctx, obligationID, ownerID); err != nil {
		t.Fatal("approve synthetic return refund", err)
	}
	attemptID, err := refundService.CreateRefundAttempt(ctx, obligationID, ownerID, orders.CreateRefundAttemptInput{
		AmountCents: 10000, Method: "cash", IdempotencyKey: "kks-test:" + suffix,
	})
	if err != nil {
		t.Fatal("create synthetic return refund attempt", err)
	}
	if err := refundService.InitiateRefundAttempt(ctx, attemptID, ownerID, nil); err != nil {
		t.Fatal("initiate synthetic return refund", err)
	}
	if _, err := refundService.CompleteRefundAttempt(ctx, attemptID, ownerID, nil, nil, nil); err != nil {
		t.Fatal("complete synthetic return refund", err)
	}
	var payoutCount int
	var payoutAmount string
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*),CAST(COALESCE(SUM(amount),0) AS CHAR) FROM refund_payouts WHERE obligation_id=?`, obligationID).Scan(&payoutCount, &payoutAmount); err != nil {
		t.Fatal("read synthetic return refund payout", err)
	}
	if payoutCount != 1 || payoutAmount != "100.00" {
		t.Fatalf("synthetic return payout count=%d amount=%s, want 1 / 100.00", payoutCount, payoutAmount)
	}

	inspection := invoke(server.handleWarehouseReturnInspect, warehouse, http.MethodPost, "/warehouse/returns/inspect", `{"received_quantity":1,"good_quantity":1,"damaged_quantity":0}`)
	if inspection.Code != http.StatusOK {
		t.Fatalf("inspection status=%d body=%s", inspection.Code, inspection.Body.String())
	}
	if repeat := invoke(server.handleWarehouseReturnInspect, warehouse, http.MethodPost, "/warehouse/returns/inspect", `{"received_quantity":1,"good_quantity":1,"damaged_quantity":0}`); repeat.Code != http.StatusUnprocessableEntity {
		t.Fatalf("repeat inspection status=%d body=%s, want 422", repeat.Code, repeat.Body.String())
	}

	finalize := invoke(server.handleWarehouseReturnFinalize, admin, http.MethodPost, "/admin/returns/finalize", `{}`)
	if finalize.Code != http.StatusOK {
		t.Fatalf("physical restock status=%d body=%s", finalize.Code, finalize.Body.String())
	}
	if replay := invoke(server.handleWarehouseReturnFinalize, admin, http.MethodPost, "/admin/returns/finalize", `{}`); replay.Code != http.StatusOK {
		t.Fatalf("finalization replay status=%d body=%s", replay.Code, replay.Body.String())
	}
	var stockAfter, movementCount, refundCount int
	if err := database.QueryRowContext(ctx, `SELECT quantity FROM warehouse_stocks WHERE sub_location_id=? AND product_id=?`, locationID, productID).Scan(&stockAfter); err != nil || stockAfter != 8 {
		t.Fatalf("Sub stock after return=(%d,%v), want exactly 8", stockAfter, err)
	}
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM stock_movements WHERE reference_type='App\\Models\\ReturnItem' AND reference_id=? AND type='return_restock' AND stock_type='sub' AND quantity=1`, returnItemID).Scan(&movementCount); err != nil || movementCount != 1 {
		t.Fatalf("return restock movements=(%d,%v), want exactly one", movementCount, err)
	}
	var refundAmountRaw string
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*),CAST(COALESCE(SUM(amount+deferred_remaining),0) AS CHAR)
		FROM refund_obligations WHERE order_id=? AND source_type='return_stage'`, orderID).Scan(&refundCount, &refundAmountRaw); err != nil {
		t.Fatal("read refund obligation", err)
	}
	refundAmount, err := strconv.ParseFloat(refundAmountRaw, 64)
	if err != nil || refundCount != 1 || refundAmount != 100 {
		t.Fatalf("refund obligation count=%d amount+deferred=%q (%v), want 1 / 100", refundCount, refundAmountRaw, err)
	}
	var disposition string
	if err := database.QueryRowContext(ctx, `SELECT disposition_status FROM return_items WHERE id=?`, returnItemID).Scan(&disposition); err != nil || disposition != "restocked" {
		t.Fatalf("disposition=(%q,%v), want restocked", disposition, err)
	}

	var response map[string]any
	if err := json.Unmarshal(finalize.Body.Bytes(), &response); err != nil {
		t.Fatal("decode finalize response", err)
	}
}
