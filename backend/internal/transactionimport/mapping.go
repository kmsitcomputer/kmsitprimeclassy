package transactionimport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

type StoredColumnMapping struct {
	Version int            `json:"mapping_version"`
	Entries []MappingEntry `json:"mapping"`
}

func (r *BatchRepository) GetColumnMapping(ctx context.Context, batchID uint64) (*StoredColumnMapping, error) {
	var raw []byte
	err := r.DB.QueryRowContext(ctx, `SELECT safe_details FROM transaction_import_events
		WHERE batch_id=? AND event_type='column_mapping.recorded' ORDER BY id DESC LIMIT 1`, batchID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var mapping StoredColumnMapping
	if json.Unmarshal(raw, &mapping) != nil || mapping.Version < 1 || len(mapping.Entries) == 0 {
		return nil, ErrBatchConflict
	}
	return &mapping, nil
}

// RecordColumnMapping persists a versioned, audited mapping decision in the
// existing append-only events table. Source snapshot bytes are never rewritten.
func (r *BatchRepository) RecordColumnMapping(ctx context.Context, batchID, actorID uint64, entries []MappingEntry, expectedVersion int) (int, error) {
	if batchID == 0 || actorID == 0 || expectedVersion < 1 || len(entries) == 0 {
		return 0, ErrBatchConflict
	}
	var batch Batch
	encoded, err := json.Marshal(entries)
	if err != nil {
		return 0, err
	}
	eventKey := sha256.Sum256([]byte(fmt.Sprintf("transaction-import-mapping:%d:%d:%d:%x", batchID, actorID, expectedVersion, encoded)))
	version := 0
	err = r.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var prior []byte
		var priorActor uint64
		if err := tx.QueryRowContext(ctx, `SELECT actor_user_id,safe_details FROM transaction_import_events WHERE event_key=?`, eventKey[:]).Scan(&priorActor, &prior); err == nil {
			var saved StoredColumnMapping
			if priorActor != actorID || json.Unmarshal(prior, &saved) != nil || len(saved.Entries) != len(entries) {
				return ErrBatchConflict
			}
			for i := range entries {
				if saved.Entries[i] != entries[i] {
					return ErrBatchConflict
				}
			}
			version = saved.Version
			return nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT id,scope_kind,scope_id,business_namespace_id,state,created_by_user_id,
			namespace_config_version FROM transaction_import_batches WHERE id=? FOR UPDATE`, batchID).
			Scan(&batch.ID, &batch.ScopeKind, &batch.ScopeID, &batch.BusinessNamespaceID, &batch.State, &batch.CreatedByUserID, &batch.NamespaceConfigVersion); err != nil {
			return err
		}
		if batch.State == BatchStateConfirmed || batch.State == BatchStateProcessing || batch.State == BatchStateCompleted || batch.State == BatchStateCompletedWithAttn || batch.State == BatchStateFailed {
			return ErrBatchConflict
		}
		var occurrenceCount int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM transaction_import_events WHERE batch_id=? AND event_type='source_occurrence'", batchID).Scan(&occurrenceCount); err != nil {
			return err
		}
		if occurrenceCount != 0 {
			return ErrBatchConflict
		}
		var priorVersion sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT CAST(JSON_UNQUOTE(JSON_EXTRACT(safe_details,'$.mapping_version')) AS UNSIGNED)
			FROM transaction_import_events WHERE batch_id=? AND event_type='column_mapping.recorded' ORDER BY id DESC LIMIT 1 FOR UPDATE`, batchID).Scan(&priorVersion); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		current := 1
		if priorVersion.Valid {
			current = int(priorVersion.Int64)
		}
		if current != expectedVersion {
			return ErrNamespaceConcurrency
		}
		newVersion := current
		if priorVersion.Valid {
			newVersion++
		}
		details, err := json.Marshal(StoredColumnMapping{Version: newVersion, Entries: entries})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO transaction_import_events(batch_id,event_key,actor_user_id,event_type,outcome,safe_details,created_at)
			VALUES(?,?,?,'column_mapping.recorded','mapped',?,UTC_TIMESTAMP(6))`, batchID, eventKey[:], actorID, string(details))
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE transaction_import_batches SET state='source_captured',updated_at=UTC_TIMESTAMP(6) WHERE id=?`, batchID); err != nil {
			return err
		}
		version = newVersion
		return nil
	})
	return version, err
}

func MappingEventKey(batchID, actorID uint64, expectedVersion int, entries []MappingEntry) [32]byte {
	encoded, _ := json.Marshal(entries)
	return sha256.Sum256([]byte(fmt.Sprintf("transaction-import-mapping:%d:%d:%d:%x", batchID, actorID, expectedVersion, encoded)))
}
