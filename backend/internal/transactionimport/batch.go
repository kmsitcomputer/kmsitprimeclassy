package transactionimport

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

var (
	ErrBatchNotFound       = errors.New("import batch not found")
	ErrBatchConflict       = errors.New("import batch conflict")
	ErrBatchNotConfirmable = errors.New("import batch is not in a confirmable state")
	ErrInvalidOccurrence   = errors.New("invalid import occurrence")
)

// BatchState is the lifecycle state of an import batch.
type BatchState string

const (
	BatchStateSourceCaptured    BatchState = "source_captured"
	BatchStateParsed            BatchState = "parsed"
	BatchStateValidated         BatchState = "validated"
	BatchStateNeedsResolution   BatchState = "needs_resolution"
	BatchStatePreviewed         BatchState = "previewed"
	BatchStateConfirmed         BatchState = "confirmed"
	BatchStateProcessing        BatchState = "processing"
	BatchStateCompleted         BatchState = "completed"
	BatchStateCompletedWithAttn BatchState = "completed_with_attention"
	BatchStateFailed            BatchState = "failed"
)

// ItemState is the lifecycle state of an import item (occurrence).
type ItemState string

const (
	ItemStatePending                ItemState = "pending"
	ItemStateReady                  ItemState = "ready"
	ItemStateCreatingOrder          ItemState = "creating_order"
	ItemStateOrderCreated           ItemState = "order_created"
	ItemStateAwaitingActor          ItemState = "awaiting_actor"
	ItemStateTargetReached          ItemState = "target_reached"
	ItemStateRetryableFailure       ItemState = "retryable_failure"
	ItemStateTerminalFailure        ItemState = "terminal_failure"
	ItemStateConflict               ItemState = "conflict"
	ItemStateReconciliationRequired ItemState = "reconciliation_required"
)

// Batch is an import session.
type Batch struct {
	ID                     uint64     `json:"id"`
	ScopeKind              string     `json:"scope_kind"`
	ScopeID                uint64     `json:"scope_id"`
	BusinessNamespaceID    string     `json:"business_namespace_id"`
	SourceMedia            string     `json:"source_media"`
	SourceProvenanceJSON   []byte     `json:"source_provenance,omitempty"`
	SourceDocumentID       *string    `json:"source_document_id,omitempty"`
	SourceRevision         *string    `json:"source_revision,omitempty"`
	RawDocumentFingerprint []byte     `json:"raw_document_fingerprint"`
	State                  BatchState `json:"state"`
	CreatedByUserID        uint64     `json:"created_by_user_id"`
	ConfirmedByUserID      *uint64    `json:"confirmed_by_user_id,omitempty"`
	SourceSnapshotID       []byte     `json:"source_snapshot_id"`
	SnapshotChecksum       []byte     `json:"snapshot_checksum"`
	NamespaceConfigVersion uint64     `json:"namespace_config_version"`
	SnapshotStorageKey     string     `json:"snapshot_storage_key"`
	CreatedAt              time.Time  `json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`
}

// Item is one import occurrence (a transaction row group).
type Item struct {
	ID                          uint64     `json:"id"`
	IdentityDigest              []byte     `json:"identity_digest"`
	IdentityVersion             uint16     `json:"identity_version"`
	ScopeKind                   string     `json:"scope_kind"`
	ScopeID                     uint64     `json:"scope_id"`
	BusinessNamespaceID         string     `json:"business_namespace_id"`
	ReferenceKind               string     `json:"reference_kind"`
	NormalizedReference         string     `json:"normalized_reference"`
	SecondaryReference          *string    `json:"secondary_reference,omitempty"`
	CanonicalPayloadFingerprint []byte     `json:"canonical_payload_fingerprint"`
	SourceSemanticFingerprint   []byte     `json:"source_semantic_fingerprint"`
	CanonicalOrderID            *uint64    `json:"canonical_order_id,omitempty"`
	ExecutionState              ItemState  `json:"execution_state"`
	ExecutionVersion            uint64     `json:"execution_version"`
	LeaseOwner                  *string    `json:"lease_owner,omitempty"`
	LeaseUntil                  *time.Time `json:"lease_until,omitempty"`
	StepCursor                  *string    `json:"step_cursor,omitempty"`
	CreatedAt                   time.Time  `json:"created_at"`
}

type BatchItem struct {
	Batch Batch  `json:"batch"`
	Items []Item `json:"items"`
}

// BatchRepository persists batches, items and events.
type BatchRepository struct {
	DB *db.DB
}

// NewBatchRepository builds a repository.
func NewBatchRepository(d *db.DB) *BatchRepository {
	return &BatchRepository{DB: d}
}

