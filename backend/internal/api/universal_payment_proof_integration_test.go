package api

// Universal Payment Proof (Owner decision 2026-12-21), verified on database rows:
//   - an order that owes money but has NO open payment transaction is offered the form, and EnsureOpenPaymentTransaction
//     creates exactly one pending transaction (second call is a no-op);
//   - a payment already recorded as PAID without a proof file (historical/imported) accepts evidence, which changes
//     no amount, no status, no verification row, and is refused a second time;
//   - evidence access follows order access (other Agent / unrelated Sales: no).

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/media"
	"github.com/kmsitcomputer/primeclassy-go/internal/orders"
)

func TestUniversalPaymentProofCreationAndEvidence(t *testing.T) {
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
	const agentA, agentB, konsumen, salesID, otherSales = int64(774501), int64(774502), int64(774503), int64(774504), int64(774505)
	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM media WHERE collection='payment_evidence' AND mediable_id IN (SELECT id FROM payment_transactions WHERE order_id IN (SELECT id FROM orders WHERE order_no LIKE 'UPP-%'))`)
		_, _ = database.ExecContext(ctx, `DELETE FROM activity_logs WHERE subject_id IN (SELECT id FROM orders WHERE order_no LIKE 'UPP-%')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM payment_transactions WHERE order_id IN (SELECT id FROM orders WHERE order_no LIKE 'UPP-%')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE order_no LIKE 'UPP-%'`)
		for _, id := range []int64{otherSales, salesID, konsumen, agentB, agentA} {
			_, _ = database.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id)
		}
	}
	cleanup()
	t.Cleanup(cleanup)
	mk := func(id int64, slug string, agent, salesRef any) {
		if _, err := database.ExecContext(ctx, `INSERT INTO users (id, role_id, agent_id, sales_id, name, status, password, created_at, updated_at)
			SELECT ?, r.id, ?, ?, 'UPP', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug=?`, id, agent, salesRef, slug); err != nil {
			t.Fatal(err)
		}
	}
	mk(agentA, "agen", nil, nil)
	mk(agentB, "agen", nil, nil)
	mk(salesID, "sales", agentA, nil)
	mk(otherSales, "sales", agentA, nil)
	mk(konsumen, "konsumen", agentA, salesID)

	// Production shape: stored remaining_amount 0, paid_amount 0 on an unpaid order.
	mkOrder := func(no, pay string, paid, methodID int) int64 {
		r, err := database.ExecContext(ctx, `INSERT INTO orders (order_no, agent_id, konsumen_id, sales_id, status, payment_status, payment_method_id,
			subtotal_amount, total_amount, paid_amount, remaining_amount, recipient_name_snapshot, recipient_phone_snapshot, address_snapshot, created_at, updated_at)
			VALUES (?, ?, ?, ?, 'diproses', ?, ?, 100, 100, ?, 0, 'R', '0800', 'Jl', NOW(), NOW())`, no, agentA, konsumen, salesID, pay, methodID, paid)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := r.LastInsertId()
		return id
	}
	noTx := mkOrder("UPP-1", "unpaid", 0, 2) // COD, no payment transaction at all
	historical := mkOrder("UPP-2", "paid", 100, 2)
	res, err := database.ExecContext(ctx, `INSERT INTO payment_transactions (order_id, payment_method_id, type, amount, status, paid_at, created_at, updated_at)
		VALUES (?, 2, 'payment', 100, 'paid', NOW(), NOW(), NOW())`, historical)
	if err != nil {
		t.Fatal(err)
	}
	histTx, _ := res.LastInsertId()

	s := &Server{database: database}
	a := agentA
	b := agentB
	sales := &auth.User{ID: salesID, Role: "sales", AgentID: &a}
	other := &auth.User{ID: otherSales, Role: "sales", AgentID: &a}
	req := func() *httptest.ResponseRecorder { return nil }
	_ = req
	actions := func(u *auth.User, id int64) map[string]any {
		return s.paymentActions(httptest.NewRequest("GET", "/", nil), u, id)
	}

	// 1. no transaction yet: form offered; Ensure creates exactly one pending tx, then is a no-op.
	if got := actions(sales, noTx); got["can_submit_proof"] != true || got["proof_kind"] != "cod" {
		t.Fatalf("no-transaction COD order must offer the COD form, got %v", got)
	}
	svc := &orders.Service{Database: database, Messages: func(key string, _ ...string) string { return key }}
	for i := 0; i < 3; i++ {
		if err := svc.EnsureOpenPaymentTransaction(ctx, noTx, salesID); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	var amount, status string
	_ = database.QueryRowContext(ctx, `SELECT COUNT(*), MAX(CAST(amount AS CHAR)), MAX(status) FROM payment_transactions WHERE order_id=?`, noTx).Scan(&n, &amount, &status)
	if n != 1 || amount != "100.00" || status != "pending" {
		t.Fatalf("Ensure must create exactly one pending 100.00 transaction, got n=%d amount=%s status=%s", n, amount, status)
	}
	var paid float64
	var pstatus string
	_ = database.QueryRowContext(ctx, `SELECT paid_amount+0, payment_status FROM orders WHERE id=?`, noTx).Scan(&paid, &pstatus)
	if paid != 0 || pstatus != "unpaid" {
		t.Fatalf("creating the proof target must not record money or change status: paid=%v status=%s", paid, pstatus)
	}

	if id, err := svc.EvidenceCandidateID(ctx, database, historical); err != nil || id != histTx {
		t.Fatalf("EvidenceCandidateID = %d, %v; want %d", id, err, histTx)
	}
	// 2. historical paid payment without a proof file: evidence allowed, for the right people only.
	got := actions(sales, historical)
	if got["can_attach_evidence"] != true || got["evidence_transaction_id"] != histTx || got["can_submit_proof"] != false {
		t.Fatalf("paid order lacking proof: want evidence only, got %v", got)
	}
	if actions(other, historical)["can_attach_evidence"] != false {
		t.Fatal("unrelated Sales must not be offered evidence upload")
	}
	if actions(&auth.User{ID: agentB, Role: "agen", AgentID: &b}, historical)["can_attach_evidence"] != false {
		t.Fatal("another Agent must not be offered evidence upload")
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	upload := media.Upload{Filename: "bukti.png", Content: buf.Bytes()}
	ev, err := svc.AttachPaymentEvidence(ctx, orders.AttachEvidenceInput{OrderID: historical, ActorID: salesID, ActorRole: "sales", Proof: upload})
	if err != nil {
		t.Fatalf("attach evidence: %v", err)
	}
	if ev["payment_transaction_id"] != histTx {
		t.Fatalf("evidence attached to wrong transaction: %v", ev)
	}
	// nothing financial moved
	var txStatus, txAmount, oStatus string
	var oPaid float64
	_ = database.QueryRowContext(ctx, `SELECT status, CAST(amount AS CHAR) FROM payment_transactions WHERE id=?`, histTx).Scan(&txStatus, &txAmount)
	_ = database.QueryRowContext(ctx, `SELECT payment_status, paid_amount+0 FROM orders WHERE id=?`, historical).Scan(&oStatus, &oPaid)
	var verifications, codProofs, txCount int
	_ = database.QueryRowContext(ctx, `SELECT COUNT(*) FROM bank_transfer_verifications WHERE payment_transaction_id=?`, histTx).Scan(&verifications)
	_ = database.QueryRowContext(ctx, `SELECT COUNT(*) FROM cod_payment_proofs WHERE payment_transaction_id=?`, histTx).Scan(&codProofs)
	_ = database.QueryRowContext(ctx, `SELECT COUNT(*) FROM payment_transactions WHERE order_id=?`, historical).Scan(&txCount)
	if txStatus != "paid" || txAmount != "100.00" || oStatus != "paid" || oPaid != 100 || verifications != 0 || codProofs != 0 || txCount != 1 {
		t.Fatalf("evidence changed financial state: tx %s/%s order %s/%v ver=%d cod=%d txs=%d", txStatus, txAmount, oStatus, oPaid, verifications, codProofs, txCount)
	}
	// no longer offered; a second attach is refused (no duplicate / replacement of existing evidence)
	if actions(sales, historical)["can_attach_evidence"] != false {
		t.Fatal("evidence must not be offered again once attached")
	}
	if _, err := svc.AttachPaymentEvidence(ctx, orders.AttachEvidenceInput{OrderID: historical, ActorID: salesID, ActorRole: "sales", Proof: upload}); err == nil {
		t.Fatal("second evidence upload must be refused")
	}
	list, err := svc.PaymentEvidenceForOrder(ctx, historical)
	if err != nil || len(list) != 1 {
		t.Fatalf("evidence list: %v %v", list, err)
	}
	// invalid content is refused and stores nothing
	if _, err := svc.AttachPaymentEvidence(ctx, orders.AttachEvidenceInput{OrderID: noTx, ActorID: salesID, ActorRole: "sales", Proof: media.Upload{Filename: "x.png", Content: []byte("not an image")}}); err == nil {
		t.Fatal("non-image must be refused")
	}
}
