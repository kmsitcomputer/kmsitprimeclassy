package orders

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

// TestLoadOrderForReadIncludesBankTransferVerification is an integration regression for the order detail
// resource used by the browser payment review flow. It exercises a real test DB row created by the payment
// workflow; with only the stock fixtures loaded, there is no verification row and the test skips.
func TestLoadOrderForReadIncludesBankTransferVerification(t *testing.T) {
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
	var acquired sql.NullInt64
	if err := lockConn.QueryRowContext(ctx, `SELECT GET_LOCK('primeclassy:testrun:primeclassy_testing',0)`).Scan(&acquired); err != nil {
		t.Fatal(err)
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		t.Fatal("test database is already owned by another runner")
	}
	defer func() {
		_, _ = lockConn.ExecContext(ctx, `SELECT RELEASE_LOCK('primeclassy:testrun:primeclassy_testing')`)
	}()

	var orderID int64
	err = database.QueryRowContext(ctx, `SELECT o.id
		FROM orders o
		JOIN payment_transactions pt ON pt.order_id=o.id AND pt.type='payment'
		JOIN bank_transfer_verifications btv ON btv.payment_transaction_id=pt.id
		ORDER BY o.id DESC LIMIT 1`).Scan(&orderID)
	if err == sql.ErrNoRows {
		t.Skip("no test order with a bank-transfer verification; create one through the isolated payment workflow")
	}
	if err != nil {
		t.Fatal(err)
	}

	service := &Service{Database: database, AppKey: cfg.AppKey, Shipping: cfg.Shipping}
	loaded, err := service.LoadOrderForRead(ctx, orderID, true)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Payment == nil {
		t.Fatal("order detail omitted its payment transaction")
	}
	if loaded.Payment.Verification == nil {
		t.Fatal("order detail omitted the bank-transfer verification relation")
	}
	if loaded.Payment.Verification.Status == "" {
		t.Fatal("bank-transfer verification status is empty")
	}
}