// CreateBatch persists a new batch and returns it.
func (r *BatchRepository) CreateBatch(ctx context.Context, tx *sql.Tx, b Batch) (Batch, error) {
	now := time.Now().UTC()
	result, err := tx.ExecContext(ctx, `INSERT INTO transaction_import_batches
		(scope_kind, scope_id, business_namespace_id, source_media, source_document_id,
		 source_revision, raw_document_fingerprint, source_provenance, state, created_by_user_id,
		 source_snapshot_id, snapshot_checksum, namespace_config_version,
		 snapshot_storage_key, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`,
		b.ScopeKind, b.ScopeID, b.BusinessNamespaceID, b.SourceMedia,
		ptrStrPtr(b.SourceDocumentID), ptrStrPtr(b.SourceRevision), b.RawDocumentFingerprint,
		b.SourceProvenanceJSON, b.State, b.CreatedByUserID, b.SourceSnapshotID, b.SnapshotChecksum,
		b.NamespaceConfigVersion, b.SnapshotStorageKey)
	if err != nil {
		return Batch{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Batch{}, err
	}
	b.ID = uint64(id)
	b.CreatedAt = now
	b.UpdatedAt = now
	return b, nil
}

func ptrStrPtr(s *string) interface{} {
	if s == nil {
		return nil
	}
	return *s
}

// GetBatch loads a batch by ID.
func (r *BatchRepository) GetBatch(ctx context.Context, id uint64) (*Batch, error) {
	var b Batch
	var confirmedBy sql.NullInt64
	var sourceDoc, sourceRev sql.NullString
	var snapshotID, snapshotChecksum []byte
	var createdAt, updatedAt sql.NullTime
	err := r.DB.QueryRowContext(ctx, `SELECT id, scope_kind, scope_id, business_namespace_id,
		source_media, source_document_id, source_revision, raw_document_fingerprint, source_provenance, state,
		created_by_user_id, confirmed_by_user_id, source_snapshot_id, snapshot_checksum,
		namespace_config_version, snapshot_storage_key, created_at, updated_at
		FROM transaction_import_batches WHERE id = ?`, id).
		Scan(&b.ID, &b.ScopeKind, &b.ScopeID, &b.BusinessNamespaceID, &b.SourceMedia,
			&sourceDoc, &sourceRev, &b.RawDocumentFingerprint, &b.SourceProvenanceJSON, &b.State,
			&b.CreatedByUserID, &confirmedBy, &snapshotID, &snapshotChecksum,
			&b.NamespaceConfigVersion, &b.SnapshotStorageKey, &createdAt, &updatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrBatchNotFound
		}
		return nil, err
	}
	if sourceDoc.Valid {
		b.SourceDocumentID = &sourceDoc.String
	}
	if sourceRev.Valid {
		b.SourceRevision = &sourceRev.String
	}
	if confirmedBy.Valid {
		v := uint64(confirmedBy.Int64)
		b.ConfirmedByUserID = &v
	}
	b.SourceSnapshotID = snapshotID
	b.SnapshotChecksum = snapshotChecksum
	if createdAt.Valid {
		b.CreatedAt = createdAt.Time
	}
	if updatedAt.Valid {
		b.UpdatedAt = updatedAt.Time
	}
	return &b, nil
}

// GetScopedBatch returns a batch only when its authorized scope matches. This
// deliberately collapses foreign and missing IDs into the same not-found result.
func (r *BatchRepository) GetScopedBatch(ctx context.Context, id uint64, scopeKind string, scopeID uint64) (*Batch, error) {
	b, err := r.GetBatch(ctx, id)
	if err != nil || b.ScopeKind != scopeKind || b.ScopeID != scopeID {
		return nil, ErrBatchNotFound
	}
	return b, nil
}

