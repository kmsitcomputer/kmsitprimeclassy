package transactionimport

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/orders"
)

// This concurrency regression is opt-in and must use a disposable cloned schema.
// It only removes the pending synthetic event row it created before returning.
func TestConcurrentImportedCODReplayCreatesOneCanonicalPayment(t *testing.T) {
	dsn := os.Getenv("IMPORT_PAYMENT_CONCURRENCY_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_PAYMENT_CONCURRENCY_DSN to a disposable cloned *_testing schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("requires a disposable *_testing schema")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	database := &db.DB{DB: conn}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var orderID, agentID, actorID int64
	err = conn.QueryRowContext(ctx, `SELECT o.id,o.agent_id,u.id FROM orders o
		JOIN payment_methods pm ON pm.id=o.payment_method_id AND pm.type='cod'
		JOIN users u ON u.agent_id=o.agent_id AND u.status='active'
		JOIN roles r ON r.id=u.role_id AND r.slug='agen'
		WHERE o.status='diproses' AND o.payment_status='unpaid' AND o.total_amount>o.paid_amount+1
		AND NOT EXISTS (SELECT 1 FROM payment_transactions p WHERE p.order_id=o.id AND JSON_EXTRACT(p.raw_payload,'$.import_source_payment_ref') IS NOT NULL)
		ORDER BY o.id LIMIT 1`).Scan(&orderID, &agentID, &actorID)
	if err != nil {
		t.Fatalf("find synthetic COD order: %v", err)
	}
	ref := fmt.Sprintf("RACE-%d", time.Now().UTC().UnixNano())
	var createdID int64
	t.Cleanup(func() {
		if createdID != 0 {
			_, _ = conn.ExecContext(context.Background(), `DELETE FROM payment_transactions WHERE id=? AND order_id=? AND JSON_UNQUOTE(JSON_EXTRACT(raw_payload,'$.import_source_payment_ref'))=?`, createdID, orderID, ref)
		}
	})
	start := make(chan struct{})
	type response struct {
		id  int64
		err error
	}
	responses := make(chan response, 2)
	service := &orders.Service{Database: database}
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			transaction, requestErr := service.RequestImportedCODCollection(ctx, orderID, actorID, "agen", ref, 1)
			if requestErr != nil {
				responses <- response{err: requestErr}
				return
			}
			responses <- response{id: transaction.ID}
		}()
	}
	close(start)
	wg.Wait()
	close(responses)
	for result := range responses {
		if result.err != nil {
			t.Fatalf("concurrent COD event: %v", result.err)
		}
		if createdID == 0 {
			createdID = result.id
		} else if result.id != createdID {
			t.Fatalf("same source payment ref returned transactions %d and %d", createdID, result.id)
		}
	}
	var count int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM payment_transactions WHERE id=? AND order_id=? AND JSON_UNQUOTE(JSON_EXTRACT(raw_payload,'$.import_source_payment_ref'))=?`, createdID, orderID, ref).Scan(&count); err != nil || count != 1 {
		t.Fatalf("canonical payment rows=%d err=%v; want exactly one", count, err)
	}
}
