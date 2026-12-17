package orders

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

func TestLoadItemsUsesCanonicalVariantSKUWhenSnapshotIsMissing(t *testing.T) {
	envPath := os.Getenv("GO_ENV_FILE")
	if envPath == "" {
		envPath = filepath.Join("..", "..", ".env")
	}
	cfg, err := config.Load(config.FileGetter(envPath))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Env != config.EnvTesting || !config.IsTestingDatabase(cfg.DB.Database) {
		t.Fatalf("refusing non-testing database: env=%q database=%q", cfg.Env, cfg.DB.Database)
	}
	database, err := db.Open(context.Background(), cfg.DB)
	if err != nil {
		t.Skipf("isolated test database unavailable: %v", err)
	}
	defer database.Close()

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
	defer func() { _, _ = lockConn.ExecContext(context.Background(), "SELECT RELEASE_LOCK(?)", lockName) }()

	var agentID, productID int64
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='agen' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&agentID); err == sql.ErrNoRows {
		t.Skip("test database has no active Agent fixture")
	} else if err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRowContext(ctx, `SELECT id FROM products WHERE status='active' AND deleted_at IS NULL ORDER BY id LIMIT 1`).Scan(&productID); err == sql.ErrNoRows {
		t.Skip("test database has no active product fixture")
	} else if err != nil {
		t.Fatal(err)
	}

	suffix := fmt.Sprintf("%x", time.Now().UTC().UnixNano())
	canonicalSKU := "SKU-TEST-" + suffix
	orderNo := "SKU-T-" + suffix[:16]
	var variationID, orderID, itemID int64
	if _, err := database.ExecContext(ctx, `INSERT INTO product_variations
		(product_id,sku,price,weight_grams,is_active,created_at,updated_at) VALUES(?,'',1,1,1,UTC_TIMESTAMP(),UTC_TIMESTAMP())`, productID); err != nil {
		t.Fatal("create synthetic variant:", err)
	}
	if err := database.QueryRowContext(ctx, "SELECT LAST_INSERT_ID()").Scan(&variationID); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = database.ExecContext(context.Background(), "DELETE FROM catalog_skus WHERE owner_type='variant' AND owner_id=?", variationID)
		_, _ = database.ExecContext(context.Background(), "DELETE FROM product_variations WHERE id=?", variationID)
	}()
	if _, err := database.ExecContext(ctx, "INSERT INTO catalog_skus(sku,owner_type,owner_id) VALUES(?,'variant',?)", canonicalSKU, variationID); err != nil {
		t.Fatal("create canonical variant SKU fixture:", err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO orders
		(order_no,agent_id,subtotal_amount,total_amount,recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,created_at,updated_at)
		VALUES(?,?,0,0,'Synthetic test order','080000000000','Test only',UTC_TIMESTAMP(),UTC_TIMESTAMP())`, orderNo, agentID); err != nil {
		t.Fatal("create synthetic order:", err)
	}
	if err := database.QueryRowContext(ctx, "SELECT LAST_INSERT_ID()").Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = database.ExecContext(context.Background(), "DELETE FROM orders WHERE id=?", orderID) }()
	if _, err := database.ExecContext(ctx, `INSERT INTO order_items
		(order_id,product_id,product_variation_id,product_name_snapshot,sku_snapshot,unit_price_snapshot,subtotal_snapshot,original_quantity,fulfilled_quantity,created_at,updated_at)
		VALUES(?,?,?,'Synthetic variant',NULL,1,1,1,1,UTC_TIMESTAMP(),UTC_TIMESTAMP())`, orderID, productID, variationID); err != nil {
		t.Fatal("create synthetic order item:", err)
	}
	if err := database.QueryRowContext(ctx, "SELECT LAST_INSERT_ID()").Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	items, err := (&Service{Database: database}).loadItems(ctx, orderID)
	if err != nil {
		t.Fatal("load order items:", err)
	}
	for _, item := range items {
		if item.ID == itemID {
			if item.SKU == nil || *item.SKU != canonicalSKU {
				t.Fatalf("SKU = %#v, want canonical variant SKU %q", item.SKU, canonicalSKU)
			}
			return
		}
	}
	t.Fatalf("loadItems omitted fixture item %d from order %d", itemID, orderID)
}