func (r *BatchRepository) ListScopedBatches(ctx context.Context, scopeKind string, scopeID uint64, limit int64) ([]Batch, error) {
	if limit < 1 || limit > 100 {
		limit = 100
	}
	rows, err := r.DB.QueryContext(ctx, `SELECT id,scope_kind,scope_id,business_namespace_id,source_media,source_document_id,source_revision,raw_document_fingerprint,source_provenance,state,created_by_user_id,confirmed_by_user_id,source_snapshot_id,snapshot_checksum,namespace_config_version,snapshot_storage_key,created_at,updated_at FROM transaction_import_batches WHERE scope_kind=? AND scope_id=? ORDER BY id DESC LIMIT ?`, scopeKind, scopeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Batch
	for rows.Next() {
		var b Batch
		var sourceDoc, sourceRev sql.NullString
		var confirmed sql.NullInt64
		if err := rows.Scan(&b.ID, &b.ScopeKind, &b.ScopeID, &b.BusinessNamespaceID, &b.SourceMedia, &sourceDoc, &sourceRev, &b.RawDocumentFingerprint, &b.SourceProvenanceJSON, &b.State, &b.CreatedByUserID, &confirmed, &b.SourceSnapshotID, &b.SnapshotChecksum, &b.NamespaceConfigVersion, &b.SnapshotStorageKey, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		if sourceDoc.Valid {
			b.SourceDocumentID = &sourceDoc.String
		}
		if sourceRev.Valid {
			b.SourceRevision = &sourceRev.String
		}
		if confirmed.Valid {
			id := uint64(confirmed.Int64)
			b.ConfirmedByUserID = &id
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r *BatchRepository) ListAllBatches(ctx context.Context, limit int64) ([]Batch, error) {
	if limit < 1 || limit > 100 {
		limit = 100
	}
	rows, err := r.DB.QueryContext(ctx, `SELECT id,scope_kind,scope_id,business_namespace_id,source_media,source_document_id,source_revision,raw_document_fingerprint,source_provenance,state,created_by_user_id,confirmed_by_user_id,source_snapshot_id,snapshot_checksum,namespace_config_version,snapshot_storage_key,created_at,updated_at FROM transaction_import_batches ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Batch{}
	for rows.Next() {
		var b Batch
		var sourceDoc, sourceRev sql.NullString
		var confirmed sql.NullInt64
		if err := rows.Scan(&b.ID, &b.ScopeKind, &b.ScopeID, &b.BusinessNamespaceID, &b.SourceMedia, &sourceDoc, &sourceRev, &b.RawDocumentFingerprint, &b.SourceProvenanceJSON, &b.State, &b.CreatedByUserID, &confirmed, &b.SourceSnapshotID, &b.SnapshotChecksum, &b.NamespaceConfigVersion, &b.SnapshotStorageKey, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		if sourceDoc.Valid {
			b.SourceDocumentID = &sourceDoc.String
		}
		if sourceRev.Valid {
			b.SourceRevision = &sourceRev.String
		}
		if confirmed.Valid {
			id := uint64(confirmed.Int64)
			b.ConfirmedByUserID = &id
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// FindBatchBySnapshot returns a batch only for the authorized creator and
// namespace scope. Snapshot IDs are opaque handles, not authorization tokens.
func (r *BatchRepository) FindBatchBySnapshot(ctx context.Context, sourceID string, actorID, scopeID uint64) (*Batch, error) {
	raw, err := hex.DecodeString(sourceID)
	if err != nil || len(raw) != 16 {
		return nil, ErrBatchNotFound
	}
	var id uint64
	err = r.DB.QueryRowContext(ctx, `SELECT id FROM transaction_import_batches WHERE source_snapshot_id=? AND created_by_user_id=? AND scope_id=?`, raw, actorID, scopeID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBatchNotFound
	}
	if err != nil {
		return nil, err
	}
	return r.GetBatch(ctx, id)
}

func (r *BatchRepository) FindBatchBySnapshotOwner(ctx context.Context, sourceID string, actorID uint64) (*Batch, error) {
	raw, err := hex.DecodeString(sourceID)
	if err != nil || len(raw) != 16 {
		return nil, ErrBatchNotFound
	}
	var id uint64
	err = r.DB.QueryRowContext(ctx, `SELECT id FROM transaction_import_batches WHERE source_snapshot_id=? AND created_by_user_id=?`, raw, actorID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBatchNotFound
	}
	if err != nil {
		return nil, err
	}
	return r.GetBatch(ctx, id)
}

// UpdateBatchState updates a batch's state.
func (r *BatchRepository) UpdateBatchState(ctx context.Context, tx *sql.Tx, id uint64, state BatchState) error {
	_, err := tx.ExecContext(ctx, `UPDATE transaction_import_batches
		SET state = ?, updated_at = UTC_TIMESTAMP(6) WHERE id = ?`,
		state, id)
	return err
}

// SourceOccurrence records the result of one source row group in its batch.
type SourceOccurrence struct {
	BatchID    uint64
	IdentityID *uint64
	ActorID    uint64
	EventKey   [32]byte
	Key        [32]byte
	Result     string
	Locator    json.RawMessage
}

// RecordOccurrence appends the source event in the same transaction as the
// identity claim. Conflicts and exact replays have their own occurrence rows.
func (r *BatchRepository) RecordOccurrence(ctx context.Context, tx *sql.Tx, occurrence SourceOccurrence) (uint64, error) {
	switch occurrence.Result {
	case "pending", "ready", "created", "exact_replay", "payload_conflict", "blocked", "partial", "reconciliation_required":
	default:
		return 0, ErrInvalidOccurrence
	}
	if !json.Valid(occurrence.Locator) {
		return 0, ErrInvalidOccurrence
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO transaction_import_events
   (batch_id, identity_id, actor_user_id, event_key, event_type, outcome,
    occurrence_key, occurrence_result, source_locator, created_at)
   VALUES (?, ?, ?, ?, 'source_occurrence', ?, ?, ?, ?, UTC_TIMESTAMP(6))`,
		occurrence.BatchID, occurrence.IdentityID, occurrence.ActorID, occurrence.EventKey[:],
		occurrence.Result, occurrence.Key[:], occurrence.Result, string(occurrence.Locator))
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	return uint64(id), err
}

// UpdateItemExecution records a fenced worker result and canonical order link.
// It is intentionally narrow so callers cannot rewrite identity fingerprints.
func (r *BatchRepository) UpdateItemExecution(ctx context.Context, tx *sql.Tx, lease Lease, state ItemState, orderID *uint64, step string) error {
	if state != ItemStateOrderCreated && state != ItemStateAwaitingActor && state != ItemStateTargetReached && state != ItemStateRetryableFailure && state != ItemStateTerminalFailure && state != ItemStateReconciliationRequired {
		return ErrBatchConflict
	}
	if err := (Repository{DB: r.DB}).LockLease(ctx, tx, lease); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE transaction_import_items SET execution_state=?,canonical_order_id=COALESCE(?,canonical_order_id),step_cursor=?,lease_owner=NULL,lease_until=NULL WHERE id=? AND execution_version=?`, state, orderID, step, lease.ItemID, lease.Fence)
	return err
}

func (r *BatchRepository) SetItemCanonicalFingerprint(ctx context.Context, itemID uint64, source, canonical [32]byte) error {
	result, err := r.DB.ExecContext(ctx, `UPDATE transaction_import_items SET source_semantic_fingerprint=?,canonical_payload_fingerprint=?,execution_state='ready' WHERE id=? AND execution_state IN ('pending','ready') AND canonical_order_id IS NULL`, source[:], canonical[:], itemID)
	return leaseUpdated(result, err)
}

func (r *BatchRepository) SetBatchState(ctx context.Context, batchID uint64, state BatchState) error {
	_, err := r.DB.ExecContext(ctx, `UPDATE transaction_import_batches SET state=?,updated_at=UTC_TIMESTAMP(6) WHERE id=?`, state, batchID)
	return err
}

// ConfirmBatch atomically binds the actor's confirmation to the current
// namespace version and enqueues the batch for the polling worker.
func (r *BatchRepository) ConfirmBatch(ctx context.Context, batchID, actorID uint64, eventKey [32]byte) (bool, error) {
	confirmed := false
	err := r.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var state BatchState
		var createdBy uint64
		var confirmedBy sql.NullInt64
		var scopeID, version uint64
		var namespace string
		if err := tx.QueryRowContext(ctx, `SELECT state,created_by_user_id,confirmed_by_user_id,scope_id,business_namespace_id,namespace_config_version FROM transaction_import_batches WHERE id=? FOR UPDATE`, batchID).Scan(&state, &createdBy, &confirmedBy, &scopeID, &namespace, &version); err != nil {
			return err
		}
		var priorEvent string
		if err := tx.QueryRowContext(ctx, "SELECT event_type FROM transaction_import_events WHERE event_key=?", eventKey[:]).Scan(&priorEvent); err == nil {
			if priorEvent != "batch.confirmed" || (state != BatchStateConfirmed && state != BatchStateProcessing && state != BatchStateCompleted && state != BatchStateCompletedWithAttn) {
				return ErrBatchConflict
			}
			confirmed = true
			return nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if state != BatchStatePreviewed || createdBy != actorID {
			return ErrBatchNotConfirmable
		}
		var raw string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`=? FOR UPDATE", namespaceSettingKey(namespace), NamespaceGroup).Scan(&raw); err != nil {
			return err
		}
		var cfg NamespaceConfig
		if json.Unmarshal([]byte(raw), &cfg) != nil || cfg.Status != "active" || cfg.ConfigVersion != version || cfg.ScopeID != scopeID {
			return ErrNamespaceConcurrency
		}
		var payloadCount int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(DISTINCT identity_id) FROM transaction_import_events WHERE batch_id=? AND event_type='execution.payload_prepared'`, batchID).Scan(&payloadCount); err != nil {
			return err
		}
		if payloadCount == 0 {
			return ErrBatchNotConfirmable
		}
		if confirmedBy.Valid && uint64(confirmedBy.Int64) != actorID {
			return ErrBatchConflict
		}
		if _, err := tx.ExecContext(ctx, `UPDATE transaction_import_batches SET state='confirmed',confirmed_by_user_id=?,updated_at=UTC_TIMESTAMP(6) WHERE id=? AND state='previewed'`, actorID, batchID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO transaction_import_events(batch_id,event_key,actor_user_id,event_type,outcome,safe_details,created_at) VALUES(?,?,?,'batch.confirmed','confirmed',JSON_OBJECT('payload_count',?),UTC_TIMESTAMP(6))`, batchID, eventKey[:], actorID, payloadCount)
		if err == nil {
			confirmed = true
		}
		return err
	})
	return confirmed, err
}

