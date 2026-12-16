package crm

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/media"
)

func TestKorsalKurirSubCanRequestCRMReturnWithinConsentScope(t *testing.T) {
	path := os.Getenv("GO_ENV_FILE")
	if path == "" {
		t.Skip("GO_ENV_FILE required for isolated MariaDB integration")
	}
	fileEnv := config.FileGetter(path)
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
	if err != nil {
		t.Fatal("load isolated database config")
	}
	if cfg.Env != config.EnvTesting || cfg.DB.Database != "primeclassy_testing" {
		t.Fatal("requires primeclassy_testing")
	}
	ctx := context.Background()
	database, err := db.Open(ctx, cfg.DB)
	if err != nil {
		t.Fatal("open isolated database")
	}
	t.Cleanup(func() { _ = database.Close() })
	lockConn, err := database.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lockConn.Close()
	var acquired sql.NullInt64
	if err := lockConn.QueryRowContext(ctx, "SELECT GET_LOCK('primeclassy:testrun:primeclassy_testing',0)").Scan(&acquired); err != nil {
		t.Fatal(err)
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		t.Fatal("test database is already owned by another runner")
	}
	defer func() {
		_, _ = lockConn.ExecContext(ctx, "SELECT RELEASE_LOCK('primeclassy:testrun:primeclassy_testing')")
	}()

	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(nonce[:])
	var agentID, roleID, productID int64
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id WHERE r.slug='agen' AND u.status='active' AND u.deleted_at IS NULL ORDER BY u.id LIMIT 1`).Scan(&agentID); err != nil {
		t.Fatal("requires active Agent fixture", err)
	}
	if err := database.QueryRowContext(ctx, `SELECT id FROM roles WHERE slug='korsal-kurir-sub'`).Scan(&roleID); err != nil {
		t.Fatal("requires KKS role", err)
	}
	if err := database.QueryRowContext(ctx, `SELECT id FROM products ORDER BY id LIMIT 1`).Scan(&productID); err != nil {
		t.Fatal("requires product fixture", err)
	}
	res, err := database.ExecContext(ctx, `INSERT INTO users(role_id,agent_id,name,email,password,status,created_at,updated_at)
		VALUES (?,?,?,?,'synthetic-test-hash','active',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, roleID, agentID, "KKS return test", "kks-return-"+suffix+"@test.invalid")
	if err != nil {
		t.Fatal("insert synthetic KKS", err)
	}
	actorID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	var customerID, orderID, itemID, foreignItemID, consentID int64
	var ownLocationID, foreignKKSID, foreignLocationID int64
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if orderID != 0 {
			exec := func(stmt string, args ...any) {
				if _, err := database.ExecContext(cleanupCtx, stmt, args...); err != nil {
					t.Errorf("cleanup synthetic return fixture: %v", err)
				}
			}
			exec(`DELETE FROM admin_notifications WHERE order_id=?`, orderID)
			exec(`DELETE FROM whatsapp_messages WHERE order_id=?`, orderID)
			exec(`DELETE FROM email_messages WHERE order_id=?`, orderID)
			exec(`DELETE FROM activity_logs WHERE causer_id=? OR (subject_id IN (SELECT id FROM returns WHERE order_id=?) AND subject_type='App\\Models\\ReturnRequest')`, actorID, orderID)
			exec(`UPDATE consent_events SET return_id=NULL WHERE order_id=?`, orderID)
			exec(`DELETE FROM refund_recipient_evidences WHERE return_id IN (SELECT id FROM returns WHERE order_id=?)`, orderID)
			exec(`DELETE FROM return_items WHERE return_id IN (SELECT id FROM returns WHERE order_id=?)`, orderID)
			exec(`DELETE FROM returns WHERE order_id=?`, orderID)
			exec(`DELETE FROM consent_events WHERE order_id=? AND purpose='assisted_return'`, orderID)
			exec(`DELETE FROM order_items WHERE order_id=?`, orderID)
			exec(`DELETE FROM orders WHERE id=?`, orderID)
		}
		if customerID != 0 {
			if _, err := database.ExecContext(cleanupCtx, `DELETE FROM crm_customers WHERE id=?`, customerID); err != nil {
				t.Errorf("cleanup synthetic CRM customer: %v", err)
			}
		}
		for _, locationID := range []int64{ownLocationID, foreignLocationID} {
			if locationID != 0 {
				if _, err := database.ExecContext(cleanupCtx, `DELETE FROM warehouse_sub_locations WHERE id=?`, locationID); err != nil {
					t.Errorf("cleanup synthetic Sub location: %v", err)
				}
			}
		}
		if foreignKKSID != 0 {
			if _, err := database.ExecContext(cleanupCtx, `DELETE FROM users WHERE id=?`, foreignKKSID); err != nil {
				t.Errorf("cleanup foreign synthetic KKS user: %v", err)
			}
		}
		if _, err := database.ExecContext(cleanupCtx, `DELETE FROM users WHERE id=?`, actorID); err != nil {
			t.Errorf("cleanup synthetic KKS user: %v", err)
		}
		var ordersLeft, usersLeft, locationsLeft, returnsLeft int
		if err := database.QueryRowContext(cleanupCtx, `SELECT
			(SELECT COUNT(*) FROM orders WHERE id=?),
			(SELECT COUNT(*) FROM users WHERE id IN (?,?)),
			(SELECT COUNT(*) FROM warehouse_sub_locations WHERE id IN (?,?)),
			(SELECT COUNT(*) FROM returns WHERE order_id=?)`, orderID, actorID, foreignKKSID,
			ownLocationID, foreignLocationID, orderID).
			Scan(&ordersLeft, &usersLeft, &locationsLeft, &returnsLeft); err != nil {
			t.Errorf("verify synthetic KKS return cleanup: %v", err)
		} else if ordersLeft != 0 || usersLeft != 0 || locationsLeft != 0 || returnsLeft != 0 {
			t.Errorf("synthetic KKS return fixture remains: orders=%d users=%d locations=%d returns=%d",
				ordersLeft, usersLeft, locationsLeft, returnsLeft)
		}
	})
	var ownLocationRes sql.Result
	ownLocationRes, err = database.ExecContext(ctx, `INSERT INTO warehouse_sub_locations(agent_id,owner_user_id,code,name,is_active,created_by,created_at,updated_at)
		VALUES (?,?,?, ?,1,11,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, agentID, actorID, "KKS-CRM-"+suffix, "KKS CRM return test "+suffix)
	if err != nil {
		t.Fatal("insert owner KKS Sub location", err)
	}
	ownLocationID, _ = ownLocationRes.LastInsertId()
	res, err = database.ExecContext(ctx, `INSERT INTO users(role_id,agent_id,name,email,password,status,created_at,updated_at)
		VALUES (?,?,?,?,'synthetic-test-hash','active',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, roleID, agentID, "Foreign KKS return test", "kks-return-foreign-"+suffix+"@test.invalid")
	if err != nil {
		t.Fatal("insert foreign KKS", err)
	}
	foreignKKSID, _ = res.LastInsertId()
	res, err = database.ExecContext(ctx, `INSERT INTO warehouse_sub_locations(agent_id,owner_user_id,code,name,is_active,created_by,created_at,updated_at)
		VALUES (?,?,?,?,1,11,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, agentID, foreignKKSID, "KKS-CRM-X-"+suffix, "Foreign KKS CRM return test "+suffix)
	if err != nil {
		t.Fatal("insert foreign KKS Sub location", err)
	}
	foreignLocationID, _ = res.LastInsertId()
	res, err = database.ExecContext(ctx, `INSERT INTO crm_customers(agent_id,owner_user_id,name,phone,created_at,updated_at)
		VALUES (?,?,?,NULL,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, agentID, actorID, "Synthetic CRM return customer")
	if err != nil {
		t.Fatal("insert synthetic CRM customer", err)
	}
	customerID, _ = res.LastInsertId()
	orderNo := "KKSRT-" + suffix
	res, err = database.ExecContext(ctx, `INSERT INTO orders(order_no,crm_customer_id,agent_id,status,subtotal_amount,total_amount,
		recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,buyer_name_snapshot,created_at,updated_at)
		VALUES (?,?,?,'terkirim',100,100,'CRM test customer','08000000000','Synthetic test only','Synthetic CRM customer',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, orderNo, customerID, agentID)
	if err != nil {
		t.Fatal("insert synthetic CRM order", err)
	}
	orderID, _ = res.LastInsertId()
	res, err = database.ExecContext(ctx, `INSERT INTO order_items(order_id,product_id,stock_source,sub_location_id,product_name_snapshot,unit_price_snapshot,
		subtotal_snapshot,original_quantity,fulfilled_quantity,status,created_at,updated_at)
		VALUES (?,?, 'sub',?,'Synthetic CRM item',100,100,1,1,'terkirim',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, orderID, productID, ownLocationID)
	if err != nil {
		t.Fatal("insert synthetic delivered CRM order item", err)
	}
	itemID, _ = res.LastInsertId()
	res, err = database.ExecContext(ctx, `INSERT INTO order_items(order_id,product_id,stock_source,sub_location_id,product_name_snapshot,unit_price_snapshot,
		subtotal_snapshot,original_quantity,fulfilled_quantity,status,created_at,updated_at)
		VALUES (?,?, 'sub',?,'Foreign Sub CRM item',100,100,1,1,'terkirim',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, orderID, productID, foreignLocationID)
	if err != nil {
		t.Fatal("insert foreign Sub CRM order item", err)
	}
	foreignItemID, _ = res.LastInsertId()
	scope, _ := json.Marshal([]map[string]int64{{"order_item_id": itemID, "quantity": 1}, {"order_item_id": foreignItemID, "quantity": 1}})
	res, err = database.ExecContext(ctx, `INSERT INTO consent_events(agent_id,subject_user_id,crm_customer_id,order_id,event_type,purpose,scope,
		actor_id,policy_version,occurred_at,created_at,updated_at)
		VALUES (?,?,?,?,'consent_captured','assisted_return',?,?, 'test-v1',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		agentID, actorID, customerID, orderID, string(scope), actorID)
	if err != nil {
		t.Fatal("insert synthetic return consent", err)
	}
	consentID, _ = res.LastInsertId()

	oldMediaRoot := media.Root
	media.Root = t.TempDir()
	t.Cleanup(func() { media.Root = oldMediaRoot })
	service := New(database)
	actor := Actor{ID: actorID, Role: "korsal-kurir-sub", AgentID: &agentID}
	_, err = service.InitiateAssistedReturn(ctx, actor, orderID, consentID,
		[]AssistedReturnLine{{OrderItemID: foreignItemID, Quantity: 1, Restock: true}}, "cross-Sub return", []byte("test-evidence"), ".png", "127.0.0.1", "scoped-test")
	var crossSubProblem *AssistedReturnProblem
	if !errors.As(err, &crossSubProblem) || crossSubProblem.Status != 403 || crossSubProblem.Code != "system.unauthorized_action" {
		t.Fatalf("cross-Sub KKS return error=%v, want scoped 403", err)
	}
	created, err := service.InitiateAssistedReturn(ctx, actor, orderID, consentID,
		[]AssistedReturnLine{{OrderItemID: itemID, Quantity: 1, Restock: true}}, "Synthetic return regression", []byte("test-evidence"), ".png", "127.0.0.1", "scoped-test")
	if err != nil {
		t.Fatal("KKS assisted return request failed", err)
	}
	id, ok := created["id"].(int64)
	if !ok || id < 1 || created["status"] != "requested" {
		t.Fatalf("unexpected return resource: %#v", created)
	}
	var returned int64
	if err := database.QueryRowContext(ctx, `SELECT returned_quantity FROM order_items WHERE id=?`, itemID).Scan(&returned); err != nil || returned != 1 {
		t.Fatalf("returned_quantity=(%d,%v), want 1", returned, err)
	}
	if err := database.QueryRowContext(ctx, `SELECT returned_quantity FROM order_items WHERE id=?`, foreignItemID).Scan(&returned); err != nil || returned != 0 {
		t.Fatalf("foreign Sub returned_quantity=(%d,%v), want 0", returned, err)
	}
	_, err = service.InitiateAssistedReturn(ctx, actor, orderID, consentID,
		[]AssistedReturnLine{{OrderItemID: itemID, Quantity: 1, Restock: true}}, "replay", []byte("test-evidence"), ".png", "", "")
	var problem *AssistedReturnProblem
	if !errors.As(err, &problem) || problem.Code != "crm.consent_scope_exceeded" {
		t.Fatalf("consent replay error=%v, want crm.consent_scope_exceeded", err)
	}
	var returnsCount int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM returns WHERE order_id=? AND consent_event_id=?`, orderID, consentID).Scan(&returnsCount); err != nil || returnsCount != 1 {
		t.Fatalf("return count=(%d,%v), want one after rejected replay", returnsCount, err)
	}
}
