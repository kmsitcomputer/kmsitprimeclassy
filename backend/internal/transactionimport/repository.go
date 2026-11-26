package transactionimport

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

var (
	ErrIdentityCollision = errors.New("import identity digest collision")
	ErrLeaseUnavailable  = errors.New("import execution lease unavailable")
)

type Repository struct {
	DB *db.DB
}

type ClaimResult struct {
	ItemID   uint64
	Created  bool
	Conflict bool
}

func nullableReference(value string) any {
	if value == "" {
		return nil
	}
	return []byte(value)
}

// ClaimIdentity registers a candidate after scope, reference history and
// confirmation have been checked. It never overwrites committed fingerprints.
func (r Repository) ClaimIdentity(ctx context.Context, tx *sql.Tx, key Identity, semantic, canonical [32]byte) (ClaimResult, error) {
	// Before allowing invoice fallback, search historical transaction identities
	// in this namespace/scope. A missing source transaction ref must not create a
	// second identity if that invoice was previously secondary evidence.
	var priorKind, priorReference sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT reference_kind,CAST(normalized_reference AS CHAR)
		FROM transaction_import_items WHERE identity_version=? AND scope_kind=? AND scope_id=?
		AND business_namespace_id=? AND (normalized_reference=? OR secondary_reference=?)
		ORDER BY id LIMIT 1 FOR UPDATE`, key.Version, key.ScopeKind, key.ScopeID, key.NamespaceID, []byte(key.Reference), nullableReference(key.Reference)).Scan(&priorKind, &priorReference)
	if err == nil {
		if key.ReferenceKind == "invoice_ref" && priorKind.Valid && priorKind.String == "transaction_ref" {
			return ClaimResult{}, ErrInvalidReference
		}
		if key.ReferenceKind == "transaction_ref" && priorKind.Valid && priorKind.String == "invoice_ref" {
			return ClaimResult{}, ErrInvalidReference
		}
		if priorReference.Valid && priorKind.String == key.ReferenceKind && priorReference.String != key.Reference {
			return ClaimResult{}, ErrInvalidReference
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return ClaimResult{}, err
	}
	digest := key.Digest()
	_, err = tx.ExecContext(ctx, `INSERT INTO transaction_import_items
 (identity_digest, identity_version, scope_kind, scope_id, business_namespace_id,
	 reference_kind, normalized_reference, secondary_reference, source_semantic_fingerprint,
	 canonical_payload_fingerprint, execution_state, execution_version)
 VALUES (?,?,?,?,?,?,?,?,?,?,'pending',0)`,
		digest[:], key.Version, key.ScopeKind, key.ScopeID, key.NamespaceID,
		key.ReferenceKind, []byte(key.Reference), nullableReference(key.SecondaryReference), semantic[:], canonical[:])
	if err != nil && !db.IsDuplicateKey(err) {
		return ClaimResult{}, err
	}
	var result ClaimResult
	result.Created = err == nil
	var stored Identity
	var storedSemantic, storedCanonical []byte
	var secondary sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT id, identity_version, scope_kind, scope_id,
	 business_namespace_id, reference_kind, CAST(normalized_reference AS CHAR),
	 CAST(secondary_reference AS CHAR),
 source_semantic_fingerprint, canonical_payload_fingerprint
 FROM transaction_import_items WHERE identity_digest=? FOR UPDATE`, digest[:]).
		Scan(&result.ItemID, &stored.Version, &stored.ScopeKind, &stored.ScopeID,
			&stored.NamespaceID, &stored.ReferenceKind, &stored.Reference, &secondary,
			&storedSemantic, &storedCanonical)
	if err != nil {
		return ClaimResult{}, err
	}
	if secondary.Valid {
		stored.SecondaryReference = secondary.String
	}
	if stored.SecondaryReference == "" {
		var priorSecondary sql.NullString
		if err := tx.QueryRowContext(ctx, "SELECT secondary_reference FROM transaction_import_items WHERE id=? FOR UPDATE", result.ItemID).Scan(&priorSecondary); err != nil {
			return ClaimResult{}, err
		}
		if priorSecondary.Valid {
			stored.SecondaryReference = priorSecondary.String
		}
	}
	if key.SecondaryReference == "" && stored.SecondaryReference != "" {
		key.SecondaryReference = stored.SecondaryReference
	}
	if stored.SecondaryReference != "" && key.SecondaryReference != "" && stored.SecondaryReference != key.SecondaryReference {
		return ClaimResult{}, ErrInvalidReference
	}
	if stored != key {
		return ClaimResult{}, ErrIdentityCollision
	}
	if !result.Created {
		if err := ValidatePriorReferenceHistory(key, &stored); err != nil {
			return ClaimResult{}, err
		}
	}
	result.Conflict = !bytes.Equal(storedSemantic, semantic[:]) || !bytes.Equal(storedCanonical, canonical[:])
	return result, nil
}

