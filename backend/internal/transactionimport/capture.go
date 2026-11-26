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
	"unicode/utf8"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

var ErrCaptureUnavailable = errors.New("transaction import capture is unavailable")

// XLSXCaptureService stores a bounded workbook and its parsed source snapshot
// before creating a batch. It does not execute or write canonical orders.
type XLSXCaptureService struct {
	DB         *db.DB
	Actor      *auth.User
	Snapshots  SnapshotStore
	Namespaces *NamespaceService
}

type CaptureResult struct {
	Batch            Batch                 `json:"batch"`
	Workbook         SourceWorkbook        `json:"-"`
	Mapping          ColumnMapping         `json:"-"`
	Prepared         []PreparedImportOrder `json:"-"`
	StructuralIssues []FieldIssue          `json:"structural_issues"`
	SourceProvenance []byte                `json:"source_provenance"`
}

// CapturePreparedAtVersionWithID persists the immutable workbook under a
// caller-generated key so the API can safely retry the request with one
// Idempotency-Key and the same source ID.
func (s XLSXCaptureService) CapturePreparedAtVersionWithID(ctx context.Context, namespaceID string, expectedVersion uint64, sourceID string, workbookBytes []byte) (*CaptureResult, error) {
	rawID, err := hex.DecodeString(sourceID)
	if err != nil || len(rawID) != 16 || hex.EncodeToString(rawID) != sourceID {
		return nil, ErrCaptureUnavailable
	}
	if s.DB == nil || s.Actor == nil || s.Namespaces == nil || expectedVersion == 0 || len(workbookBytes) == 0 || len(workbookBytes) > maxWorkbookBytes {
		return nil, ErrCaptureUnavailable
	}
	if s.Snapshots.PrivateRoot == "" {
		return nil, ErrCaptureUnavailable
	}
	ns, err := s.Namespaces.Authorize(ctx, namespaceID)
	if err != nil || ns.ConfigVersion != expectedVersion || !contains(ns.AllowedSourceMedia, "xlsx") || !s.Namespaces.authorizedFor(ctx, ns) {
		if err != nil {
			return nil, err
		}
		return nil, ErrNamespaceConcurrency
	}
	if !s.Actor.IsRole("super_admin", "agen", "admin") ||
		(ns.ScopeKind == "account" && uint64(s.Actor.ID) != ns.ScopeID) ||
		(ns.ScopeKind == "agent" && !s.Actor.IsRole("super_admin") && (s.Actor.AgentID == nil || *s.Actor.AgentID <= 0 || uint64(*s.Actor.AgentID) != ns.ScopeID)) {
		return nil, ErrNamespaceNotFound
	}
	if existing, lookupErr := NewBatchRepository(s.DB).FindBatchBySnapshot(ctx, sourceID, uint64(s.Actor.ID), ns.ScopeID); lookupErr == nil {
		rawFingerprint := sha256.Sum256(workbookBytes)
		if !bytes.Equal(existing.RawDocumentFingerprint, rawFingerprint[:]) || existing.BusinessNamespaceID != namespaceID || existing.NamespaceConfigVersion != expectedVersion {
			return nil, ErrBatchConflict
		}
		workbook, parseErr := ReadXLSX(workbookBytes)
		if parseErr != nil {
			return nil, parseErr
		}
		mapping, mapErr := ResolveHeaders(workbook)
		if mapErr != nil {
			return &CaptureResult{Batch: *existing, Workbook: workbook, StructuralIssues: []FieldIssue{{Code: "mapping_required", Message: "Pemetaan kolom sumber diperlukan sebelum validasi."}}, SourceProvenance: existing.SourceProvenanceJSON}, nil
		}
		normalized, normalizeIssues := NormalizeWorkbook(workbook, mapping)
		var prepared []PreparedImportOrder
		if len(normalizeIssues) == 0 {
			prepared, err = PrepareImportOrders(ns, normalized)
			if err != nil {
				return nil, err
			}
		}
		return &CaptureResult{Batch: *existing, Workbook: workbook, Mapping: mapping, Prepared: prepared, SourceProvenance: existing.SourceProvenanceJSON, StructuralIssues: normalizeIssues}, nil
	} else if !errors.Is(lookupErr, ErrBatchNotFound) {
		return nil, lookupErr
	}
	workbook, err := ReadXLSX(workbookBytes)
	if err != nil {
		return nil, err
	}
	mapping, err := ResolveHeaders(workbook)
	var issues []FieldIssue
	var normalized []NormalizedOrder
	var prepared []PreparedImportOrder
	if err != nil {
		issues = []FieldIssue{{Code: "mapping_required", Message: "Pemetaan kolom sumber diperlukan sebelum validasi."}}
	} else {
		structural, validationErr := NewValidationService(nil).ValidateStructural(ctx, workbook, mapping)
		if validationErr != nil {
			return nil, validationErr
		}
		issues = append(issues, structural.Issues...)
		if structural.State == "parsed" {
			var normalizeIssues []FieldIssue
			normalized, normalizeIssues = NormalizeWorkbook(workbook, mapping)
			issues = append(issues, normalizeIssues...)
			if len(issues) == 0 {
				prepared, err = PrepareImportOrders(ns, normalized)
				if err != nil {
					return nil, err
				}
				var domainIssues []FieldIssue
				domainIssues, err = NewValidationService(nil).ValidateSourceDomain(ctx, normalized, ns.ReferencePolicy.InvoiceReferencesUnique && ns.ReferencePolicy.InvoiceFallbackAllowed)
				issues = append(issues, domainIssues...)
				if err != nil {
					return nil, err
				}
			}
		}
	}
	mappingVersion := ""
	if mapping.Version != "" {
		mappingVersion = mapping.Version
	}
	provenance, _ := json.Marshal(map[string]any{"media": "xlsx", "captured_at": workbook.CapturedAt.UTC(), "namespace_id": namespaceID, "namespace_config_version": expectedVersion, "workbook_date1904": workbook.Date1904, "mapping_version": mappingVersion, "raw_sha256": fmt.Sprintf("%x", sha256.Sum256(workbookBytes))})
	snapshot, err := json.Marshal(workbook)
	if err != nil {
		return nil, ErrCaptureUnavailable
	}
	checksum, err := s.Snapshots.PutAtKey(sourceID, snapshot)
	if err != nil {
		return nil, err
	}
	var eventKey [32]byte
	if _, err := rand.Read(eventKey[:]); err != nil {
		_ = s.Snapshots.Delete(sourceID, checksum)
		return nil, err
	}
	var batch Batch
	err = s.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var raw string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`=? FOR UPDATE", namespaceSettingKey(namespaceID), NamespaceGroup).Scan(&raw); err != nil {
			return err
		}
		var current NamespaceConfig
		if json.Unmarshal([]byte(raw), &current) != nil || current.ConfigVersion != expectedVersion || current.Status != "active" || !s.Namespaces.authorizedFor(ctx, &current) || !contains(current.AllowedSourceMedia, "xlsx") {
			return ErrNamespaceConcurrency
		}
		repo := NewBatchRepository(s.DB)
		rawFingerprint := sha256.Sum256(workbookBytes)
		batch, err = repo.CreateBatch(ctx, tx, Batch{ScopeKind: current.ScopeKind, ScopeID: current.ScopeID, BusinessNamespaceID: current.NamespaceID, SourceMedia: "xlsx", RawDocumentFingerprint: rawFingerprint[:], SourceProvenanceJSON: provenance, State: BatchStateSourceCaptured, CreatedByUserID: uint64(s.Actor.ID), SourceSnapshotID: rawID, SnapshotChecksum: checksum[:], NamespaceConfigVersion: expectedVersion, SnapshotStorageKey: sourceID})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO transaction_import_events(batch_id,event_key,actor_user_id,event_type,outcome,safe_details,created_at) VALUES(?,?,?,'source.captured','captured',?,UTC_TIMESTAMP(6))`, batch.ID, eventKey[:], s.Actor.ID, provenance)
		return err
	})
	if err != nil {
		if existing, lookupErr := NewBatchRepository(s.DB).FindBatchBySnapshot(ctx, sourceID, uint64(s.Actor.ID), ns.ScopeID); lookupErr == nil {
			rawFingerprint := sha256.Sum256(workbookBytes)
			if bytes.Equal(existing.RawDocumentFingerprint, rawFingerprint[:]) && existing.BusinessNamespaceID == namespaceID && existing.NamespaceConfigVersion == expectedVersion {
				return &CaptureResult{Batch: *existing, Workbook: workbook, Mapping: mapping, Prepared: prepared, SourceProvenance: existing.SourceProvenanceJSON, StructuralIssues: issues}, nil
			}
			return nil, ErrBatchConflict
		}
		_ = s.Snapshots.Delete(sourceID, checksum)
		return nil, err
	}
	return &CaptureResult{Batch: batch, Workbook: workbook, Mapping: mapping, Prepared: prepared, SourceProvenance: provenance, StructuralIssues: issues}, nil
}

