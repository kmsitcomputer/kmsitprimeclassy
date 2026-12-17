package api

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

func TestSelfOrderAllowedReadsLiveSalesSettingAndDefaultsOn(t *testing.T) {
	envPath := os.Getenv("GO_ENV_FILE")
	if envPath == "" {
		envPath = filepath.Join("..", "..", ".env")
	}
	if _, err := os.Stat(envPath); err != nil {
		t.Skip("isolated test database unavailable")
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
		t.Skipf("isolated DB unavailable: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	ctx := context.Background()
	var acquired sql.NullInt64
	if err := database.QueryRowContext(ctx, "SELECT GET_LOCK('primeclassy:testrun:primeclassy_testing',0)").Scan(&acquired); err != nil || !acquired.Valid || acquired.Int64 != 1 {
		t.Skip("test database is already in use")
	}
	defer func() {
		_, _ = database.ExecContext(ctx, "SELECT RELEASE_LOCK('primeclassy:testrun:primeclassy_testing')")
	}()
	consumer, err := auth.FindUserByID(ctx, database, 17)
	if err != nil {
		t.Fatalf("load seeded Sales-network consumer: %v", err)
	}
	var original sql.NullString
	err = database.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`='checkout'", selfOrderSales).Scan(&original)
	hadOriginal := err == nil
	if err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if hadOriginal {
			_, _ = database.ExecContext(context.Background(), "UPDATE settings SET value=? WHERE `key`=? AND `group`='checkout'", original.String, selfOrderSales)
		} else {
			_, _ = database.ExecContext(context.Background(), "DELETE FROM settings WHERE `key`=? AND `group`='checkout'", selfOrderSales)
		}
	})
	if _, err := database.ExecContext(ctx, "DELETE FROM settings WHERE `key`=? AND `group`='checkout'", selfOrderSales); err != nil {
		t.Fatal(err)
	}
	server := &Server{database: database}
	if allowed, err := selfOrderAllowed(ctx, server, consumer); err != nil || !allowed {
		t.Fatalf("missing setting must default on: allowed=%v err=%v", allowed, err)
	}
	if _, err := database.ExecContext(ctx, "INSERT INTO settings (`key`,value,`group`,is_public,created_at,updated_at) VALUES (?, '0','checkout',0,UTC_TIMESTAMP(),UTC_TIMESTAMP()) ON DUPLICATE KEY UPDATE value='0',`group`='checkout',is_public=0", selfOrderSales); err != nil {
		t.Fatal(err)
	}
	if allowed, err := selfOrderAllowed(ctx, server, consumer); err != nil || allowed {
		t.Fatalf("Sales network setting OFF must deny self-order: allowed=%v err=%v", allowed, err)
	}
}
