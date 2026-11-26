package transactionimport

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

type GoogleCaptureService struct {
	DB          *db.DB
	Actor       *auth.User
	Namespaces  *NamespaceService
	Snapshots   SnapshotStore
	Reader      *GoogleSheetsReader
	Credentials GoogleSheetsCredentialSource
}

func (s GoogleCaptureService) Capture(ctx context.Context, namespaceID, grantID string, expectedVersion uint64, idempotencyKey string) (*CaptureResult, error) {
	if s.DB == nil || s.Actor == nil || s.Namespaces == nil || s.Reader == nil || s.Credentials == nil || s.Snapshots.PrivateRoot == "" || expectedVersion == 0 || len(idempotencyKey) < 8 || len(idempotencyKey) > 100 {
		return nil, ErrGoogleSheetsDisabled
	}
	namespace, err := s.Namespaces.Authorize(ctx, namespaceID)
	if err != nil || namespace.ConfigVersion != expectedVersion || namespace.Status != "active" || !contains(namespace.AllowedSourceMedia, "google_sheets") {
		return nil, ErrNamespaceConcurrency
	}
	workbook, grant, provenance, err := s.Reader.CaptureWithProvenance(ctx, s.Credentials, GoogleCaptureRequest{NamespaceID: namespaceID, SourceID: grantID})
	if err != nil {
		return nil, err
	}
	mapping, mapErr := ResolveHeaders(workbook)
	var mappingIssues []FieldIssue
	if mapErr != nil {
		mappingIssues = []FieldIssue{{Code: "mapping_required", Message: "Pemetaan kolom sumber diperlukan sebelum validasi."}}
	}
	if mapErr != nil {
		mapping = ColumnMapping{}
	}
	structural, err := NewValidationService(nil).ValidateStructural(ctx, workbook, mapping)
	if err != nil {
		return nil, err
	}
	issues := append(mappingIssues, structural.Issues...)
	var orders []NormalizedOrder
	if mapErr == nil && structural.State == "parsed" {
		var normalizeIssues []FieldIssue
		orders, normalizeIssues = NormalizeWorkbook(workbook, mapping)
		issues = append(issues, normalizeIssues...)
	}
	var prepared []PreparedImportOrder
	if len(orders) > 0 && len(issues) == 0 {
		prepared, err = PrepareImportOrders(namespace, orders)
		if err != nil {
			return nil, err
		}
	}
	if len(orders) > 0 && len(issues) == 0 {
		domainIssues, validationErr := NewValidationService(nil).ValidateSourceDomain(ctx, orders, namespace.ReferencePolicy.InvoiceReferencesUnique && namespace.ReferencePolicy.InvoiceFallbackAllowed)
		issues = append(issues, domainIssues...)
		err = validationErr
	}
	if err != nil {
		return nil, err
	}
	var provenanceData map[string]any
	if json.Unmarshal(provenance, &provenanceData) != nil {
		return nil, ErrGoogleSheetsUnavailable
	}
	responseFingerprint, _ := provenanceData["response_fingerprint"].(string)
	rawFingerprint, err := hex.DecodeString(responseFingerprint)
	if err != nil || len(rawFingerprint) != 32 {
		return nil, ErrGoogleSheetsUnavailable
	}
	actorID := fmt.Sprint(s.Actor.ID)
	idDigest := sha256.Sum256([]byte("transaction-import-google\x00" + actorID + "\x00" + namespaceID + "\x00" + grantID + "\x00" + idempotencyKey))
	sourceID := hex.EncodeToString(idDigest[:16])
	prior, priorErr := NewBatchRepository(s.DB).FindBatchBySnapshot(ctx, sourceID, uint64(s.Actor.ID), namespace.ScopeID)
	if priorErr == nil {
		if !bytes.Equal(prior.RawDocumentFingerprint, rawFingerprint) || prior.NamespaceConfigVersion != expectedVersion || prior.BusinessNamespaceID != namespaceID {
			return nil, ErrBatchConflict
		}
		return &CaptureResult{Batch: *prior, Workbook: workbook, Mapping: mapping, Prepared: prepared, SourceProvenance: provenance, StructuralIssues: issues}, nil
	} else if !errors.Is(priorErr, ErrBatchNotFound) {
		return nil, priorErr
	}
	snapshot, err := json.Marshal(workbook)
	if err != nil {
		return nil, ErrGoogleSheetsUnavailable
	}
	checksum, err := s.Snapshots.PutAtKey(sourceID, snapshot)
	if err != nil {
		return nil, err
	}
	rawID, _ := hex.DecodeString(sourceID)
	var eventKey [32]byte
	if _, err := rand.Read(eventKey[:]); err != nil {
		return nil, err
	}
	var batch Batch
	err = s.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var raw string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`=? FOR UPDATE", namespaceSettingKey(namespaceID), NamespaceGroup).Scan(&raw); err != nil {
			return err
		}
		var current NamespaceConfig
		if json.Unmarshal([]byte(raw), &current) != nil || current.ConfigVersion != expectedVersion || current.Status != "active" || !s.Namespaces.authorizedFor(ctx, &current) || !contains(current.AllowedSourceMedia, "google_sheets") {
			return ErrNamespaceConcurrency
		}
		batch, err = NewBatchRepository(s.DB).CreateBatch(ctx, tx, Batch{ScopeKind: current.ScopeKind, ScopeID: current.ScopeID, BusinessNamespaceID: namespaceID, SourceMedia: "google_sheets", SourceDocumentID: &grant.Grant.SpreadsheetID, SourceRevision: &responseFingerprint, RawDocumentFingerprint: rawFingerprint, SourceProvenanceJSON: provenance, State: BatchStateSourceCaptured, CreatedByUserID: uint64(s.Actor.ID), SourceSnapshotID: rawID, SnapshotChecksum: checksum[:], NamespaceConfigVersion: expectedVersion, SnapshotStorageKey: sourceID})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO transaction_import_events(batch_id,event_key,actor_user_id,event_type,outcome,safe_details,created_at) VALUES(?,?,?,'source.captured','captured',?,UTC_TIMESTAMP(6))`, batch.ID, eventKey[:], s.Actor.ID, string(provenance))
		return err
	})
	if err != nil {
		if prior, lookupErr := NewBatchRepository(s.DB).FindBatchBySnapshot(ctx, sourceID, uint64(s.Actor.ID), namespace.ScopeID); lookupErr == nil && bytes.Equal(prior.RawDocumentFingerprint, rawFingerprint) {
			return &CaptureResult{Batch: *prior, Workbook: workbook, Mapping: mapping, Prepared: prepared, SourceProvenance: provenance, StructuralIssues: issues}, nil
		}
		return nil, err
	}
	return &CaptureResult{Batch: batch, Workbook: workbook, Mapping: mapping, Prepared: prepared, SourceProvenance: provenance, StructuralIssues: issues}, nil
}

func ValidateGoogleGrantID(value string) bool { return validSourceGrantID(strings.TrimSpace(value)) }