func (s XLSXCaptureService) CapturePreparedAtVersion(ctx context.Context, namespaceID string, expectedVersion uint64, workbookBytes []byte) (*CaptureResult, error) {
	if s.DB == nil || s.Actor == nil || s.Namespaces == nil || expectedVersion == 0 || len(workbookBytes) == 0 || len(workbookBytes) > maxWorkbookBytes {
		return nil, ErrCaptureUnavailable
	}
	ns, err := s.Namespaces.Authorize(ctx, namespaceID)
	if err != nil {
		return nil, err
	}
	if ns.ConfigVersion != expectedVersion {
		return nil, ErrNamespaceConcurrency
	}
	if !contains(ns.AllowedSourceMedia, "xlsx") || !s.Actor.IsRole("super_admin", "agen", "admin") {
		return nil, ErrNamespaceNotFound
	}
	if !s.Namespaces.authorizedFor(ctx, ns) {
		return nil, ErrNamespaceNotFound
	}
	if (ns.ScopeKind == "account" && uint64(s.Actor.ID) != ns.ScopeID) || (ns.ScopeKind == "agent" && !s.Actor.IsRole("super_admin") && (s.Actor.AgentID == nil || *s.Actor.AgentID <= 0 || uint64(*s.Actor.AgentID) != ns.ScopeID)) {
		return nil, ErrNamespaceNotFound
	}
	workbook, err := ReadXLSX(workbookBytes)
	if err != nil {
		return nil, err
	}
	mapping, err := ResolveHeaders(workbook)
	if err != nil {
		return nil, err
	}
	structural, err := NewValidationService(nil).ValidateStructural(ctx, workbook, mapping)
	if err != nil {
		return nil, err
	}
	if structural.State != "parsed" {
		return &CaptureResult{Workbook: workbook, Mapping: mapping, StructuralIssues: structural.Issues}, nil
	}
	orders, issues := NormalizeWorkbook(workbook, mapping)
	if len(issues) > 0 {
		return &CaptureResult{Workbook: workbook, Mapping: mapping, StructuralIssues: issues}, nil
	}
	prepared, err := PrepareImportOrders(ns, orders)
	if err != nil {
		return nil, err
	}
	contractIssues, err := NewValidationService(nil).ValidateSourceDomain(ctx, orders, ns.ReferencePolicy.InvoiceReferencesUnique && ns.ReferencePolicy.InvoiceFallbackAllowed)
	if err != nil {
		return nil, err
	}
	if len(contractIssues) > 0 {
		return &CaptureResult{Workbook: workbook, Mapping: mapping, Prepared: prepared, StructuralIssues: contractIssues}, nil
	}
	provenance, err := json.Marshal(map[string]any{"media": "xlsx", "captured_at": workbook.CapturedAt.UTC(), "namespace_id": ns.NamespaceID, "namespace_config_version": ns.ConfigVersion, "workbook_date1904": workbook.Date1904, "mapping_version": mapping.Version, "raw_sha256": fmt.Sprintf("%x", sha256.Sum256(workbookBytes))})
	if err != nil {
		return nil, ErrCaptureUnavailable
	}
	result, err := s.persistCaptured(ctx, namespaceID, expectedVersion, workbook, workbookBytes, provenance)
	if err != nil {
		return nil, err
	}
	result.Workbook = workbook
	result.Mapping = mapping
	result.Prepared = prepared
	result.StructuralIssues = []FieldIssue{}
	result.SourceProvenance = provenance
	return result, nil
}

