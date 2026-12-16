package orders

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

func TestLoadItemsTreatsMissingShipmentAsNotReschedulable(t *testing.T) {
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
	defer func() { _, _ = lockConn.ExecContext(ctx, "SELECT RELEASE_LOCK(?)", lockName) }()

	var orderID, itemID int64
	err = database.QueryRowContext(ctx, `SELECT order_id, id FROM order_items
		WHERE shipment_id IS NULL ORDER BY id LIMIT 1`).Scan(&orderID, &itemID)
	if errors.Is(err, sql.ErrNoRows) {
		t.Skip("isolated test database has no order item without a shipment")
	}
	if err != nil {
		t.Fatal(err)
	}

	items, err := (&Service{Database: database}).loadItems(ctx, orderID)
	if err != nil {
		t.Fatalf("loading order items with a missing shipment failed: %v", err)
	}
	for _, item := range items {
		if item.ID == itemID {
			if item.RescheduleAllowed {
				t.Fatal("item without a shipment was marked reschedulable")
			}
			return
		}
	}
	t.Fatalf("loadItems omitted fixture item %d from order %d", itemID, orderID)
}
