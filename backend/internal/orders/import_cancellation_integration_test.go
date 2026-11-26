package orders

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

// TestImportedCancellationRefundProjection uses a real isolated schema and a
// rolled-back transaction to verify the canonical cancellation accounting used
// by imported orders. It never writes to the application database.
func TestImportedCancellationRefundProjection(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for the dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires a dedicated *_testing schema")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	database := &db.DB{DB: conn}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	lockConn, err := database.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lockConn.Close()
	lockName := "primeclassy:testrun:" + cfg.DBName
	var acquired sql.NullInt64
	if err := lockConn.QueryRowContext(ctx, "SELECT GET_LOCK(?,0)", lockName).Scan(&acquired); err != nil {
		t.Fatal(err)
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		t.Fatal("test database is already owned by another runner")
	}
	defer func() { _, _ = lockConn.ExecContext(ctx, "SELECT RELEASE_LOCK(?)", lockName) }()

	var actorID, agentID int64
	if err := conn.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='super_admin' AND u.status='active' ORDER BY id LIMIT 1`).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRowContext(ctx, `SELECT agent_id FROM users WHERE agent_id IS NOT NULL AND status='active' ORDER BY id LIMIT 1`).Scan(&agentID); err != nil {
		t.Fatal(err)
	}

	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	cases := []struct {
		name       string
		paid       string
		wantRefund string
	}{
		{name: "unpaid", paid: "0.00", wantRefund: "0.00"},
		{name: "partially paid below billable", paid: "80.00", wantRefund: "0.00"},
		{name: "paid beyond cancelled billable amount", paid: "150.00", wantRefund: "50.00"},
	}
	service := &Service{Database: database}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orderNo := fmt.Sprintf("IC-%d-%d", time.Now().UnixNano(), i)
			res, err := tx.ExecContext(ctx, `INSERT INTO orders
				(order_no,agent_id,status,payment_status,subtotal_amount,total_amount,paid_amount,
				recipient_name_snapshot,recipient_phone_snapshot,address_snapshot,created_at,updated_at)
				VALUES (?,?,'dibatalkan','paid',100.00,100.00,?,'Synthetic Cancellation','081234567890','Synthetic address',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
				orderNo, agentID, tc.paid)
			if err != nil {
				t.Fatal(err)
			}
			orderID, err := res.LastInsertId()
			if err != nil {
				t.Fatal(err)
			}
			if err := service.finalizeCancellationFinancials(ctx, tx, orderID, actorID); err != nil {
				t.Fatal(err)
			}

			var reduction, refund string
			if err := tx.QueryRowContext(ctx, `SELECT CAST(amount AS CHAR) FROM order_sales_reductions
				WHERE order_id=? AND source_type='cancellation'`, orderID).Scan(&reduction); err != nil {
				t.Fatal(err)
			}
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT CAST(amount AS CHAR) FROM refund_obligations
				WHERE obligation_key=?), '0.00')`, fmt.Sprintf("cancel:%d", orderID)).Scan(&refund); err != nil {
				t.Fatal(err)
			}
			if reduction != "100.00" || refund != tc.wantRefund {
				t.Fatalf("cancellation reduction=%s refund=%s; want reduction=100.00 refund=%s", reduction, refund, tc.wantRefund)
			}
			if err := service.finalizeCancellationFinancials(ctx, tx, orderID, actorID); err != nil {
				t.Fatalf("idempotent financial finalization: %v", err)
			}
			var obligations int
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM refund_obligations WHERE obligation_key=?", fmt.Sprintf("cancel:%d", orderID)).Scan(&obligations); err != nil {
				t.Fatal(err)
			}
			wantCount := 0
			if tc.wantRefund != "0.00" {
				wantCount = 1
			}
			if obligations != wantCount {
				t.Fatalf("refund obligation count=%d; want %d", obligations, wantCount)
			}
		})
	}
}
