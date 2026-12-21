package orders

// Universal payment proof (Owner decision 2026-12-21): every order — old, new, historical, imported, CRM, consumer,
// COD or transfer — must be able to receive a payment proof from the roles that may act on it.
//
// Three distinct operations, never conflated:
//   - submitting a proof against an OPEN payment transaction (SubmitBankTransferProof / SubmitCodPaymentProof);
//   - EnsureOpenPaymentTransaction: guarantees such a transaction exists before the proof is stored (atomic, locked,
//     idempotent) — it records NO money and moves no status;
//   - AttachPaymentEvidence: adds a file to a payment that is ALREADY recorded as paid but has no proof (historical /
//     imported). It never touches amounts, order/transaction status, verification rows, ledger or commission.
// Uploading a proof is never a verification: only Keuangan/Super Admin settle (unchanged).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kmsitcomputer/primeclassy-go/internal/media"
	"github.com/kmsitcomputer/primeclassy-go/internal/money"
)

const evidenceMediaCollection = "payment_evidence"
const paymentTransactionMorph = "App\\Models\\PaymentTransaction"

// EnsureOpenPaymentTransaction makes sure an order that still owes money and pays by bank transfer or COD has an open
// regular payment transaction to attach a proof to. It is a no-op when one exists, when the order is cancelled/paid,
// when nothing is owed, or for other methods (DP/gateway have their own creation paths). The check and the insert
// happen under the order row lock, so concurrent callers create at most one row.
func (s *Service) EnsureOpenPaymentTransaction(ctx context.Context, orderID, actorID int64) error {
	return s.Database.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		order, err := s.lockOrderForPayment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if order.Status == "dibatalkan" || order.PaymentStatus == "paid" || order.PaymentType == nil || order.PaymentMethodID == nil {
			return nil
		}
		code := ""
		if order.PaymentCode != nil {
			code = *order.PaymentCode
		}
		isCod := *order.PaymentType == "cod"
		if !isCod && !(*order.PaymentType == "manual" && code == "bank_transfer") {
			return nil
		}
		var open int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM payment_transactions
			WHERE order_id = ? AND type IN ('payment','additional_payment')
			AND status NOT IN ('paid','cancelled','refunded')`, orderID).Scan(&open); err != nil {
			return err
		}
		if open > 0 {
			return nil
		}
		remaining, err := s.regularRemaining(ctx, tx, order)
		if err != nil {
			return err
		}
		if remaining <= 0 {
			return nil
		}
		payload := map[string]any{"note": "proof_target_created", "created_by_user_id": actorID}
		methodID := *order.PaymentMethodID
		if isCod {
			payload["note"] = "cash_on_delivery"
			payload["proof_target_created"] = true
		} else {
			id, config, cerr := s.bankTransferConfig(ctx, tx, order.AgentID)
			if cerr != nil {
				return cerr
			}
			methodID = id
			payload["bank_name"] = config["bank_name"]
			payload["account_name"] = config["account_name"]
			payload["account_number"] = config["account_number"]
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO payment_transactions
			(order_id, payment_method_id, type, amount, status, raw_payload, created_at, updated_at)
			VALUES (?, ?, 'payment', ?, 'pending', ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
			orderID, methodID, money.String(remaining), string(raw)); err != nil {
			return err
		}
		return logActivity(ctx, tx, actorID, orderID, "payment.proof_target_created", map[string]any{
			"amount": money.String(remaining), "payment_method": code,
		}, s.IP, s.UserAgent)
	})
}

// AttachEvidenceInput is POST /orders/{order}/payment/evidence.
type AttachEvidenceInput struct {
	OrderID              int64
	PaymentTransactionID int64 // 0 = the newest paid transaction that has no proof yet
	ActorID              int64
	ActorRole            string
	Proof                media.Upload
}

// EvidenceCandidateID returns the newest PAID manual/COD transaction of the order that has no proof of any kind
// (no transfer verification file, no COD proof, no earlier evidence), or 0.
func (s *Service) EvidenceCandidateID(ctx context.Context, q querier, orderID int64) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT pt.id FROM payment_transactions pt
		JOIN payment_methods pm ON pm.id = pt.payment_method_id
		WHERE pt.order_id = ? AND pt.status = 'paid' AND pt.type IN ('payment','additional_payment')
		AND pm.type IN ('manual','cod')
		AND NOT EXISTS (SELECT 1 FROM bank_transfer_verifications v WHERE v.payment_transaction_id = pt.id
			AND v.proof_image_path IS NOT NULL AND v.proof_image_path <> '')
		AND NOT EXISTS (SELECT 1 FROM cod_payment_proofs c WHERE c.payment_transaction_id = pt.id AND c.proof_media_id IS NOT NULL)
		AND NOT EXISTS (SELECT 1 FROM media m WHERE m.mediable_type = ? AND m.mediable_id = pt.id AND m.collection = ?)
		ORDER BY pt.id DESC LIMIT 1`, orderID, paymentTransactionMorph, evidenceMediaCollection).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// AttachPaymentEvidence stores a proof image for an already-recorded payment. Money, statuses, verification rows,
