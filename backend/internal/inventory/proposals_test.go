package inventory

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

func TestProposalSettlementMutationArgumentsMatchProductAndVariationQueries(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target Target
		id     int64
	}{
		{name: "product", target: ProductTarget(11), id: 11},
		{name: "variation", target: VariationTarget(22), id: 22},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := targetMutationArgs(3, 10, tc.target)
			if len(args) != 3 {
				t.Fatalf("mutation args: got %d want 3", len(args))
			}
			if got, ok := args[2].(int64); !ok || got != tc.id {
				t.Fatalf("target ID arg = %#v, want %d", args[2], tc.id)
			}
			for _, query := range []string{
				`UPDATE warehouse_stocks SET quantity = quantity - ? WHERE agent_id = ? AND ` + targetClauseRaw(tc.target),
				`UPDATE warehouse_stocks SET quantity = quantity + ? WHERE agent_id = ? AND ` + targetClauseRaw(tc.target),
				decrementReservation(tc.target),
			} {
				if got := strings.Count(query, "?"); got != len(args) {
					t.Errorf("query placeholder count %d != mutation arg count %d: %s", got, len(args), query)
				}
			}
		})
	}
}

func TestStockMovementTargetUsesExclusiveProductOrVariationID(t *testing.T) {
	for _, tc := range []struct {
		name          string
		target        Target
		wantProduct   any
		wantVariation any
	}{
		{name: "product", target: ProductTarget(11), wantProduct: int64(11)},
		{name: "variation", target: VariationTarget(22), wantVariation: int64(22)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			productID, variationID := stockMovementTarget(tc.target)
			if productID != tc.wantProduct || variationID != tc.wantVariation {
				t.Fatalf("movement target = (%#v, %#v), want (%#v, %#v)",
					productID, variationID, tc.wantProduct, tc.wantVariation)
			}
		})
	}
}

func TestSerializeProductPreservesNullDescriptions(t *testing.T) {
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
	fixture := "imp011-null-description-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	result, err := database.ExecContext(ctx, `INSERT INTO products
		(name, slug, sku, description, short_description, base_price, status, created_at, updated_at)
		VALUES (?, ?, ?, NULL, NULL, 1, 'active', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`,
		"IMP011 null description fixture", fixture, fixture)
	if err != nil {
		t.Fatal(err)
	}
	productID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM products WHERE id = ?`, productID)
	})

	product, err := serializeProduct(ctx, database, productID, false)
	if err != nil {
		t.Fatalf("serialize product with NULL descriptions: %v", err)
	}
	for _, field := range []string{"description", "short_description"} {
		value, ok := product[field]
		if !ok {
			t.Errorf("serialized product omits %q", field)
			continue
		}
		if value != nil {
			t.Errorf("serialized %q = %#v, want JSON null", field, value)
		}
	}
}