func (r *BatchRepository) NextExecutableBatch(ctx context.Context) (uint64, error) {
	var id uint64
	err := r.DB.QueryRowContext(ctx, `SELECT b.id FROM transaction_import_batches b WHERE b.state='confirmed' OR (b.state='processing' AND EXISTS (SELECT 1 FROM transaction_import_events e JOIN transaction_import_items i ON i.id=e.identity_id WHERE e.batch_id=b.id AND e.event_type='source_occurrence' AND i.execution_state IN ('ready','creating_order') AND (i.lease_until IS NULL OR i.lease_until<=UTC_TIMESTAMP(6)))) ORDER BY b.updated_at,b.id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func (r *BatchRepository) ResumeRetryableItem(ctx context.Context, batchID, itemID, actorID uint64, eventKey [32]byte) error {
	return r.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var priorType string
		if err := tx.QueryRowContext(ctx, `SELECT event_type FROM transaction_import_events WHERE event_key=?`, eventKey[:]).Scan(&priorType); err == nil {
			if priorType == "batch.resumed" {
				return nil
			}
			return ErrBatchConflict
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var state BatchState
		var owner uint64
		if err := tx.QueryRowContext(ctx, `SELECT state,created_by_user_id FROM transaction_import_batches WHERE id=? FOR UPDATE`, batchID).Scan(&state, &owner); err != nil {
			return err
		}
		if owner != actorID || (state != BatchStateCompletedWithAttn && state != BatchStateProcessing) {
			return ErrBatchConflict
		}
		var itemState ItemState
		var orderID sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT execution_state,canonical_order_id FROM transaction_import_items WHERE id=? AND EXISTS (SELECT 1 FROM transaction_import_events WHERE batch_id=? AND identity_id=? AND event_type='source_occurrence') FOR UPDATE`, itemID, batchID, itemID).Scan(&itemState, &orderID); err != nil {
			return err
		}
		if itemState != ItemStateRetryableFailure || orderID.Valid {
			return ErrBatchConflict
		}
		var payloads int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM transaction_import_events WHERE batch_id=? AND identity_id=? AND event_type='execution.payload_prepared'`, batchID, itemID).Scan(&payloads); err != nil {
			return err
		}
		if payloads == 0 {
			return ErrExecutionPayload
		}
		if _, err := tx.ExecContext(ctx, `UPDATE transaction_import_items SET execution_state='ready',lease_owner=NULL,lease_until=NULL WHERE id=?`, itemID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE transaction_import_batches SET state='processing',updated_at=UTC_TIMESTAMP(6) WHERE id=?`, batchID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO transaction_import_events(batch_id,identity_id,event_key,actor_user_id,event_type,outcome,safe_details,created_at) VALUES(?,?,?,?,'batch.resumed','ready',JSON_OBJECT('item_id',?),UTC_TIMESTAMP(6))`, batchID, itemID, eventKey[:], actorID, itemID)
		return err
	})
}

type ExecutionPayloadRef struct {
	StorageKey string `json:"storage_key"`
	Checksum   string `json:"checksum"`
}

type ImportResolution struct {
	OccurrenceID      string `json:"occurrence_id"`
	Field             string `json:"field"`
	TargetRef         string `json:"target_ref,omitempty"`
	TargetField       string `json:"target_field,omitempty"`
	CanonicalEntityID string `json:"canonical_entity_id"`
	BuyerType         string `json:"buyer_type,omitempty"`
	Reason            string `json:"reason"`
	ResolutionVersion int    `json:"resolution_version"`
}

func (r *BatchRepository) RecordResolution(ctx context.Context, batchID, actorID uint64, eventKey [32]byte, resolution ImportResolution, expectedVersion int) (int, error) {
	if batchID == 0 || actorID == 0 || resolution.OccurrenceID == "" || resolution.CanonicalEntityID == "" || len(strings.TrimSpace(resolution.Reason)) == 0 || len(resolution.Reason) > 500 || expectedVersion < 1 {
		return 0, ErrBatchConflict
	}
	version := 0
	err := r.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var prior []byte
		var priorBatch, priorActor uint64
		if err := tx.QueryRowContext(ctx, `SELECT batch_id,actor_user_id,safe_details FROM transaction_import_events WHERE event_key=?`, eventKey[:]).Scan(&priorBatch, &priorActor, &prior); err == nil {
			var old ImportResolution
			if priorBatch != batchID || priorActor != actorID || json.Unmarshal(prior, &old) != nil || old.OccurrenceID != resolution.OccurrenceID || old.Field != resolution.Field || old.TargetRef != resolution.TargetRef || old.TargetField != resolution.TargetField || old.CanonicalEntityID != resolution.CanonicalEntityID || old.Reason != resolution.Reason {
				return ErrBatchConflict
			}
			version = old.ResolutionVersion
			return nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var state BatchState
		var owner uint64
		if err := tx.QueryRowContext(ctx, `SELECT state,created_by_user_id FROM transaction_import_batches WHERE id=? FOR UPDATE`, batchID).Scan(&state, &owner); err != nil {
			return err
		}
		if owner != actorID || state == BatchStateConfirmed || state == BatchStateProcessing || state == BatchStateCompleted || state == BatchStateCompletedWithAttn {
			return ErrBatchConflict
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM transaction_import_events WHERE batch_id=? AND event_type='resolution.recorded'`, batchID).Scan(&count); err != nil {
			return err
		}
		if count+1 != expectedVersion {
			return ErrNamespaceConcurrency
		}
		resolution.ResolutionVersion = expectedVersion + 1
		details, err := json.Marshal(resolution)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO transaction_import_events(batch_id,event_key,actor_user_id,event_type,outcome,safe_details,created_at) VALUES(?,?,?,'resolution.recorded','resolved',?,UTC_TIMESTAMP(6))`, batchID, eventKey[:], actorID, string(details))
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE transaction_import_batches SET state='parsed',updated_at=UTC_TIMESTAMP(6) WHERE id=?`, batchID); err != nil {
			return err
		}
		version = expectedVersion + 1
		return nil
	})
	return version, err
}