// ledger and commission are not touched; the file lives on the private disk and is served only through the
// authorised evidence route.
func (s *Service) AttachPaymentEvidence(ctx context.Context, in AttachEvidenceInput) (map[string]any, error) {
	var result map[string]any
	err := s.Database.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		order, err := s.lockOrderForPayment(ctx, tx, in.OrderID)
		if err != nil {
			return err
		}
		if order.Status == "dibatalkan" {
			return &Problem{Status: 422, Message: s.Messages("payment.proof_locked")}
		}
		target := in.PaymentTransactionID
		if target == 0 {
			if target, err = s.EvidenceCandidateID(ctx, tx, in.OrderID); err != nil {
				return err
			}
		} else {
			cand, cerr := s.EvidenceCandidateID(ctx, tx, in.OrderID)
			if cerr != nil {
				return cerr
			}
			var owner int64
			if err := tx.QueryRowContext(ctx, `SELECT order_id FROM payment_transactions WHERE id = ?`, target).Scan(&owner); err != nil || owner != in.OrderID {
				return ErrOrderNotFound
			}
			if cand == 0 {
				target = 0
			}
			// an explicit id must be eligible itself (paid, manual/cod, no proof yet)
			var ok int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM payment_transactions pt
				JOIN payment_methods pm ON pm.id = pt.payment_method_id
				WHERE pt.id = ? AND pt.status = 'paid' AND pm.type IN ('manual','cod')
				AND NOT EXISTS (SELECT 1 FROM bank_transfer_verifications v WHERE v.payment_transaction_id = pt.id AND v.proof_image_path IS NOT NULL AND v.proof_image_path <> '')
				AND NOT EXISTS (SELECT 1 FROM cod_payment_proofs c WHERE c.payment_transaction_id = pt.id AND c.proof_media_id IS NOT NULL)
				AND NOT EXISTS (SELECT 1 FROM media m WHERE m.mediable_type = ? AND m.mediable_id = pt.id AND m.collection = ?)`,
				target, paymentTransactionMorph, evidenceMediaCollection).Scan(&ok); err != nil {
				return err
			}
			if ok == 0 {
				target = 0
			}
		}
		if target == 0 {
			return &Problem{Status: 422, Message: s.Messages("payment.order_not_awaiting_proof")}
		}
		// Lock the transaction row so two concurrent uploads cannot both attach.
		var lockedID int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM payment_transactions WHERE id = ? FOR UPDATE`, target).Scan(&lockedID); err != nil {
			return err
		}
		if again, err := s.EvidenceCandidateID(ctx, tx, in.OrderID); err != nil {
			return err
		} else if again != target && in.PaymentTransactionID == 0 {
			target = again
		}
		var present int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM media WHERE mediable_type = ? AND mediable_id = ? AND collection = ?`,
			paymentTransactionMorph, target, evidenceMediaCollection).Scan(&present); err != nil {
			return err
		}
		if present > 0 {
			return &Problem{Status: 422, Message: s.Messages("payment.proof_locked")}
		}
		extension, err := media.Validate("cod_payment_proof", in.Proof)
		if err != nil {
			return err
		}
		path, err := storePrivateUpload("payments/evidence", in.Proof, extension)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO media
			(disk, path, collection, original_filename, mime_type, extension, size, mediable_type, mediable_id, created_by, created_at, updated_at)
			VALUES ('local', ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
			path, evidenceMediaCollection, in.Proof.Filename, mimeExtensionToType(extension), extension, len(in.Proof.Content),
			paymentTransactionMorph, target, in.ActorID)
		if err != nil {
			_ = os.Remove(filepath.Join(privateDiskRoot(), filepath.FromSlash(path)))
			return err
		}
		mediaID, _ := res.LastInsertId()
		if err := logActivity(ctx, tx, in.ActorID, order.ID, "payment.evidence_attached", map[string]any{
			"actor_role": in.ActorRole, "payment_transaction_id": target, "media_id": mediaID,
		}, s.IP, s.UserAgent); err != nil {
			return err
		}
		result = map[string]any{"id": mediaID, "payment_transaction_id": target, "url": fmt.Sprintf("/api/v1/orders/%d?payment_evidence_id=%d", in.OrderID, mediaID)}
		return nil
	})
	return result, err
}

func mimeExtensionToType(ext string) string {
	switch strings.ToLower(ext) {
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	default:
		return "image/jpeg"
	}
}

// PaymentEvidenceForOrder lists the evidence files of an order's transactions (newest last).
func (s *Service) PaymentEvidenceForOrder(ctx context.Context, orderID int64) ([]map[string]any, error) {
	rows, err := s.Database.QueryContext(ctx, `SELECT m.id, m.mediable_id, m.created_at, COALESCE(u.name,''), COALESCE(r.slug,'')
		FROM media m JOIN payment_transactions pt ON pt.id = m.mediable_id
		LEFT JOIN users u ON u.id = m.created_by LEFT JOIN roles r ON r.id = u.role_id
		WHERE m.mediable_type = ? AND m.collection = ? AND pt.order_id = ? ORDER BY m.id`,
		paymentTransactionMorph, evidenceMediaCollection, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, txID int64
		var created sql.NullTime
		var name, role string
		if err := rows.Scan(&id, &txID, &created, &name, &role); err != nil {
			return nil, err
		}
		item := map[string]any{"id": id, "payment_transaction_id": txID, "url": fmt.Sprintf("/api/v1/orders/%d?payment_evidence_id=%d", orderID, id),
			"uploaded_by": map[string]any{"name": name, "role": role}, "uploaded_at": nil}
		if created.Valid {
			item["uploaded_at"] = renderTimePtr(&created.Time)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// EvidenceFile is the minimum the serving route needs.
type EvidenceFile struct {
	Path      string
	OrderID   int64
	AgentID   int64
	Konsumen  *int64
	MediaType string
}

// LoadEvidenceFile resolves an evidence media id to its file and owning order (scope-free, like LoadProofFile).
func (s *Service) LoadEvidenceFile(ctx context.Context, mediaID int64) (*EvidenceFile, error) {
	var f EvidenceFile
	var konsumen sql.NullInt64
	err := s.Database.QueryRowContext(ctx, `SELECT m.path, m.mime_type, o.id, o.agent_id, o.konsumen_id
		FROM media m JOIN payment_transactions pt ON pt.id = m.mediable_id
		JOIN orders o ON o.id = pt.order_id
		WHERE m.id = ? AND m.collection = ? AND m.mediable_type = ?`,
		mediaID, evidenceMediaCollection, paymentTransactionMorph).Scan(&f.Path, &f.MediaType, &f.OrderID, &f.AgentID, &konsumen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrOrderNotFound
	}
	if err != nil {
		return nil, err
	}
	f.Konsumen = nullIntPtr(konsumen)
	return &f, nil
}

// AbsolutePath is the private-disk location of the file.
func (f *EvidenceFile) AbsolutePath() string {
	return filepath.Join(privateDiskRoot(), filepath.FromSlash(f.Path))
}
