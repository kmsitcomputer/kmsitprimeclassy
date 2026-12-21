package api

import (
	"context"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

// paymentActions must agree with the upload endpoints' own policy: attributed Sales/Korsal of the CRM order may
// attach proof while a payment is awaiting one; unrelated users, settled/cancelled orders and an already
// submitted proof may not.
func TestPaymentActionsMatchTheUploadPolicy(t *testing.T) {
	envPath := os.Getenv("GO_ENV_FILE")
	if envPath == "" {
		t.Skip("GO_ENV_FILE required")
	}
	cfg, err := config.Load(config.FileGetter(envPath))
	if err != nil || cfg.Env != config.EnvTesting || !config.IsTestingDatabase(cfg.DB.Database) {
		t.Fatal("requires isolated testing database")
	}
	database, err := db.Open(context.Background(), cfg.DB)
	if err != nil {
		t.Skipf("db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()
	const agentA, korsalID, salesID, otherK = int64(774101), int64(774102), int64(774103), int64(774104)
	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM payment_transactions WHERE order_id IN (SELECT id FROM orders WHERE order_no LIKE 'PAY-ACT-%')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE order_no LIKE 'PAY-ACT-%'`)
		_, _ = database.ExecContext(ctx, `DELETE FROM crm_customers WHERE agent_id=?`, agentA)
		for _, id := range []int64{agentA, korsalID, salesID, otherK} {
			_, _ = database.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id)
		}
	}
	cleanup()
	t.Cleanup(cleanup)
	mkUser := func(id int64, slug string, agent any) {
		if _, err := database.ExecContext(ctx, `INSERT INTO users (id, role_id, agent_id, name, status, password, created_at, updated_at)
			SELECT ?, r.id, ?, 'PA', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug=?`, id, agent, slug); err != nil {
			t.Fatal(err)
		}
	}
	mkUser(agentA, "agen", nil)
	mkUser(korsalID, "korsal", agentA)
	mkUser(salesID, "sales", agentA)
	mkUser(otherK, "korsal", agentA)
	res, _ := database.ExecContext(ctx, `INSERT INTO crm_customers (agent_id, owner_user_id, name, phone, created_at, updated_at) VALUES (?, ?, 'C', '0811', NOW(), NOW())`, agentA, salesID)
	crm, _ := res.LastInsertId()
	mkOrder := func(no, status, pay string, remaining int, txStatus string) int64 {
		r, err := database.ExecContext(ctx, `INSERT INTO orders (order_no, agent_id, crm_customer_id, sales_id, korsal_id, status, payment_status,
			subtotal_amount, total_amount, remaining_amount, recipient_name_snapshot, recipient_phone_snapshot, address_snapshot, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 100, 100, ?, 'R', '0800', 'Jl', NOW(), NOW())`, no, agentA, crm, salesID, korsalID, status, pay, remaining)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := r.LastInsertId()
		if _, err := database.ExecContext(ctx, `INSERT INTO payment_transactions (order_id, payment_method_id, type, amount, status, created_at, updated_at)
			VALUES (?, 1, 'payment', 100, ?, NOW(), NOW())`, id, txStatus); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// Real Go-created orders store remaining_amount = 0 and paid_amount = 0 until the first money event (verified on
	// production). The previous fixtures used remaining=100, which hid the defect behind a stored value that real
	// orders never have.
	open := mkOrder("PAY-ACT-1", "diproses", "unpaid", 0, "pending")
	settled := mkOrder("PAY-ACT-2", "diproses", "paid", 0, "paid")
	cancelled := mkOrder("PAY-ACT-3", "dibatalkan", "unpaid", 0, "pending")
	// A rejected proof leaves the transaction `failed` and the order `failed`: the upload endpoint still accepts a
	// new proof for it, so the server verdict (and therefore the UI) must too.
	rejected := mkOrder("PAY-ACT-4", "diproses", "failed", 0, "failed")

	s := &Server{database: database}
	a := agentA
	check := func(name string, u *auth.User, orderID int64, want bool) {
		t.Helper()
		got := s.paymentActions(httptest.NewRequest("GET", "/", nil), u, orderID)["can_submit_proof"]
		if got != want {
			t.Errorf("%s: can_submit_proof=%v want %v", name, got, want)
		}
	}
	// Real checkout orders: COD and transfer, remaining_amount = 0 (see above) — the form must be offered.
	codOrder := mkOrder("PAY-ACT-5", "diproses", "unpaid", 0, "pending")
	if _, err := database.ExecContext(ctx, `UPDATE orders SET payment_method_id = 2 WHERE id = ?`, codOrder); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `UPDATE payment_transactions SET payment_method_id = 2 WHERE order_id = ?`, codOrder); err != nil {
		t.Fatal(err)
	}
	check("COD order with stored remaining 0", &auth.User{ID: salesID, Role: "sales", AgentID: &a}, codOrder, true)
	check("attributed Korsal", &auth.User{ID: korsalID, Role: "korsal", AgentID: &a}, open, true)
	check("attributed Sales", &auth.User{ID: salesID, Role: "sales", AgentID: &a}, open, true)
	check("unrelated Korsal", &auth.User{ID: otherK, Role: "korsal", AgentID: &a}, open, false)
	check("rejected proof can be resubmitted", &auth.User{ID: salesID, Role: "sales", AgentID: &a}, rejected, true)
	check("settled order", &auth.User{ID: salesID, Role: "sales", AgentID: &a}, settled, false)
	check("cancelled order", &auth.User{ID: salesID, Role: "sales", AgentID: &a}, cancelled, false)
}