type Lease struct {
	ItemID uint64
	Owner  string
	Fence  uint64
}

// ClaimLease increments the persisted fence under the item lock. A takeover
// must reconcile the prior step before making another business effect.
func (r Repository) ClaimLease(ctx context.Context, itemID uint64, owner string, duration time.Duration) (Lease, error) {
	micros := duration.Microseconds()
	if owner == "" || micros <= 0 {
		return Lease{}, ErrLeaseUnavailable
	}
	lease := Lease{ItemID: itemID, Owner: owner}
	err := r.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE transaction_import_items
   SET execution_state='creating_order', lease_owner=?, lease_until=TIMESTAMPADD(MICROSECOND,?,UTC_TIMESTAMP(6)),
       execution_version=execution_version+1
   WHERE id=? AND execution_state IN ('ready','creating_order','retryable_failure','reconciliation_required')
   AND (lease_until IS NULL OR lease_until<=UTC_TIMESTAMP(6))`, owner, micros, itemID)
		if err := leaseUpdated(result, err); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT execution_version FROM transaction_import_items WHERE id=?`, itemID).Scan(&lease.Fence)
	})
	if err != nil {
		return Lease{}, err
	}
	return lease, nil
}

func (r Repository) RenewLease(ctx context.Context, lease Lease, duration time.Duration) error {
	if duration.Microseconds() <= 0 {
		return ErrLeaseUnavailable
	}
	result, err := r.DB.ExecContext(ctx, `UPDATE transaction_import_items
 SET lease_until=TIMESTAMPADD(MICROSECOND,?,UTC_TIMESTAMP(6))
 WHERE id=? AND lease_owner=? AND execution_version=? AND lease_until>UTC_TIMESTAMP(6)
		AND execution_state IN ('ready','creating_order')`,
		duration.Microseconds(), lease.ItemID, lease.Owner, lease.Fence)
	return leaseUpdated(result, err)
}

func leaseUpdated(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrLeaseUnavailable
	}
	return nil
}

// LockLease prevents a competing worker from taking over while an operation
// and its checkpoint are committed in the same database transaction. Callers
// must acquire this lock before a canonical effect that shares this transaction.
func (r Repository) LockLease(ctx context.Context, tx *sql.Tx, lease Lease) error {
	var id uint64
	err := tx.QueryRowContext(ctx, `SELECT id FROM transaction_import_items
 WHERE id=? AND lease_owner=? AND execution_version=?
 AND lease_until>UTC_TIMESTAMP(6) AND execution_state IN ('ready','creating_order')
 FOR UPDATE`, lease.ItemID, lease.Owner, lease.Fence).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrLeaseUnavailable
	}
	return err
}

// SaveCheckpoint writes the step cursor under the current fence. Canonical
// effects committed separately must be reconciled before recording the step.
func (r Repository) SaveCheckpoint(ctx context.Context, tx *sql.Tx, lease Lease, step string) error {
	if step == "" {
		return errors.New("import checkpoint step is required")
	}
	if err := r.LockLease(ctx, tx, lease); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE transaction_import_items
 SET step_cursor=? WHERE id=? AND execution_version=?`, step, lease.ItemID, lease.Fence)
	return err
}
