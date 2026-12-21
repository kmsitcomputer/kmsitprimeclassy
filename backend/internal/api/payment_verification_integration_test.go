package api

// Payment lifecycle on database rows (Owner remediation 2026-12-21, "urgent payment verification & evidence"):
//   - proof upload → Keuangan verify settles the order exactly once even when two Keuangan officers verify at the same time;
//   - a retry after the order is paid is refused and changes nothing;
//   - reject → re-upload → verify works on the same transaction (one transaction, one verification row);
//   - evidence files are served only to the people who can see the order (own-Agent Keuangan, Super Admin, uploader chain),
//     never to another Agent's Keuangan — and an evidence file that exists on disk is readable (the private-disk path round-trips).

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/media"
	"github.com/kmsitcomputer/primeclassy-go/internal/orders"
)

func TestPaymentVerificationLifecycleIsExactlyOnce(t *testing.T) {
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
	const agentA, agentB, keuA1, keuA2, keuB, salesID, konsumen = int64(774601), int64(774602), int64(774603), int64(774604), int64(774605), int64(774606), int64(774607)
	cleanup := func() {
		const orderScope = `(SELECT id FROM orders WHERE order_no LIKE 'PVL-%')`
		_, _ = database.ExecContext(ctx, `DELETE FROM media WHERE mediable_type='App\\Models\\PaymentTransaction' AND mediable_id IN (SELECT id FROM payment_transactions WHERE order_id IN `+orderScope+`)`)
		_, _ = database.ExecContext(ctx, `DELETE FROM bank_transfer_verifications WHERE payment_transaction_id IN (SELECT id FROM payment_transactions WHERE order_id IN `+orderScope+`)`)
		_, _ = database.ExecContext(ctx, `DELETE FROM activity_logs WHERE subject_id IN `+orderScope)
		_, _ = database.ExecContext(ctx, `DELETE FROM commissions WHERE order_id IN `+orderScope)
		_, _ = database.ExecContext(ctx, `DELETE FROM payment_transactions WHERE order_id IN `+orderScope)
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE order_no LIKE 'PVL-%'`)
		for _, id := range []int64{konsumen, salesID, keuB, keuA2, keuA1, agentB, agentA} {
			_, _ = database.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id)
		}
	}
	cleanup()
	t.Cleanup(cleanup)
	mk := func(id int64, slug string, agent any) {
		if _, err := database.ExecContext(ctx, `INSERT INTO users (id, role_id, agent_id, name, status, password, created_at, updated_at)
			SELECT ?, r.id, ?, 'PVL', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug=?`, id, agent, slug); err != nil {
			t.Fatal(err)
		}
	}
	mk(agentA, "agen", nil)
	mk(agentB, "agen", nil)
	mk(keuA1, "keuangan", agentA)
	mk(keuA2, "keuangan", agentA)
	mk(keuB, "keuangan", agentB)
	mk(salesID, "sales", agentA)
	mk(konsumen, "konsumen", agentA)
	var transferMethod int
	if err := database.QueryRowContext(ctx, `SELECT id FROM payment_methods WHERE code='bank_transfer'`).Scan(&transferMethod); err != nil {
		t.Skipf("no bank_transfer payment method: %v", err)
	}
	// Production shape: unpaid order stores remaining_amount 0 / paid_amount 0.
	mkOrder := func(no string) int64 {
		r, err := database.ExecContext(ctx, `INSERT INTO orders (order_no, agent_id, konsumen_id, sales_id, status, payment_status, payment_method_id,
			subtotal_amount, total_amount, paid_amount, remaining_amount, recipient_name_snapshot, recipient_phone_snapshot, address_snapshot, created_at, updated_at)
			VALUES (?, ?, ?, ?, 'diproses', 'unpaid', ?, 100, 100, 0, 0, 'R', '0800', 'Jl', NOW(), NOW())`, no, agentA, konsumen, salesID, transferMethod)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := r.LastInsertId()
		return id
	}
	svc := &orders.Service{Database: database, Messages: func(key string, _ ...string) string { return key }}
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	upload := media.Upload{Filename: "bukti.png", Content: buf.Bytes()}
	submit := func(order int64) {
		t.Helper()
		var open int
		_ = database.QueryRowContext(ctx, `SELECT COUNT(*) FROM payment_transactions WHERE order_id=? AND status='pending'`, order).Scan(&open)
		if open == 0 { // what EnsureOpenPaymentTransaction creates (its own test covers the bank-config lookup)
			if _, err := database.ExecContext(ctx, `INSERT INTO payment_transactions (order_id, payment_method_id, type, amount, status, raw_payload, created_at, updated_at)
				VALUES (?, ?, 'payment', 100, 'pending', '{"proof_target_created":true}', NOW(), NOW())`, order, transferMethod); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := svc.SubmitBankTransferProof(ctx, orders.SubmitBankTransferProofInput{OrderID: order, ActorID: salesID, ActorRole: "sales", PaidBy: "sales", Proof: upload}); err != nil {
			t.Fatalf("submit proof: %v", err)
		}
	}
	counts := func(order int64) (txs, paidTxs, verifs int, paid float64, status string) {
		_ = database.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(status='paid'),0) FROM payment_transactions WHERE order_id=?`, order).Scan(&txs, &paidTxs)
		_ = database.QueryRowContext(ctx, `SELECT COUNT(*) FROM bank_transfer_verifications WHERE payment_transaction_id IN (SELECT id FROM payment_transactions WHERE order_id=?)`, order).Scan(&verifs)
		_ = database.QueryRowContext(ctx, `SELECT paid_amount+0, payment_status FROM orders WHERE id=?`, order).Scan(&paid, &status)
		return
	}

	// 1. upload does not settle anything.
	o1 := mkOrder("PVL-1")
	submit(o1)
	if txs, paidTxs, verifs, paid, status := counts(o1); txs != 1 || paidTxs != 0 || verifs != 1 || paid != 0 || status == "paid" {
		t.Fatalf("upload must leave one pending tx and an unpaid order: txs=%d paid=%d ver=%d paid=%v %s", txs, paidTxs, verifs, paid, status)
	}

	// 2. two Keuangan officers verify the same proof at once: exactly one wins, the other is refused.
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i, actor := range []int64{keuA1, keuA2} {
		wg.Add(1)
		go func(i int, actor int64) {
			defer wg.Done()
			_, _, results[i] = svc.VerifyBankTransfer(ctx, orders.VerifyBankTransferInput{OrderID: o1, ActorID: actor, ActorRole: "keuangan", Approved: true})
		}(i, actor)
	}
	wg.Wait()
	wins := 0
	for _, e := range results {
		if e == nil {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("exactly one concurrent verification must succeed, got %d (%v)", wins, results)
	}
	if txs, paidTxs, _, paid, status := counts(o1); txs != 1 || paidTxs != 1 || paid != 100 || status != "paid" {
		t.Fatalf("after concurrent verify: txs=%d paidTxs=%d paid=%v status=%s (want 1/1/100/paid)", txs, paidTxs, paid, status)
	}
	// 3. a retry after settlement is refused and changes nothing.
	if _, _, err := svc.VerifyBankTransfer(ctx, orders.VerifyBankTransferInput{OrderID: o1, ActorID: keuA1, ActorRole: "keuangan", Approved: true}); err == nil {
		t.Fatal("verify retry on a paid order must be refused")
	}
	if _, paidTxs, _, paid, _ := counts(o1); paidTxs != 1 || paid != 100 {
		t.Fatalf("retry changed money: paidTxs=%d paid=%v", paidTxs, paid)
	}

	// 4. reject → re-upload → verify on the same transaction.
	o2 := mkOrder("PVL-2")
	submit(o2)
	reason := "Foto buram"
	if _, _, err := svc.VerifyBankTransfer(ctx, orders.VerifyBankTransferInput{OrderID: o2, ActorID: keuA1, ActorRole: "keuangan", Approved: false, RejectionReason: &reason}); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if _, paidTxs, _, paid, _ := counts(o2); paidTxs != 0 || paid != 0 {
		t.Fatalf("rejection must not pay: %d %v", paidTxs, paid)
	}
	if _, err := svc.SubmitBankTransferProof(ctx, orders.SubmitBankTransferProofInput{OrderID: o2, ActorID: salesID, ActorRole: "sales", PaidBy: "sales", Proof: upload}); err != nil {
		t.Fatalf("re-upload after rejection: %v", err)
	}
	if _, _, err := svc.VerifyBankTransfer(ctx, orders.VerifyBankTransferInput{OrderID: o2, ActorID: keuA2, ActorRole: "keuangan", Approved: true}); err != nil {
		t.Fatalf("verify re-uploaded proof: %v", err)
	}
	if txs, paidTxs, verifs, paid, status := counts(o2); txs != 1 || paidTxs != 1 || verifs != 1 || paid != 100 || status != "paid" {
		t.Fatalf("reject/re-upload/verify: txs=%d paidTxs=%d verifs=%d paid=%v %s", txs, paidTxs, verifs, paid, status)
	}

	// 5. evidence on a historical paid payment is served to Keuangan of the same Agent and Super Admin, not to another Agent's Keuangan.
	o3 := mkOrder("PVL-3")
	if _, err := database.ExecContext(ctx, `INSERT INTO payment_transactions (order_id, payment_method_id, type, amount, status, raw_payload, created_at, updated_at)
		VALUES (?, ?, 'payment', 100, 'paid', '{"note":"historical_administrative_import"}', NOW(), NOW())`, o3, transferMethod); err != nil {
		t.Fatal(err)
	}
	_, _ = database.ExecContext(ctx, `UPDATE orders SET paid_amount=100, payment_status='paid' WHERE id=?`, o3)
	ev, err := svc.AttachPaymentEvidence(ctx, orders.AttachEvidenceInput{OrderID: o3, ActorID: salesID, ActorRole: "sales", Proof: upload})
	if err != nil {
		t.Fatalf("attach evidence: %v", err)
	}
	mediaID, _ := ev["id"].(int64)
	if mediaID == 0 {
		var m int64
		_ = database.QueryRowContext(ctx, `SELECT id FROM media WHERE collection='payment_evidence' AND mediable_id IN (SELECT id FROM payment_transactions WHERE order_id=?)`, o3).Scan(&m)
		mediaID = m
	}
	s := &Server{database: database}
	a, b := agentA, agentB
	serve := func(u *auth.User) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req = req.WithContext(withState(req.Context(), &requestState{User: u, Locale: "id"}))
		s.servePaymentEvidence(rec, req, o3, mediaID)
		return rec.Code
	}
	if got := serve(&auth.User{ID: keuA1, Role: "keuangan", AgentID: &a}); got != http.StatusOK {
		t.Fatalf("Keuangan of the same Agent must open the evidence, got %d", got)
	}
	if got := serve(&auth.User{ID: 1, Role: "super_admin"}); got != http.StatusOK {
		t.Fatalf("Super Admin must open the evidence, got %d", got)
	}
	if got := serve(&auth.User{ID: keuB, Role: "keuangan", AgentID: &b}); got != http.StatusNotFound {
		t.Fatalf("another Agent's Keuangan must not open the evidence, got %d", got)
	}
}
