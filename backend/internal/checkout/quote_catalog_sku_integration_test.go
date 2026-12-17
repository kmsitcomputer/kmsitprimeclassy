package checkout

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

func TestResolveLineUsesCanonicalVariantSKUWhenLegacySKUColumnIsEmpty(t *testing.T) {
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

	var productID int64
	var originalHasVariations int
	err = database.QueryRowContext(ctx, `SELECT id,has_variations FROM products
		WHERE status='active' AND deleted_at IS NULL ORDER BY id LIMIT 1`).Scan(&productID, &originalHasVariations)
	if err == sql.ErrNoRows {
		t.Skip("test database has no active product fixture")
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, "UPDATE products SET has_variations=1 WHERE id=?", productID); err != nil {
		t.Fatal("prepare synthetic variation parent:", err)
	}
	defer func() {
		_, _ = database.ExecContext(context.Background(), "UPDATE products SET has_variations=? WHERE id=?", originalHasVariations, productID)
	}()

	suffix := fmt.Sprintf("%x", time.Now().UTC().UnixNano())
	sku := "SKU-TEST-" + suffix
	if _, err := database.ExecContext(ctx, `INSERT INTO product_variations
		(product_id,sku,price,weight_grams,is_active,created_at,updated_at) VALUES(?,'',1,1,1,UTC_TIMESTAMP(),UTC_TIMESTAMP())`, productID); err != nil {
		t.Fatal("create synthetic variation with empty legacy SKU:", err)
	}
	var variationID int64
	if err := database.QueryRowContext(ctx, "SELECT LAST_INSERT_ID()").Scan(&variationID); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = database.ExecContext(context.Background(), "DELETE FROM catalog_skus WHERE owner_type='variant' AND owner_id=?", variationID)
		_, _ = database.ExecContext(context.Background(), "DELETE FROM product_variations WHERE id=?", variationID)
	}()
	if _, err := database.ExecContext(ctx, "INSERT INTO catalog_skus(sku,owner_type,owner_id) VALUES(?,'variant',?)", sku, variationID); err != nil {
		t.Fatal("create canonical SKU fixture:", err)
	}

	resolved, err := (&Quoter{Database: database}).ResolveLine(ctx, QuoteLine{ProductID: productID, ProductVariationID: &variationID, Quantity: 1})
	if err != nil {
		t.Fatal("resolve catalog line:", err)
	}
	if resolved.Variation == nil || resolved.Variation.SKU == nil || *resolved.Variation.SKU != sku {
		t.Fatalf("resolved variant SKU = %#v, want canonical SKU %q", resolved.Variation, sku)
	}
}