func (r *BatchRepository) ListResolutions(ctx context.Context, batchID uint64) ([]ImportResolution, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT safe_details FROM transaction_import_events WHERE batch_id=? AND event_type='resolution.recorded' ORDER BY id`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ImportResolution
	for rows.Next() {
		var raw []byte
		var resolution ImportResolution
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &resolution) != nil || resolution.OccurrenceID == "" || resolution.CanonicalEntityID == "" {
			return nil, ErrBatchConflict
		}
		out = append(out, resolution)
	}
	return out, rows.Err()
}

func (r *BatchRepository) RecordExecutionPayload(ctx context.Context, batchID, itemID, actorID uint64, ref ExecutionPayloadRef) error {
	if batchID == 0 || itemID == 0 || actorID == 0 || len(ref.StorageKey) != 32 || len(ref.Checksum) != 64 {
		return ErrBatchConflict
	}
	details, err := json.Marshal(ref)
	if err != nil {
		return err
	}
	var key [32]byte
	if _, err = rand.Read(key[:]); err != nil {
		return err
	}
	return r.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var state BatchState
		var owner, scopeID uint64
		var namespace string
		var version uint64
		if err := tx.QueryRowContext(ctx, `SELECT state,created_by_user_id,scope_id,business_namespace_id,namespace_config_version FROM transaction_import_batches WHERE id=? FOR UPDATE`, batchID).Scan(&state, &owner, &scopeID, &namespace, &version); err != nil {
			return err
		}
		if state != BatchStatePreviewed || owner != actorID {
			return ErrBatchConflict
		}
		var itemScope uint64
		var itemNamespace string
		if err := tx.QueryRowContext(ctx, "SELECT scope_id,business_namespace_id FROM transaction_import_items WHERE id=? FOR UPDATE", itemID).Scan(&itemScope, &itemNamespace); err != nil {
			return err
		}
		if itemScope != scopeID || itemNamespace != namespace {
			return ErrBatchConflict
		}
		var linked int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM transaction_import_events WHERE batch_id=? AND identity_id=? AND event_type='source_occurrence'`, batchID, itemID).Scan(&linked); err != nil {
			return err
		}
		if linked == 0 {
			return ErrBatchConflict
		}
		var raw string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`=? FOR UPDATE", namespaceSettingKey(namespace), NamespaceGroup).Scan(&raw); err != nil {
			return err
		}
		var cfg NamespaceConfig
		if json.Unmarshal([]byte(raw), &cfg) != nil || cfg.ConfigVersion != version || cfg.Status != "active" {
			return ErrNamespaceConcurrency
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO transaction_import_events(batch_id,identity_id,event_key,actor_user_id,event_type,outcome,safe_details,created_at) VALUES(?,?,?,?, 'execution.payload_prepared','ready',?,UTC_TIMESTAMP(6))`, batchID, itemID, key[:], actorID, string(details))
		return err
	})
}

