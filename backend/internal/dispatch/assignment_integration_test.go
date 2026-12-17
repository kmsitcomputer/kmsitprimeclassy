package dispatch

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"image"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	courierdashboard "github.com/kmsitcomputer/primeclassy-go/internal/courier"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/media"
)

func TestCoordinatorCanReassignPendingShipmentBeforeDispatch(t *testing.T) {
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
	t.Cleanup(func() { _ = database.Close() })
	ctx := context.Background()

	lockConn, err := database.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lockConn.Close()
	lockName := "primeclassy:testrun:" + cfg.DB.Database
	var acquired sql.NullInt64
	if err := lockConn.QueryRowContext(ctx, "SELECT GET_LOCK(?,0)", lockName).Scan(&acquired); err != nil {
		t.Fatal(err)
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		t.Fatal("test database is already owned by another runner")
	}
	defer func() { _, _ = lockConn.ExecContext(ctx, "SELECT RELEASE_LOCK(?)", lockName) }()

	var agentID, coordinatorID, kksRoleID int64
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id = u.role_id
		WHERE r.slug='agen' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&agentID); err != nil {
		t.Skipf("no active test agent: %v", err)
	}
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id = u.role_id
		WHERE r.slug='koordinator-kurir' AND u.agent_id=? AND u.status='active' ORDER BY u.id LIMIT 1`, agentID).
		Scan(&coordinatorID); err != nil {
		t.Skipf("no active coordinator fixture: %v", err)
	}
	if err := database.QueryRowContext(ctx, `SELECT id FROM roles WHERE slug='korsal-kurir-sub'`).Scan(&kksRoleID); err != nil {
		t.Skipf("KKS role fixture unavailable: %v", err)
	}
	var productID int64
	if err := database.QueryRowContext(ctx, `SELECT id FROM products WHERE deleted_at IS NULL ORDER BY id LIMIT 1`).Scan(&productID); err != nil {
		t.Skipf("no product fixture for Dispatch queue regression: %v", err)
	}

	orderNo := fmt.Sprintf("CR-%x", time.Now().UTC().UnixNano())
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO orders
		(order_no,agent_id,konsumen_id,status,payment_status,subtotal_amount,total_amount,buyer_name_snapshot,recipient_name_snapshot,
		recipient_phone_snapshot,address_snapshot,created_at,updated_at)
		VALUES (?,?,NULL,'diproses','unpaid',0,0,'Courier reassignment customer','Courier reassignment test','081234567890','Test fixture',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		orderNo, agentID)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	orderID, err := res.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	createCourier := func(name string) int64 {
		t.Helper()
		row, err := tx.ExecContext(ctx, `INSERT INTO couriers (type,agent_id,name,is_active,created_at,updated_at)
			VALUES ('internal',?,?,1,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, agentID, name)
		if err != nil {
			t.Fatal(err)
		}
		id, err := row.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	oldCourierID := createCourier("Courier reassignment old")
	newCourierID := createCourier("Courier reassignment new")
	kksName := "KKS courier fixture " + orderNo
	kksEmail := "kks-courier-" + orderNo + "@test.invalid"
	kksPhone := fmt.Sprintf("08%010d", time.Now().UTC().UnixNano()%10000000000)
	kksUserRow, err := tx.ExecContext(ctx, `INSERT INTO users
		(role_id,parent_id,agent_id,name,email,phone,password,status,created_at,updated_at)
		VALUES (?,?,?,?,?,?,'synthetic-test-hash','active',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		kksRoleID, agentID, agentID, kksName, kksEmail, kksPhone)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal("insert KKS courier fixture", err)
	}
	kksUserID, err := kksUserRow.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	kksProfileRow, err := tx.ExecContext(ctx, `INSERT INTO couriers
		(type,user_id,agent_id,name,is_active,created_at,updated_at)
		VALUES ('internal',?,?,?,1,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, kksUserID, agentID, kksName)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal("insert KKS courier profile", err)
	}
	kksCourierID, err := kksProfileRow.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	var existingSelfCourierID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM couriers WHERE user_id=?`, coordinatorID).Scan(&existingSelfCourierID); err != nil && err != sql.ErrNoRows {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO shipments
		(order_id,courier_id,shipping_provider_code,status,delivery_mode,provider_meta,created_at,updated_at)
		VALUES (?,?, 'openroute','pending','standard','{}',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		orderID, oldCourierID)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	shipmentID, err := res.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO order_items
		(order_id,shipment_id,product_id,product_name_snapshot,unit_price_snapshot,subtotal_snapshot,
		original_quantity,fulfilled_quantity,status,created_at,updated_at)
		VALUES (?,?,?,'Courier queue test',0,0,1,1,'diproses',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		orderID, shipmentID, productID)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	orderItemID, err := res.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var selfCourierID int64
	previousMediaRoot := media.Root
	cleanupSelfCourier := !existingSelfCourierID.Valid
	t.Cleanup(func() {
		cleanup, err := database.BeginTx(context.Background(), nil)
		if err != nil {
			t.Errorf("begin dispatch fixture cleanup: %v", err)
			return
		}
		_, _ = cleanup.ExecContext(context.Background(), `DELETE FROM activity_logs
			WHERE (subject_type='App\\Models\\Shipment' AND subject_id=?)
			OR (subject_type='App\\Models\\OrderItem' AND subject_id=?)`, shipmentID, orderItemID)
		_, _ = cleanup.ExecContext(context.Background(), `DELETE FROM media
			WHERE collection='shipment_proof' AND mediable_type='App\\Models\\Shipment' AND mediable_id=?`, shipmentID)
		_, _ = cleanup.ExecContext(context.Background(), `DELETE FROM order_items WHERE id=?`, orderItemID)
		_, _ = cleanup.ExecContext(context.Background(), `DELETE FROM shipments WHERE id=?`, shipmentID)
		_, _ = cleanup.ExecContext(context.Background(), `DELETE FROM orders WHERE id=?`, orderID)
		if cleanupSelfCourier && selfCourierID > 0 {
			_, _ = cleanup.ExecContext(context.Background(), `DELETE FROM couriers WHERE id=? AND user_id=?`, selfCourierID, coordinatorID)
		}
		_, _ = cleanup.ExecContext(context.Background(), `DELETE FROM couriers WHERE id IN (?,?)`, oldCourierID, newCourierID)
		_, _ = cleanup.ExecContext(context.Background(), `DELETE FROM couriers WHERE id=?`, kksCourierID)
		_, _ = cleanup.ExecContext(context.Background(), `DELETE FROM users WHERE id=?`, kksUserID)
		_ = cleanup.Commit()
		var remaining int
		if err := database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM orders WHERE id=?`, orderID).Scan(&remaining); err != nil {
			t.Errorf("verify dispatch fixture cleanup: %v", err)
		} else if remaining != 0 {
			t.Errorf("dispatch fixture order %d remains after cleanup", orderID)
		}
		media.SetRoot(previousMediaRoot)
	})

	actor := Actor{ID: coordinatorID, Role: "koordinator-kurir", AgentID: agentID, Status: "active"}
	service := &Service{database: database}
	eligible, err := service.EligibleCouriers(ctx, actor, shipmentID)
	if err != nil {
		t.Fatalf("eligible courier read failed for an already assigned pending shipment: %v", err)
	}
	candidates, ok := eligible.([]map[string]any)
	if !ok || len(candidates) == 0 {
		t.Fatal("eligible courier read returned an empty branch roster for a pending order with no linked customer")
	}
	var listedKKS bool
	for _, row := range candidates {
		if row["user_id"] == kksUserID {
			listedKKS = true
			break
		}
	}
	if !listedKKS {
		t.Fatal("active same-branch KKS was missing from eligible courier choices")
	}
	branchCouriers, err := service.Couriers(ctx, actor, url.Values{})
	if err != nil {
		t.Fatalf("branch courier roster failed: %v", err)
	}
	var listedInBranchRoster bool
	for _, row := range branchCouriers {
		if row["id"] == kksCourierID {
			listedInBranchRoster = true
			break
		}
	}
	if !listedInBranchRoster {
		t.Fatal("KKS was missing from the same-branch dispatch courier roster")
	}
	queue, err := service.Queue(ctx, actor, url.Values{})
	if err != nil {
		t.Fatalf("coordinator dispatch queue read failed: %v", err)
	}
	queueRows, ok := queue["data"].([]map[string]any)
	if !ok || len(queueRows) != 1 || queueRows[0]["shipment_id"] != shipmentID {
		t.Fatalf("assigned diproses shipment missing from coordinator Dispatch queue: %#v", queue["data"])
	}
	for _, tc := range []struct {
		name string
		want bool
	}{
		{name: "snapshot match", want: true},
		{name: "nonmatch", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "Courier reassignment customer"
			if !tc.want {
				name = "unmatched customer"
			}
			filtered, err := service.Queue(ctx, actor, url.Values{"customer_name": []string{name}})
			if err != nil {
				t.Fatalf("coordinator customer-name filter failed: %v", err)
			}
			filteredRows, ok := filtered["data"].([]map[string]any)
			if !ok {
				t.Fatalf("filtered queue returned unexpected data type: %T", filtered["data"])
			}
			got := len(filteredRows) > 0 && filteredRows[0]["shipment_id"] == shipmentID
			if got != tc.want {
				t.Fatalf("customer_name=%q contains fixture=%v, want %v", name, got, tc.want)
			}
		})
	}
	adminQueue, err := service.Queue(ctx, Actor{ID: agentID, Role: "admin", AgentID: agentID, Status: "active"}, url.Values{})
	if err != nil {
		t.Fatalf("admin dispatch queue read failed: %v", err)
	}
	adminRows, ok := adminQueue["data"].([]map[string]any)
	if !ok {
		t.Fatalf("admin dispatch queue returned unexpected data type: %T", adminQueue["data"])
	}
	for _, row := range adminRows {
		if row["shipment_id"] == shipmentID {
			t.Fatal("assigned diproses shipment leaked into the non-coordinator dispatch queue")
		}
	}
	if got, err := service.AssignCourier(ctx, actor, shipmentID, newCourierID, 0); err != nil || got != orderID {
		t.Fatalf("coordinator reassign = (%d, %v), want order %d and no error", got, err, orderID)
	}
	var assigned int64
	if err := database.QueryRowContext(ctx, `SELECT courier_id FROM shipments WHERE id=?`, shipmentID).Scan(&assigned); err != nil {
		t.Fatal(err)
	}
	if assigned != newCourierID {
		t.Fatalf("shipment courier=%d, want replacement %d", assigned, newCourierID)
	}
	var auditCount int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_logs WHERE subject_id=?
		AND event='shipment.courier_reassigned'`, shipmentID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("reassignment audit rows=%d, want 1", auditCount)
	}
	if got, err := service.AssignCourier(ctx, actor, shipmentID, kksCourierID, 0); err != nil || got != orderID {
		t.Fatalf("coordinator KKS assignment = (%d, %v), want order %d and no error", got, err, orderID)
	}
	if err := database.QueryRowContext(ctx, `SELECT courier_id FROM shipments WHERE id=?`, shipmentID).Scan(&assigned); err != nil {
		t.Fatal(err)
	}
	if assigned != kksCourierID {
		t.Fatalf("shipment courier=%d, want KKS profile %d", assigned, kksCourierID)
	}
	kksOrders, err := courierdashboard.New(database).Orders(ctx,
		courierdashboard.Actor{ID: kksUserID, Role: "korsal-kurir-sub", AgentID: agentID}, nil)
	if err != nil {
		t.Fatalf("KKS assigned courier queue failed: %v", err)
	}
	kksRows, ok := kksOrders["data"].([]map[string]any)
	if !ok {
		t.Fatalf("KKS assigned courier queue returned unexpected data type: %T", kksOrders["data"])
	}
	foundKKSOrder := false
	for _, row := range kksRows {
		if row["order_no"] == orderNo {
			foundKKSOrder = true
			break
		}
	}
	if !foundKKSOrder {
		t.Fatal("KKS courier dashboard did not show its assigned order")
	}
	if _, err := database.ExecContext(ctx, `UPDATE orders SET status='dikirim' WHERE id=?`, orderID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `UPDATE shipments SET status='in_transit' WHERE id=?`, shipmentID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `UPDATE order_items SET status='dikirim',handed_over_at=UTC_TIMESTAMP(6) WHERE id=?`, orderItemID); err != nil {
		t.Fatal(err)
	}
	proofErr := service.TransitionOrderItem(ctx, Actor{ID: kksUserID, Role: "korsal-kurir-sub", AgentID: agentID, Status: "active"},
		shipmentID, orderItemID, "terkirim", nil)
	if proofErr == nil || !strings.Contains(proofErr.Error(), "wajib mengunggah bukti pengiriman") {
		t.Fatalf("KKS delivery without proof error = %v, want photo-proof rejection after executor authorization", proofErr)
	}
	media.SetRoot(t.TempDir())
	var proofBytes bytes.Buffer
	if err := png.Encode(&proofBytes, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal("encode KKS delivery proof", err)
	}
	proof := &media.Upload{Filename: "kks-delivery-proof.png", Content: proofBytes.Bytes()}
	if err := service.TransitionOrderItem(ctx, Actor{ID: kksUserID, Role: "korsal-kurir-sub", AgentID: agentID, Status: "active"},
		shipmentID, orderItemID, "terkirim", proof); err != nil {
		t.Fatalf("KKS delivery with photo proof failed: %v", err)
	}
	var deliveredOrderStatus, deliveredShipmentStatus, deliveredItemStatus string
	if err := database.QueryRowContext(ctx, `SELECT o.status,sh.status,oi.status FROM orders o
		JOIN shipments sh ON sh.order_id=o.id JOIN order_items oi ON oi.shipment_id=sh.id
		WHERE o.id=? AND oi.id=?`, orderID, orderItemID).
		Scan(&deliveredOrderStatus, &deliveredShipmentStatus, &deliveredItemStatus); err != nil {
		t.Fatal("read KKS delivery result", err)
	}
	if deliveredOrderStatus != "terkirim" || deliveredShipmentStatus != "delivered" || deliveredItemStatus != "terkirim" {
		t.Fatalf("KKS delivery statuses = order:%s shipment:%s item:%s, want terkirim/delivered/terkirim",
			deliveredOrderStatus, deliveredShipmentStatus, deliveredItemStatus)
	}
	var proofCount int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM media WHERE collection='shipment_proof'
		AND mediable_type='App\\Models\\Shipment' AND mediable_id=?`, shipmentID).Scan(&proofCount); err != nil {
		t.Fatal("count KKS delivery proof", err)
	}
	if proofCount != 1 {
		t.Fatalf("KKS shipment proof rows=%d, want 1", proofCount)
	}
	if _, err := database.ExecContext(ctx, `UPDATE orders SET status='diproses',delivery_date_actual=NULL WHERE id=?`, orderID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `UPDATE shipments SET status='pending',shipped_at=NULL,delivered_at=NULL WHERE id=?`, shipmentID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `UPDATE order_items SET status='diproses',handed_over_at=NULL WHERE id=?`, orderItemID); err != nil {
		t.Fatal(err)
	}
	if got, err := service.AssignCourier(ctx, actor, shipmentID, 0, 0); err != nil || got != orderID {
		t.Fatalf("coordinator self-assignment = (%d, %v), want order %d and no error", got, err, orderID)
	}
	if err := database.QueryRowContext(ctx, `SELECT id FROM couriers WHERE user_id=?`, coordinatorID).Scan(&selfCourierID); err != nil {
		t.Fatal(err)
	}
	myDeliveries, err := courierdashboard.New(database).Orders(ctx,
		courierdashboard.Actor{ID: coordinatorID, Role: "koordinator-kurir", AgentID: agentID}, nil)
	if err != nil {
		t.Fatalf("coordinator Pengiriman Saya queue failed: %v", err)
	}
	myDeliveryRows, ok := myDeliveries["data"].([]map[string]any)
	if !ok {
		t.Fatalf("coordinator Pengiriman Saya returned unexpected data type: %T", myDeliveries["data"])
	}
	foundOwnAssignment := false
	for _, row := range myDeliveryRows {
		if row["id"] == orderID {
			foundOwnAssignment = true
			break
		}
	}
	if !foundOwnAssignment {
		t.Fatalf("coordinator's assigned diproses order %d is missing from Pengiriman Saya: %#v", orderID, myDeliveryRows)
	}
	for _, tc := range []struct {
		name string
		want bool
	}{
		{name: "recipient match", want: true},
		{name: "buyer fallback match", want: true},
		{name: "recipient nonmatch", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			search := "Courier reassignment test"
			if tc.name == "buyer fallback match" {
				if _, err := database.ExecContext(ctx, `UPDATE orders SET recipient_name_snapshot='' WHERE id=?`, orderID); err != nil {
					t.Fatal(err)
				}
				search = "Courier reassignment customer"
			} else if !tc.want {
				search = "Different recipient"
			}
			filtered, err := courierdashboard.New(database).Orders(ctx,
				courierdashboard.Actor{ID: coordinatorID, Role: "koordinator-kurir", AgentID: agentID},
				map[string][]string{"recipient_name": {search}})
			if err != nil {
				t.Fatalf("recipient-name filter failed: %v", err)
			}
			rows, ok := filtered["data"].([]map[string]any)
			if !ok {
				t.Fatalf("recipient-filtered queue returned unexpected data type: %T", filtered["data"])
			}
			found := false
			for _, row := range rows {
				if row["id"] == orderID {
					found = true
					break
				}
			}
			if found != tc.want {
				t.Fatalf("recipient_name=%q fixture found=%v, want %v", search, found, tc.want)
			}
			if tc.name == "buyer fallback match" {
				if _, err := database.ExecContext(ctx, `UPDATE orders SET recipient_name_snapshot='Courier reassignment test' WHERE id=?`, orderID); err != nil {
					t.Fatal(err)
				}
			}
		})
	}

	for _, status := range []string{"dikirim", "terkirim"} {
		if _, err := database.ExecContext(ctx, `UPDATE orders SET status=? WHERE id=?`, status, orderID); err != nil {
			t.Fatal(err)
		}
		if _, err := service.AssignCourier(ctx, actor, shipmentID, oldCourierID, 0); err == nil {
			t.Fatalf("courier reassignment unexpectedly succeeded after order status %s", status)
		}
		if err := database.QueryRowContext(ctx, `SELECT courier_id FROM shipments WHERE id=?`, shipmentID).Scan(&assigned); err != nil {
			t.Fatal(err)
		}
		if assigned != selfCourierID {
			t.Fatalf("rejected reassignment changed courier to %d", assigned)
		}
	}
}