func (s XLSXCaptureService) persistCaptured(ctx context.Context, namespaceID string, expectedVersion uint64, workbook SourceWorkbook, workbookBytes, provenance []byte) (*CaptureResult, error) {
	if len(workbookBytes) > maxWorkbookBytes {
		return nil, ErrCaptureUnavailable
	}
	snapshot, err := json.Marshal(workbook)
	if err != nil {
		return nil, ErrCaptureUnavailable
	}
	key, sum, err := s.Snapshots.Put(snapshot)
	if err != nil {
		return nil, err
	}
	id, err := hex.DecodeString(key)
	if err != nil || len(id) != 16 {
		_ = s.Snapshots.Delete(key, sum)
		return nil, ErrSnapshotIntegrity
	}
	raw := sha256.Sum256(workbookBytes)
	var eventKey [32]byte
	if _, err := rand.Read(eventKey[:]); err != nil {
		_ = s.Snapshots.Delete(key, sum)
		return nil, err
	}
	repo := NewBatchRepository(s.DB)
	var batch Batch
	err = s.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var cfgRaw string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`=? FOR UPDATE", namespaceSettingKey(namespaceID), NamespaceGroup).Scan(&cfgRaw); err != nil {
			return err
		}
		var current NamespaceConfig
		if json.Unmarshal([]byte(cfgRaw), &current) != nil || current.ConfigVersion != expectedVersion || current.Status != "active" || !s.Namespaces.authorizedFor(ctx, &current) || !contains(current.AllowedSourceMedia, "xlsx") {
			return ErrNamespaceConcurrency
		}
		batch, err = repo.CreateBatch(ctx, tx, Batch{ScopeKind: current.ScopeKind, ScopeID: current.ScopeID, BusinessNamespaceID: current.NamespaceID, SourceMedia: "xlsx", RawDocumentFingerprint: raw[:], SourceProvenanceJSON: provenance, State: BatchStateSourceCaptured, CreatedByUserID: uint64(s.Actor.ID), SourceSnapshotID: id, SnapshotChecksum: sum[:], NamespaceConfigVersion: expectedVersion, SnapshotStorageKey: key})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO transaction_import_events(batch_id,event_key,actor_user_id,event_type,outcome,safe_details,created_at) VALUES(?,?,?,'source.captured','captured',?,UTC_TIMESTAMP(6))`, batch.ID, eventKey[:], s.Actor.ID, provenance)
		return err
	})
	if err != nil {
		_ = s.Snapshots.Delete(key, sum)
		return nil, err
	}
	return &CaptureResult{Batch: batch}, nil
}