func (r *BatchRepository) ListExecutionPayloads(ctx context.Context, batchID uint64) (map[uint64]ExecutionPayloadRef, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT identity_id,safe_details FROM transaction_import_events WHERE batch_id=? AND event_type='execution.payload_prepared' ORDER BY id`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uint64]ExecutionPayloadRef{}
	for rows.Next() {
		var id uint64
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var ref ExecutionPayloadRef
		if json.Unmarshal(raw, &ref) != nil || len(ref.StorageKey) != 32 || len(ref.Checksum) != 64 {
			return nil, ErrSnapshotIntegrity
		}
		out[id] = ref
	}
	return out, rows.Err()
}

// GetItem loads an item by ID.
func (r *BatchRepository) GetItem(ctx context.Context, id uint64) (*Item, error) {
	var it Item
	var canonicalOrderID sql.NullInt64
	var leaseOwner sql.NullString
	var leaseUntil sql.NullTime
	var stepCursor sql.NullString
	var createdAt sql.NullTime
	var secondary sql.NullString
	err := r.DB.QueryRowContext(ctx, `SELECT id, identity_digest, identity_version, scope_kind, scope_id,
		business_namespace_id, reference_kind, CAST(normalized_reference AS CHAR), CAST(secondary_reference AS CHAR), canonical_payload_fingerprint,
		source_semantic_fingerprint, canonical_order_id, execution_state, execution_version,
		lease_owner, lease_until, step_cursor, created_at FROM transaction_import_items WHERE id = ?`, id).
		Scan(&it.ID, &it.IdentityDigest, &it.IdentityVersion, &it.ScopeKind, &it.ScopeID,
			&it.BusinessNamespaceID, &it.ReferenceKind, &it.NormalizedReference, &secondary,
			&it.CanonicalPayloadFingerprint, &it.SourceSemanticFingerprint,
			&canonicalOrderID, &it.ExecutionState, &it.ExecutionVersion,
			&leaseOwner, &leaseUntil, &stepCursor, &createdAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}
		return nil, err
	}
	if secondary.Valid {
		it.SecondaryReference = &secondary.String
	}
	if canonicalOrderID.Valid {
		v := uint64(canonicalOrderID.Int64)
		it.CanonicalOrderID = &v
	}
	if leaseOwner.Valid {
		it.LeaseOwner = &leaseOwner.String
	}
	if leaseUntil.Valid {
		t := leaseUntil.Time
		it.LeaseUntil = &t
	}
	if stepCursor.Valid {
		it.StepCursor = &stepCursor.String
	}
	if createdAt.Valid {
		it.CreatedAt = createdAt.Time
	}
	return &it, nil
}

// ListItemsByBatch returns items for a batch with pagination.
func (r *BatchRepository) ListItemsByBatch(ctx context.Context, batchID uint64, cursor, limit int64) ([]Item, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT id, identity_digest, identity_version, scope_kind, scope_id,
		business_namespace_id, reference_kind, CAST(normalized_reference AS CHAR), CAST(secondary_reference AS CHAR), canonical_payload_fingerprint,
		source_semantic_fingerprint, canonical_order_id, execution_state, execution_version,
		lease_owner, lease_until, step_cursor, created_at
		FROM transaction_import_items
		WHERE id > ? AND EXISTS (
   SELECT 1 FROM transaction_import_events AS event
   WHERE event.batch_id = ? AND event.identity_id = transaction_import_items.id
   AND event.event_type = 'source_occurrence'
  )
  ORDER BY id ASC LIMIT ?`, cursor, batchID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		var canonicalOrderID sql.NullInt64
		var leaseOwner sql.NullString
		var leaseUntil sql.NullTime
		var stepCursor sql.NullString
		var createdAt sql.NullTime
		var secondary sql.NullString
		if err := rows.Scan(&it.ID, &it.IdentityDigest, &it.IdentityVersion, &it.ScopeKind, &it.ScopeID,
			&it.BusinessNamespaceID, &it.ReferenceKind, &it.NormalizedReference, &secondary,
			&it.CanonicalPayloadFingerprint, &it.SourceSemanticFingerprint,
			&canonicalOrderID, &it.ExecutionState, &it.ExecutionVersion,
			&leaseOwner, &leaseUntil, &stepCursor, &createdAt); err != nil {
			return nil, err
		}
		if secondary.Valid {
			it.SecondaryReference = &secondary.String
		}
		if canonicalOrderID.Valid {
			v := uint64(canonicalOrderID.Int64)
			it.CanonicalOrderID = &v
		}
		if leaseOwner.Valid {
			it.LeaseOwner = &leaseOwner.String
		}
		if leaseUntil.Valid {
			t := leaseUntil.Time
			it.LeaseUntil = &t
		}
		if stepCursor.Valid {
			it.StepCursor = &stepCursor.String
		}
		if createdAt.Valid {
			it.CreatedAt = createdAt.Time
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (r *BatchRepository) CreateSourceImport(ctx context.Context, actorID int64, batchID uint64, prepared []PreparedImportOrder) ([]Item, error) {
	if actorID <= 0 || batchID == 0 || len(prepared) == 0 {
		return nil, ErrBatchConflict
	}
	items := make([]Item, 0, len(prepared))
	err := r.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		batch, err := r.GetBatch(ctx, batchID)
		if err != nil {
			return err
		}
		if batch.CreatedByUserID != uint64(actorID) || (batch.State != BatchStateSourceCaptured && batch.State != BatchStateParsed && batch.State != BatchStateValidated && batch.State != BatchStateNeedsResolution && batch.State != BatchStatePreviewed) {
			return ErrBatchConflict
		}
		var cfgRaw string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`=? FOR UPDATE", namespaceSettingKey(batch.BusinessNamespaceID), NamespaceGroup).Scan(&cfgRaw); err != nil {
			return err
		}
		var ns NamespaceConfig
		if json.Unmarshal([]byte(cfgRaw), &ns) != nil || ns.Status != "active" || ns.ConfigVersion != batch.NamespaceConfigVersion || !contains(ns.AllowedSourceMedia, batch.SourceMedia) {
			return ErrNamespaceConcurrency
		}
		for _, candidate := range prepared {
			canonical := candidate.CanonicalPayloadFingerprint
			if canonical == ([32]byte{}) {
				return ErrCanonicalValidationUnavailable
			}
			claim, err := (Repository{DB: r.DB}).ClaimIdentity(ctx, tx, candidate.Identity, candidate.SourceSemanticFingerprint, canonical)
			if err != nil {
				return err
			}
			result := "ready"
			state := ItemStateReady
			if claim.Conflict {
				result = "payload_conflict"
				state = ItemStateConflict
			} else if !claim.Created {
				result = "exact_replay"
				state = ItemStateOrderCreated
			}
			var eventKey, occurrenceKey [32]byte
			occurrenceKey = occurrenceDigest(batchID, candidate)
			var priorIdentity sql.NullInt64
			var priorResult sql.NullString
			priorErr := tx.QueryRowContext(ctx, `SELECT identity_id,occurrence_result FROM transaction_import_events WHERE batch_id=? AND occurrence_key=? FOR UPDATE`, batchID, occurrenceKey[:]).Scan(&priorIdentity, &priorResult)
			if priorErr == nil {
				if !priorIdentity.Valid || uint64(priorIdentity.Int64) != claim.ItemID || !priorResult.Valid {
					return ErrBatchConflict
				}
				item, err := r.getItemTx(ctx, tx, claim.ItemID)
				if err != nil {
					return err
				}
				items = append(items, *item)
				continue
			} else if !errors.Is(priorErr, sql.ErrNoRows) {
				return priorErr
			}
			if _, err := rand.Read(eventKey[:]); err != nil {
				return err
			}
			locator, _ := json.Marshal(map[string]any{"source_transaction_ref": candidate.Identity.Reference, "reference_kind": candidate.Identity.ReferenceKind})
			if _, err := r.RecordOccurrence(ctx, tx, SourceOccurrence{BatchID: batchID, IdentityID: &claim.ItemID, ActorID: uint64(actorID), EventKey: eventKey, Key: occurrenceKey, Result: result, Locator: locator}); err != nil {
				return err
			}
			if claim.Created {
				if _, err := tx.ExecContext(ctx, "UPDATE transaction_import_items SET execution_state=? WHERE id=?", state, claim.ItemID); err != nil {
					return err
				}
			}
			item, err := r.getItemTx(ctx, tx, claim.ItemID)
			if err != nil {
				return err
			}
			items = append(items, *item)
		}
		return r.UpdateBatchState(ctx, tx, batchID, BatchStateParsed)
	})
	return items, err
}

func (r *BatchRepository) getItemTx(ctx context.Context, tx *sql.Tx, id uint64) (*Item, error) {
	var item Item
	var secondary, owner, cursor sql.NullString
	var until sql.NullTime
	var orderID sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT id,identity_digest,identity_version,scope_kind,scope_id,business_namespace_id,reference_kind,CAST(normalized_reference AS CHAR),CAST(secondary_reference AS CHAR),canonical_payload_fingerprint,source_semantic_fingerprint,canonical_order_id,execution_state,execution_version,lease_owner,lease_until,step_cursor,created_at FROM transaction_import_items WHERE id=?`, id).Scan(&item.ID, &item.IdentityDigest, &item.IdentityVersion, &item.ScopeKind, &item.ScopeID, &item.BusinessNamespaceID, &item.ReferenceKind, &item.NormalizedReference, &secondary, &item.CanonicalPayloadFingerprint, &item.SourceSemanticFingerprint, &orderID, &item.ExecutionState, &item.ExecutionVersion, &owner, &until, &cursor, &item.CreatedAt)
	if err != nil {
		return nil, err
	}
	if secondary.Valid {
		item.SecondaryReference = &secondary.String
	}
	if orderID.Valid {
		v := uint64(orderID.Int64)
		item.CanonicalOrderID = &v
	}
	if owner.Valid {
		item.LeaseOwner = &owner.String
	}
	if until.Valid {
		item.LeaseUntil = &until.Time
	}
	if cursor.Valid {
		item.StepCursor = &cursor.String
	}
	return &item, nil
}

func occurrenceDigest(batchID uint64, item PreparedImportOrder) [32]byte {
	digest := item.Identity.Digest()
	payload := struct {
		BatchID  uint64 `json:"batch_id"`
		Identity string `json:"identity"`
		Semantic string `json:"semantic"`
	}{batchID, hex.EncodeToString(digest[:]), hex.EncodeToString(item.SourceSemanticFingerprint[:])}
	encoded, _ := json.Marshal(payload)
	return sha256.Sum256(encoded)
}

// hexDigest returns a hex-encoded SHA-256 digest string.
func hexDigest(d [32]byte) string {
	return hex.EncodeToString(d[:])
}