// Capture authorizes and captures an XLSX source as an immutable private snapshot.
func (s XLSXCaptureService) Capture(ctx context.Context, namespaceID string, workbookBytes []byte) (*Batch, error) {
	if s.DB == nil || s.Actor == nil || s.Namespaces == nil || len(workbookBytes) == 0 || len(workbookBytes) > maxWorkbookBytes {
		return nil, ErrCaptureUnavailable
	}
	if s.Snapshots.PrivateRoot == "" {
		return nil, ErrCaptureUnavailable
	}
	return s.captureWithExpectedVersion(ctx, namespaceID, 0, workbookBytes)
}

func (s XLSXCaptureService) CaptureAtVersion(ctx context.Context, namespaceID string, expectedVersion uint64, workbookBytes []byte) (*Batch, error) {
	if expectedVersion == 0 {
		return nil, ErrNamespaceConcurrency
	}
	return s.captureWithExpectedVersion(ctx, namespaceID, expectedVersion, workbookBytes)
}

func (s XLSXCaptureService) captureWithExpectedVersion(ctx context.Context, namespaceID string, expectedVersion uint64, workbookBytes []byte) (*Batch, error) {
	if s.DB == nil || s.Actor == nil || s.Namespaces == nil || len(workbookBytes) == 0 || len(workbookBytes) > maxWorkbookBytes || s.Snapshots.PrivateRoot == "" {
		return nil, ErrCaptureUnavailable
	}
	ns, err := s.Namespaces.Authorize(ctx, namespaceID)
	if err != nil {
		return nil, err
	}
	if expectedVersion != 0 && ns.ConfigVersion != expectedVersion {
		return nil, ErrNamespaceConcurrency
	}
	if !contains(ns.AllowedSourceMedia, "xlsx") || s.Actor.ID <= 0 || s.Actor.Status != "active" || !s.Actor.IsRole("super_admin", "agen", "admin") {
		return nil, ErrNamespaceNotFound
	}
	if (ns.ScopeKind == "account" && uint64(s.Actor.ID) != ns.ScopeID) ||
		(ns.ScopeKind == "agent" && (s.Actor.Role != "super_admin" && (s.Actor.AgentID == nil || *s.Actor.AgentID <= 0 || uint64(*s.Actor.AgentID) != ns.ScopeID))) {
		return nil, ErrNamespaceNotFound
	}
	if !utf8.ValidString(namespaceID) || strings.ContainsAny(namespaceID, "/\\?#") {
		return nil, ErrNamespaceNotFound
	}
	parsed, err := ReadXLSX(workbookBytes)
	if err != nil {
		return nil, err
	}
	mapping, err := ResolveHeaders(parsed)
	if err != nil {
		return nil, err
	}
	if _, err := LinkSourceOrders(parsed, mapping); err != nil {
		return nil, err
	}
	snapshotBytes, err := json.Marshal(parsed)
	if err != nil {
		return nil, ErrCaptureUnavailable
	}
	storageKey, checksum, err := s.Snapshots.Put(snapshotBytes)
	if err != nil {
		return nil, err
	}
	snapshotIDBytes, err := hex.DecodeString(storageKey)
	if err != nil || len(snapshotIDBytes) != 16 {
		return nil, ErrSnapshotIntegrity
	}
	rawFingerprint := sha256.Sum256(workbookBytes)
	var eventKey [32]byte
	if _, err := rand.Read(eventKey[:]); err != nil {
		_ = s.Snapshots.Delete(storageKey, checksum)
		return nil, err
	}
	repo := NewBatchRepository(s.DB)
	var batch Batch
	err = s.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var currentRaw string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`=? FOR UPDATE", namespaceSettingKey(namespaceID), NamespaceGroup).Scan(&currentRaw); err != nil {
			return err
		}
		var current NamespaceConfig
		if err := json.Unmarshal([]byte(currentRaw), &current); err != nil || current.ConfigVersion != ns.ConfigVersion || (expectedVersion != 0 && current.ConfigVersion != expectedVersion) || current.Status != "active" || !s.Namespaces.authorizedFor(ctx, &current) {
			return ErrNamespaceConcurrency
		}
		batch, err = repo.CreateBatch(ctx, tx, Batch{
			ScopeKind: ns.ScopeKind, ScopeID: ns.ScopeID, BusinessNamespaceID: ns.NamespaceID,
			SourceMedia: "xlsx", RawDocumentFingerprint: rawFingerprint[:], State: BatchStateSourceCaptured,
			CreatedByUserID: uint64(s.Actor.ID), SourceSnapshotID: snapshotIDBytes,
			SnapshotChecksum: checksum[:], NamespaceConfigVersion: ns.ConfigVersion, SnapshotStorageKey: storageKey,
		})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO transaction_import_events
			(batch_id, event_key, actor_user_id, event_type, outcome, safe_details, created_at)
			VALUES (?, ?, ?, 'source.captured', 'captured', ?, UTC_TIMESTAMP(6))`,
			batch.ID, eventKey[:], s.Actor.ID, captureAuditDetails(checksum))
		return err
	})
	if err != nil {
		_ = s.Snapshots.Delete(storageKey, checksum)
		return nil, err
	}
	return &batch, nil
}

func (s XLSXCaptureService) CaptureUpload(ctx context.Context, namespaceID, contentType, filename string, workbookBytes []byte) (*Batch, error) {
	if err := ValidateUploadMedia(contentType, filename); err != nil {
		return nil, err
	}
	return s.Capture(ctx, namespaceID, workbookBytes)
}

func (s XLSXCaptureService) CaptureUploadAtVersion(ctx context.Context, namespaceID, contentType, filename string, expectedVersion uint64, workbookBytes []byte) (*Batch, error) {
	if err := ValidateUploadMedia(contentType, filename); err != nil {
		return nil, err
	}
	return s.CaptureAtVersion(ctx, namespaceID, expectedVersion, workbookBytes)
}

func contains(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func captureAuditDetails(checksum [32]byte) []byte {
	encoded, _ := json.Marshal(struct {
		Media    string `json:"media"`
		Checksum string `json:"snapshot_checksum"`
	}{"xlsx", hex.EncodeToString(checksum[:])})
	return encoded
}

func ValidateUploadMedia(contentType, filename string) error {
	dot := strings.LastIndex(filename, ".")
	if dot < 0 || !strings.EqualFold(strings.TrimSpace(filename[dot:]), ".xlsx") {
		return ErrInvalidWorkbook
	}
	if contentType != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" && contentType != "application/octet-stream" {
		return ErrInvalidWorkbook
	}
	return nil
}
