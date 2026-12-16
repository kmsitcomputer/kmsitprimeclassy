package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/checkout"
	"github.com/kmsitcomputer/primeclassy-go/internal/httpx"
	"github.com/kmsitcomputer/primeclassy-go/internal/orders"
	"github.com/kmsitcomputer/primeclassy-go/internal/shipping"
	"github.com/kmsitcomputer/primeclassy-go/internal/transactionimport"
)

func safeCSVCell(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if strings.HasPrefix(trimmed, "=") || strings.HasPrefix(trimmed, "+") || strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "@") {
		return "'" + value
	}
	return value
}

func nullableID(value *uint64) string {
	if value == nil {
		return ""
	}
	return strconv.FormatUint(*value, 10)
}

func digest32(value []byte) [32]byte { var result [32]byte; copy(result[:], value); return result }

func publicImportBatch(batch transactionimport.Batch) map[string]any {
	return map[string]any{"id": batch.ID, "scope_kind": batch.ScopeKind, "scope_id": batch.ScopeID, "business_namespace_id": batch.BusinessNamespaceID, "source_media": batch.SourceMedia, "state": batch.State, "created_by_user_id": batch.CreatedByUserID, "namespace_config_version": batch.NamespaceConfigVersion, "created_at": batch.CreatedAt, "updated_at": batch.UpdatedAt, "source_id": fmt.Sprintf("%x", batch.SourceSnapshotID)}
}

func publicImportItem(item transactionimport.Item) map[string]any {
	return map[string]any{"id": item.ID, "reference_kind": item.ReferenceKind, "normalized_reference": item.NormalizedReference, "execution_state": item.ExecutionState, "canonical_order_id": item.CanonicalOrderID, "created_at": item.CreatedAt}
}

type importPreviewClaims struct {
	BatchID           uint64 `json:"batch_id"`
	ActorID           int64  `json:"actor_id"`
	SourceID          string `json:"source_id"`
	Checksum          string `json:"checksum"`
	NamespaceVersion  uint64 `json:"namespace_version"`
	MappingVersion    int    `json:"mapping_version"`
	ResolutionVersion int    `json:"resolution_version"`
	PreviewVersion    int    `json:"preview_version"`
	Expires           int64  `json:"expires"`
}

func (s *Server) signImportClaims(payload []byte) []byte {
	mac := hmac.New(sha256.New, []byte(s.cfg.AppKey))
	_, _ = mac.Write(payload)
	return mac.Sum(nil)
}

func importPreviewID(batch *transactionimport.Batch, actor *auth.User, resolutionVersion, mappingVersion int) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%x:%d:%d:1", batch.ID, actor.ID, batch.SnapshotChecksum, mappingVersion, resolutionVersion))))
}

func (s *Server) issueImportPreview(batch *transactionimport.Batch, actor *auth.User, resolutionVersion, mappingVersion int) (string, time.Time, error) {
	now := time.Now().UTC()
	claims := importPreviewClaims{BatchID: batch.ID, ActorID: actor.ID, SourceID: fmt.Sprintf("%x", batch.SourceSnapshotID), Checksum: fmt.Sprintf("%x", batch.SnapshotChecksum), NamespaceVersion: batch.NamespaceConfigVersion, MappingVersion: mappingVersion, ResolutionVersion: resolutionVersion, PreviewVersion: 1, Expires: now.Add(15 * time.Minute).Unix()}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(s.signImportClaims(payload))
	return token, now.Add(15 * time.Minute), nil
}

func (s *Server) verifyImportPreview(token string, batch *transactionimport.Batch, actor *auth.User, resolutionVersion, mappingVersion int) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	expected := s.signImportClaims(payload)
	if len(signature) != len(expected) || subtle.ConstantTimeCompare(signature, expected) != 1 {
		return false
	}
	var claims importPreviewClaims
	if json.Unmarshal(payload, &claims) != nil {
		return false
	}
	return claims.BatchID == batch.ID && claims.ActorID == actor.ID && claims.SourceID == fmt.Sprintf("%x", batch.SourceSnapshotID) && claims.Checksum == fmt.Sprintf("%x", batch.SnapshotChecksum) && claims.NamespaceVersion == batch.NamespaceConfigVersion && claims.MappingVersion == mappingVersion && claims.ResolutionVersion == resolutionVersion && claims.PreviewVersion == 1 && claims.Expires > time.Now().UTC().Unix()
}

func (s *Server) handleTransactionImportXLSXCapture(w http.ResponseWriter, r *http.Request) {
	const maxUploadBytes = 10 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, httpx.NewError(http.StatusRequestEntityTooLarge, "Berkas melebihi batas ukuran."))
			return
		}
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Formulir unggahan tidak valid."))
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	files := r.MultipartForm.File["file"]
	if len(files) != 1 {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Unggah tepat satu berkas XLSX."))
		return
	}
	var namespaceID string
	if values := r.MultipartForm.Value["business_namespace_id"]; len(values) == 1 {
		namespaceID = strings.TrimSpace(values[0])
	}
	if namespaceID == "" || strings.ContainsAny(namespaceID, "/?#") {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Namespace sumber tidak valid."))
		return
	}
	fileHeader := files[0]
	if fileHeader.Size <= 0 || fileHeader.Size > maxUploadBytes {
		writeError(w, r, httpx.NewError(http.StatusRequestEntityTooLarge, "Berkas melebihi batas ukuran."))
		return
	}
	file, err := fileHeader.Open()
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Berkas tidak dapat dibaca."))
		return
	}
	defer file.Close()
	contentType := fileHeader.Header.Get("Content-Type")
	if mediaType, _, parseErr := mime.ParseMediaType(contentType); parseErr == nil {
		contentType = mediaType
	}
	data, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil || len(data) > maxUploadBytes {
		writeError(w, r, httpx.NewError(http.StatusRequestEntityTooLarge, "Berkas melebihi batas ukuran."))
		return
	}
	if len(data) < 4 || string(data[:2]) != "PK" {
		writeError(w, r, httpx.NewError(http.StatusUnsupportedMediaType, "Berkas bukan XLSX yang valid."))
		return
	}
	actor := UserFrom(r.Context())
	namespaces := &transactionimport.NamespaceService{DB: s.database, Actor: actor}
	capture := transactionimport.XLSXCaptureService{
		DB: s.database, Actor: actor, Namespaces: namespaces,
		Snapshots: transactionimport.SnapshotStore{PrivateRoot: s.cfg.StorageRoot},
	}
	expectedVersion, err := strconv.ParseUint(r.FormValue("namespace_config_version"), 10, 64)
	if err != nil || expectedVersion == 0 {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Versi konfigurasi namespace wajib diisi."))
		return
	}
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if len(idempotencyKey) < 8 || len(idempotencyKey) > 100 {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Idempotency-Key tidak valid."))
		return
	}
	if err := transactionimport.ValidateUploadMedia(contentType, fileHeader.Filename); err != nil {
		writeError(w, r, httpx.NewError(http.StatusUnsupportedMediaType, "Unggah berkas XLSX yang valid."))
		return
	}
	actorID := strconv.FormatInt(UserFrom(r.Context()).ID, 10)
	sourceHash := sha256.Sum256([]byte(actorID + "\x00" + namespaceID + "\x00" + idempotencyKey))
	sourceID := fmt.Sprintf("%x", sourceHash[:16])
	result, err := capture.CapturePreparedAtVersionWithID(r.Context(), namespaceID, expectedVersion, sourceID, data)
	if err != nil {
		switch {
		case errors.Is(err, transactionimport.ErrBatchConflict):
			writeError(w, r, httpx.NewError(http.StatusConflict, "Idempotency-Key sudah digunakan dengan isi berbeda."))
		case errors.Is(err, transactionimport.ErrNamespaceNotFound), errors.Is(err, transactionimport.ErrNamespaceNotActive):
			writeError(w, r, notFoundError(r.Context()))
		case errors.Is(err, transactionimport.ErrNamespaceForbidden):
			writeError(w, r, forbiddenError(r.Context()))
		case errors.Is(err, transactionimport.ErrInvalidWorkbook):
			writeError(w, r, httpx.NewError(http.StatusUnsupportedMediaType, "Berkas tidak sesuai templat impor yang disetujui."))
		case errors.Is(err, transactionimport.ErrNamespaceConcurrency):
			writeError(w, r, httpx.NewError(http.StatusConflict, "Konfigurasi sumber berubah; ulangi capture."))
		case errors.Is(err, transactionimport.ErrCaptureUnavailable):
			writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Capture impor belum tersedia."))
		default:
			writeError(w, r, err)
		}
		return
	}
	if len(result.StructuralIssues) > 0 {
		httpx.OK(w, map[string]any{"batch_id": result.Batch.ID, "source_id": fmt.Sprintf("%x", result.Batch.SourceSnapshotID), "state": "needs_mapping", "source_media": result.Batch.SourceMedia, "namespace_config_version": result.Batch.NamespaceConfigVersion, "fingerprint": fmt.Sprintf("%x", result.Batch.SnapshotChecksum), "prepared_order_count": len(result.Prepared), "structural_issues": result.StructuralIssues}, "Mapping required", nil)
		return
	}
	batch := result.Batch
	httpx.Created(w, map[string]any{
		"batch_id": batch.ID, "source_id": fmt.Sprintf("%x", batch.SourceSnapshotID), "state": batch.State, "source_media": batch.SourceMedia,
		"namespace_config_version": batch.NamespaceConfigVersion,
		"fingerprint":              fmt.Sprintf("%x", batch.SnapshotChecksum), "media_type": batch.SourceMedia,
		"captured_at": batch.CreatedAt, "sheet_count": 4, "row_count": len(result.Prepared), "prepared_order_count": len(result.Prepared),
		"warnings": []string{}, "source_revision": nil,
	}, "Created")
}

func transactionImportScope(actor *auth.User) (string, uint64, bool) {
	if actor == nil || actor.ID <= 0 || actor.Status != "active" {
		return "", 0, false
	}
	if actor.IsRole("super_admin") {
		return "agent", 0, true
	}
	if actor.AgentID == nil || *actor.AgentID <= 0 || !actor.IsRole("agen", "admin") {
		return "", 0, false
	}
	return "agent", uint64(*actor.AgentID), true
}

func (s *Server) scopedImportBatch(r *http.Request) (*transactionimport.Batch, bool) {
	actor := UserFrom(r.Context())
	if actor == nil || !actor.IsRole("super_admin", "agen", "admin") {
		return nil, false
	}
	scopeKind, scopeID, ok := transactionImportScope(actor)
	if !ok || scopeID == 0 {
		if actor == nil || !actor.IsRole("super_admin") {
			return nil, false
		}
	}
	id, err := strconv.ParseUint(r.PathValue("batch"), 10, 64)
	if err != nil || id == 0 {
		return nil, false
	}
	repo := transactionimport.NewBatchRepository(s.database)
	if actor.IsRole("super_admin") {
		batch, err := repo.GetBatch(r.Context(), id)
		return batch, err == nil
	}
	batch, err := repo.GetScopedBatch(r.Context(), id, scopeKind, scopeID)
	return batch, err == nil && (batch.CreatedByUserID == uint64(actor.ID) || actor.IsRole("agen", "admin"))
}

func (s *Server) handleTransactionImportHistory(w http.ResponseWriter, r *http.Request) {
	actor := UserFrom(r.Context())
	scopeKind, scopeID, ok := transactionImportScope(actor)
	if !ok || scopeID == 0 {
		if actor != nil && actor.IsRole("super_admin") {
			items, err := transactionimport.NewBatchRepository(s.database).ListAllBatches(r.Context(), 100)
			if err != nil {
				writeError(w, r, err)
				return
			}
			public := make([]map[string]any, 0, len(items))
			for _, item := range items {
				public = append(public, publicImportBatch(item))
			}
			httpx.OK(w, map[string]any{"batches": public, "meta": map[string]any{"per_page": 100, "next_cursor": 0}}, "OK", nil)
			return
		}
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	items, err := transactionimport.NewBatchRepository(s.database).ListScopedBatches(r.Context(), scopeKind, scopeID, 100)
	if err != nil {
		writeError(w, r, err)
		return
	}
	public := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if item.CreatedByUserID != uint64(actor.ID) && !actor.IsRole("agen", "admin") {
			continue
		}
		public = append(public, publicImportBatch(item))
	}
	httpx.OK(w, map[string]any{"batches": public, "meta": map[string]any{"per_page": 100, "next_cursor": 0}}, "OK", nil)
}

func (s *Server) handleTransactionImportCreateBatch(w http.ResponseWriter, r *http.Request) {
	actor := UserFrom(r.Context())
	_, scopeID, ok := transactionImportScope(actor)
	if (!ok || scopeID == 0) && !actor.IsRole("super_admin") {
		writeError(w, r, forbiddenError(r.Context()))
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 100 {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Idempotency-Key tidak valid."))
		return
	}
	var request struct {
		SourceID        string `json:"source_id"`
		ContractVersion string `json:"contract_version"`
		NamespaceID     string `json:"business_namespace_id"`
	}
	if err := httpx.DecodeJSON(r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if request.ContractVersion != transactionimport.ContractVersion() {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Versi kontrak sumber tidak didukung."))
		return
	}
	repo := transactionimport.NewBatchRepository(s.database)
	var batch *transactionimport.Batch
	var err error
	if actor.IsRole("super_admin") {
		batch, err = repo.FindBatchBySnapshotOwner(r.Context(), request.SourceID, uint64(actor.ID))
	} else {
		batch, err = repo.FindBatchBySnapshot(r.Context(), request.SourceID, uint64(actor.ID), scopeID)
	}
	if err != nil || batch.BusinessNamespaceID != request.NamespaceID {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	if batch.NamespaceConfigVersion == 0 {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Versi konfigurasi sumber tidak valid."))
		return
	}
	// Captured source and batch share a durable record in this implementation.
	// The operation is idempotent: a retry returns the already-created batch.
	httpx.Created(w, map[string]any{"batch_id": strconv.FormatUint(batch.ID, 10), "state": batch.State, "version": 1, "source_id": request.SourceID, "created_at": batch.CreatedAt}, "Created")
}

func (s *Server) handleTransactionImportSource(w http.ResponseWriter, r *http.Request) {
	actor := UserFrom(r.Context())
	_, scopeID, ok := transactionImportScope(actor)
	if !ok || scopeID == 0 {
		if actor == nil || !actor.IsRole("super_admin") {
			writeError(w, r, notFoundError(r.Context()))
			return
		}
	}
	repo := transactionimport.NewBatchRepository(s.database)
	sourceID := r.PathValue("source")
	var batch *transactionimport.Batch
	var err error
	if actor.IsRole("super_admin") {
		batch, err = repo.FindBatchBySnapshotOwner(r.Context(), sourceID, uint64(actor.ID))
	} else {
		batch, err = repo.FindBatchBySnapshot(r.Context(), sourceID, uint64(actor.ID), scopeID)
	}
	if err != nil {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	var checksum [32]byte
	copy(checksum[:], batch.SnapshotChecksum)
	data, err := (transactionimport.SnapshotStore{PrivateRoot: s.cfg.StorageRoot}).Get(sourceID, checksum)
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Snapshot sumber tidak dapat diverifikasi."))
		return
	}
	var workbook transactionimport.SourceWorkbook
	if json.Unmarshal(data, &workbook) != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Snapshot sumber tidak dapat dibaca."))
		return
	}
	sheets := make([]map[string]any, 0, len(workbook.Sheets))
	for title, rows := range workbook.Sheets {
		headers := []string{}
		samples := [][]string{}
		if len(rows) > 0 {
			for _, cell := range rows[0] {
				headers = append(headers, cell.Display)
			}
			end := min(len(rows), 4)
			for _, row := range rows[1:end] {
				values := []string{}
				for _, cell := range row {
					values = append(values, cell.Display)
				}
				samples = append(samples, values)
			}
		}
		sheets = append(sheets, map[string]any{"sheet_id": title, "title": title, "headers": headers, "sample_rows": samples})
	}
	httpx.OK(w, map[string]any{"source_id": sourceID, "sheets": sheets, "meta": map[string]any{"namespace_config_version": batch.NamespaceConfigVersion, "captured_at": batch.CreatedAt, "media_type": batch.SourceMedia}}, "OK", nil)
}

func (s *Server) handleTransactionImportBatch(w http.ResponseWriter, r *http.Request) {
	batch, ok := s.scopedImportBatch(r)
	if !ok {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	repo := transactionimport.NewBatchRepository(s.database)
	items, err := repo.ListItemsByBatch(r.Context(), batch.ID, 0, 1000)
	if err != nil {
		writeError(w, r, err)
		return
	}
	public := make([]map[string]any, 0, len(items))
	for _, item := range items {
		public = append(public, publicImportItem(item))
	}
	httpx.OK(w, map[string]any{"batch": publicImportBatch(*batch), "items": public}, "OK", nil)
}

func (s *Server) handleTransactionImportItem(w http.ResponseWriter, r *http.Request) {
	batch, ok := s.scopedImportBatch(r)
	if !ok {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	id, err := strconv.ParseUint(r.PathValue("item"), 10, 64)
	if err != nil || id == 0 {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	item, err := transactionimport.NewBatchRepository(s.database).GetItem(r.Context(), id)
	if err != nil || item.ScopeKind != batch.ScopeKind || item.ScopeID != batch.ScopeID {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	var source any
	if data, e := (transactionimport.SnapshotStore{PrivateRoot: s.cfg.StorageRoot}).Get(fmt.Sprintf("%x", batch.SourceSnapshotID), digest32(batch.SnapshotChecksum)); e == nil {
		var workbook transactionimport.SourceWorkbook
		if json.Unmarshal(data, &workbook) == nil {
			if mapping, _, mappingIssues, e := importMappingForBatch(r.Context(), batch, workbook, transactionimport.NewBatchRepository(s.database)); e == nil && len(mappingIssues) == 0 {
				if orders, _ := transactionimport.NormalizeWorkbook(workbook, mapping); len(orders) > 0 {
					for _, order := range orders {
						if order.Fields["source_transaction_ref"].Normalized == item.NormalizedReference {
							source = order
							break
						}
					}
				}
			}
		}
	}
	httpx.OK(w, map[string]any{"item": publicImportItem(*item), "source": source}, "OK", nil)
}

func (s *Server) handleTransactionImportPreview(w http.ResponseWriter, r *http.Request) {
	batch, ok := s.scopedImportBatch(r)
	if !ok {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	actor := UserFrom(r.Context())
	if !s.importActorCanReadFinancial(r.Context()) {
		writeError(w, r, forbiddenError(r.Context()))
		return
	}
	snapshots := transactionimport.SnapshotStore{PrivateRoot: s.cfg.StorageRoot}
	var checksum [32]byte
	copy(checksum[:], batch.SnapshotChecksum)
	data, err := snapshots.Get(fmt.Sprintf("%x", batch.SourceSnapshotID), checksum)
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Snapshot impor tidak dapat diverifikasi."))
		return
	}
	var workbook transactionimport.SourceWorkbook
	if json.Unmarshal(data, &workbook) != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Snapshot impor tidak dapat dibaca."))
		return
	}
	repo := transactionimport.NewBatchRepository(s.database)
	mapping, mappingVersion, mappingIssues, err := importMappingForBatch(r.Context(), batch, workbook, repo)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if len(mappingIssues) > 0 {
		storedMapping, _ := repo.GetColumnMapping(r.Context(), batch.ID)
		var suggestions []transactionimport.MappingEntry
		if storedMapping != nil {
			suggestions = storedMapping.Entries
		} else {
			suggestions = transactionimport.ResolveManualHeaderEntries(workbook)
		}
		httpx.OK(w, map[string]any{"state": "needs_mapping", "transactions": []any{}, "versions": map[string]any{"source_version": fmt.Sprintf("%x", batch.SnapshotChecksum), "mapping_version": mappingVersion, "validation_version": 1, "resolution_version": 1, "preview_version": 1}, "mapping": suggestions, "mapping_issues": mappingIssues, "source_sheets": sourceSheetHeaders(workbook), "fields": transactionimport.ContractFields()}, "Mapping required", nil)
		return
	}
	orders, issues := transactionimport.NormalizeWorkbook(workbook, mapping)
	if len(issues) > 0 {
		httpx.OK(w, map[string]any{"state": "needs_resolution", "transactions": []any{}, "issues": issues}, "Validation required", nil)
		return
	}
	resolutions, err := repo.ListResolutions(r.Context(), batch.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	resolutionVersion := len(resolutions) + 1
	orders, err = transactionimport.ApplyResolutions(orders, resolutions)
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Resolusi tersimpan tidak dapat diterapkan."))
		return
	}
	items := transactionimport.ImportItemsFromOrders(orders, batch.ScopeKind, batch.ScopeID)
	resolver := transactionimport.SQLCanonicalResolver{DB: s.database}
	validation := transactionimport.ValidationResult{ValidationVersion: 1, MappingVersion: mappingVersion, State: "validated", Issues: []transactionimport.FieldIssue{}}
	previewRows := make([]map[string]any, 0, len(orders))
	for i := range items {
		resolved, resolveErr := resolver.ResolveOrder(r.Context(), items[i])
		if resolveErr != nil {
			validation.State = "needs_resolution"
			validation.IssueCounts.Error++
			issue := transactionimport.FieldIssue{Row: i + 1, Code: "canonical_validation_unavailable", Message: "Validasi master PrimeClassy belum tersedia."}
			validation.Issues = append(validation.Issues, issue)
			occurrenceID := items[i].SourceRef
			if occurrenceID == "" {
				occurrenceID = orders[i].Fields["source_invoice_ref"].Normalized
			}
			previewRows = append(previewRows, map[string]any{"occurrence_id": occurrenceID, "source_reference": items[i].SourceRef, "buyer_type": items[i].BuyerType, "classification": "blocked", "canonical_quote": nil, "payment_declaration_count": len(items[i].Payments), "issues": []transactionimport.FieldIssue{issue}})
			continue
		}
		if len(resolved.Issues) == 0 {
			if scopeErr := resolver.ValidateScopePolicy(UserFrom(r.Context()), batch.ScopeKind, batch.ScopeID, resolved.Buyer); scopeErr != nil {
				resolved.Issues = append(resolved.Issues, transactionimport.FieldIssue{Row: i + 1, Field: "buyer_reference", Code: "buyer_out_of_scope", Message: "Pembeli berada di luar cakupan akses."})
			}
		}
		resolved.Issues = append(resolved.Issues, resolver.ValidateAttributionReferences(r.Context(), resolved.Buyer, orders[i])...)
		// CRM orders do not have a consumer address book. The canonical order
		// service rejects AddressID for CRM, so fail before quote preview rather
		// than accidentally resolving an owner's saved consumer address.
		if issue := importBuyerAddressIssue(resolved.Buyer, orders[i]); issue != nil {
			resolved.Issues = append(resolved.Issues, *issue)
		}
		resolved.Issues = append(resolved.Issues, validateImportTargetRequest(orders[i], i+1)...)
		classification := "ready"
		if len(resolved.Issues) > 0 {
			classification = "blocked"
		}
		quoteData := map[string]any(nil)
		if len(resolved.Issues) == 0 {
			quoteService := &checkout.Quoter{Database: s.database, Messages: func(key string, _ ...string) string { return msg(r.Context(), key) }, Shipping: &shipping.Service{DB: s.database, AppKey: s.cfg.AppKey, Config: s.cfg.Shipping}}
			quoteBuyerID := importQuoteActorID(resolved.Buyer)
			q, quoteErr := quoteService.Quote(r.Context(), quoteBuyerID, importQuoteRequest(orders[i], resolved))
			if quoteErr != nil {
				quoteFailureClass, fieldIssues := classifyImportQuoteFailure(quoteErr)
				if len(fieldIssues) > 0 {
					classification = quoteFailureClass
					resolved.Issues = append(resolved.Issues, fieldIssues...)
				} else {
					classification = quoteFailureClass
					resolved.Issues = append(resolved.Issues, transactionimport.FieldIssue{Row: i + 1, Code: "canonical_quote_unavailable", Message: "Kutipan canonical belum tersedia; order tidak dapat dikonfirmasi."})
				}
			} else {
				quoteData = map[string]any{"subtotal": q.SubtotalAmount, "shipping_fee": q.ShippingFeeAmount, "admin_fee": q.AdminFeeAmount, "total": q.TotalAmount, "warnings": q.Warnings}
			}
		}
		occurrenceID := items[i].SourceRef
		if occurrenceID == "" {
			occurrenceID = orders[i].Fields["source_invoice_ref"].Normalized
		}
		paymentDeclarations := importPaymentPreviewDeclarations(orders[i])
		issues := resolved.Issues
		if issues == nil {
			issues = []transactionimport.FieldIssue{}
		}
		previewRows = append(previewRows, map[string]any{"occurrence_id": occurrenceID, "source_reference": items[i].SourceRef, "buyer_type": items[i].BuyerType, "classification": classification, "canonical_quote": quoteData, "payment_declaration_count": len(items[i].Payments), "payment_declarations": paymentDeclarations, "payment_handoff": map[string]any{"state": "awaiting_actor", "verified": false}, "issues": issues})
		for _, issue := range resolved.Issues {
			issue.Row = i + 1
			validation.Issues = append(validation.Issues, issue)
			validation.IssueCounts.Error++
		}
	}
	if validation.IssueCounts.Error > 0 {
		validation.State = "needs_resolution"
	}
	previewID := importPreviewID(batch, actor, resolutionVersion, mappingVersion)
	previewToken, expires, err := s.issueImportPreview(batch, actor, resolutionVersion, mappingVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if batch.State != transactionimport.BatchStateConfirmed && batch.State != transactionimport.BatchStateProcessing && batch.State != transactionimport.BatchStateCompleted && batch.State != transactionimport.BatchStateCompletedWithAttn {
		_ = transactionimport.NewBatchRepository(s.database).SetBatchState(r.Context(), batch.ID, transactionimport.BatchStatePreviewed)
	}
	httpx.OK(w, map[string]any{"preview_id": previewID, "preview_token": previewToken, "preview_version": 1, "versions": map[string]any{"source_version": fmt.Sprintf("%x", batch.SnapshotChecksum), "mapping_version": mappingVersion, "validation_version": 1, "resolution_version": resolutionVersion, "preview_version": 1}, "expires_at": expires, "counts": map[string]int{"total": len(orders), "ready": countPreview(previewRows, "ready"), "blocked": countPreview(previewRows, "blocked"), "warning": countPreview(previewRows, "warning")}, "transactions": previewRows, "meta": map[string]any{"per_page": len(previewRows), "next_cursor": 0}, "state": validation.State, "creates_orders": false, "source_media": batch.SourceMedia, "namespace_config_version": batch.NamespaceConfigVersion, "transaction_count": len(orders), "validation": validation}, "OK", nil)
}

// importQuoteResolutionIssues preserves the canonical quote service's field
// failures for the explicit Import Smart Resolution workflow. Only the
// approved voucher and address hierarchy fields are exposed as resolvable;
// other quote failures remain fail-closed and non-resolvable.
func importQuoteResolutionIssues(err error) []transactionimport.FieldIssue {
	var problem *checkout.Problem
	if !errors.As(err, &problem) || problem == nil || len(problem.Fields) == 0 {
		return nil
	}
	allowed := map[string]bool{
		"voucher_code": true,
		"address_id":   true,
		"province_id":  true,
		"regency_id":   true,
		"district_id":  true,
		"village_id":   true,
	}
	issues := make([]transactionimport.FieldIssue, 0, len(problem.Fields))
	for field, message := range problem.Fields {
		if !allowed[field] {
			continue
		}
		code := "region_invalid"
		if field == "voucher_code" {
			code = "voucher_not_applicable"
		}
		if strings.TrimSpace(message) == "" {
			message = "Nilai kanonis perlu dipilih ulang."
		}
		issues = append(issues, transactionimport.FieldIssue{Field: field, Code: code, Message: message})
	}
	return issues
}

func importBuyerAddressIssue(buyer transactionimport.CanonicalBuyer, order transactionimport.NormalizedOrder) *transactionimport.FieldIssue {
	if buyer.Role != "crm" || strings.TrimSpace(order.Fields["address_id"].Normalized) == "" {
		return nil
	}
	return &transactionimport.FieldIssue{Field: "address_id", Code: "crm_address_book_not_allowed", Message: "Alamat tersimpan hanya tersedia untuk akun konsumen; gunakan alamat tujuan pada data import."}
}

func classifyImportQuoteFailure(err error) (string, []transactionimport.FieldIssue) {
	issues := importQuoteResolutionIssues(err)
	if len(issues) > 0 {
		return "blocked", issues
	}
	return "warning", nil
}

func countPreview(rows []map[string]any, state string) int {
	n := 0
	for _, row := range rows {
		if row["classification"] == state {
			n++
		}
	}
	return n
}

func importPaymentPreviewDeclarations(order transactionimport.NormalizedOrder) []map[string]string {
	declarations := make([]map[string]string, 0, len(order.Payments))
	for _, payment := range order.Payments {
		declarations = append(declarations, map[string]string{
			"source_payment_ref":  payment["source_payment_ref"].Normalized,
			"event_type":          payment["event_type"].Normalized,
			"payment_method":      payment["payment_method"].Normalized,
			"amount":              payment["amount"].Normalized,
			"declared_event_date": payment["declared_event_date"].Normalized,
			"evidence_ref":        payment["evidence_ref"].Normalized,
			"source_event_status": payment["source_event_status"].Normalized,
		})
	}
	return declarations
}

func applyImportResolutions(ctx context.Context, batch *transactionimport.Batch, orders []transactionimport.NormalizedOrder, repo *transactionimport.BatchRepository) ([]transactionimport.NormalizedOrder, error) {
	resolutions, err := repo.ListResolutions(ctx, batch.ID)
	if err != nil {
		return nil, err
	}
	return transactionimport.ApplyResolutions(orders, resolutions)
}

func importMappingForBatch(ctx context.Context, batch *transactionimport.Batch, workbook transactionimport.SourceWorkbook, repo *transactionimport.BatchRepository) (transactionimport.ColumnMapping, int, []transactionimport.FieldIssue, error) {
	stored, err := repo.GetColumnMapping(ctx, batch.ID)
	if err != nil {
		return transactionimport.ColumnMapping{}, 0, nil, err
	}
	if stored != nil {
		mapping, issues := transactionimport.BuildManualMapping(workbook, stored.Entries)
		return mapping, stored.Version, issues, nil
	}
	mapping, err := transactionimport.ResolveHeaders(workbook)
	if err != nil {
		return transactionimport.ColumnMapping{}, 1, []transactionimport.FieldIssue{{Code: "mapping_required", Message: "Pemetaan kolom sumber diperlukan sebelum validasi."}}, nil
	}
	return mapping, 1, nil, nil
}

func sourceSheetHeaders(workbook transactionimport.SourceWorkbook) []map[string]any {
	out := make([]map[string]any, 0, len(workbook.Sheets))
	roles := map[string]string{"Pesanan": "orders", "Detail Pesanan": "items", "Pembayaran": "payments"}
	for title, rows := range workbook.Sheets {
		if strings.EqualFold(strings.TrimSpace(title), "Panduan Pengisian") || strings.EqualFold(strings.TrimSpace(title), "Guide") {
			continue
		}
		role := roles[title]
		if role == "" {
			role = transactionImportRoleForCanonical(transactionImportCanonicalRole(title))
		}
		headers := make([]map[string]any, 0)
		if len(rows) > 0 {
			for index, cell := range rows[0] {
				if strings.TrimSpace(cell.Display) == "" {
					continue
				}
				sample := ""
				if len(rows) > 1 && index < len(rows[1]) {
					sample = rows[1][index].Display
				}
				headers = append(headers, map[string]any{"source_header": cell.Display, "column": index, "sample": sample})
			}
		}
		out = append(out, map[string]any{"source_sheet_role": role, "source_sheet": title, "headers": headers})
	}
	sort.Slice(out, func(i, j int) bool { return fmt.Sprint(out[i]["source_sheet"]) < fmt.Sprint(out[j]["source_sheet"]) })
	return out
}

func transactionImportRoleForCanonical(sheet string) string {
	switch sheet {
	case "Pesanan":
		return "orders"
	case "Detail Pesanan":
		return "items"
	case "Pembayaran":
		return "payments"
	default:
		return ""
	}
}
func transactionImportCanonicalRole(sheet string) string {
	switch strings.ToLower(strings.TrimSpace(sheet)) {
	case "orders", "order", "pesanan":
		return "Pesanan"
	case "items", "order items", "detail pesanan":
		return "Detail Pesanan"
	case "payments", "paymentevents", "pembayaran":
		return "Pembayaran"
	default:
		return ""
	}
}

func validateImportTargetRequest(order transactionimport.NormalizedOrder, row int) []transactionimport.FieldIssue {
	issues := make([]transactionimport.FieldIssue, 0, 3)
	allowed := map[string]map[string]bool{
		"target_order_status":    {"diterima": true, "diproses": true, "dikirim": true, "terkirim": true, "dibatalkan": true, "pengembalian": true, "kembali": true},
		"target_payment_status":  {"unpaid": true, "pending_verification": true, "partially_paid": true, "paid": true, "rejected": true},
		"target_shipment_status": {"pending": true, "in_transit": true, "delivered": true},
	}
	for field, states := range allowed {
		value := strings.TrimSpace(order.Fields[field].Normalized)
		if value == "" {
			continue
		}
		if value == "unsupported" || !states[value] {
			issues = append(issues, transactionimport.FieldIssue{Row: row, Field: field, Code: "target_state_invalid", Message: "Status tujuan tidak dikenal dalam kontrak."})
		}
	}
	return issues
}

func (s *Server) handleTransactionImportResolution(w http.ResponseWriter, r *http.Request) {
	batch, ok := s.scopedImportBatch(r)
	if !ok {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	actor := UserFrom(r.Context())
	if actor == nil || actor.Status != "active" {
		writeError(w, r, forbiddenError(r.Context()))
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) < 8 || len(key) > 100 {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Idempotency-Key tidak valid."))
		return
	}
	var request struct {
		OccurrenceID      string `json:"occurrence_id"`
		Field             string `json:"field"`
		TargetRef         string `json:"target_ref"`
		TargetField       string `json:"target_field"`
		CanonicalEntityID string `json:"canonical_entity_id"`
		ExpectedVersion   int    `json:"expected_resolution_version"`
		Reason            string `json:"reason"`
	}
	if err := httpx.DecodeJSON(r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if request.OccurrenceID == "" || request.CanonicalEntityID == "" || request.ExpectedVersion < 1 || len(strings.TrimSpace(request.Reason)) == 0 || len(request.Reason) > 500 || strings.Trim(r.Header.Get("If-Match"), "\" ") != strconv.Itoa(request.ExpectedVersion) {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Versi atau data resolusi tidak valid."))
		return
	}
	repo := transactionimport.NewBatchRepository(s.database)
	resolutions, err := repo.ListResolutions(r.Context(), batch.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var checksum [32]byte
	copy(checksum[:], batch.SnapshotChecksum)
	data, err := (transactionimport.SnapshotStore{PrivateRoot: s.cfg.StorageRoot}).Get(fmt.Sprintf("%x", batch.SourceSnapshotID), checksum)
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Snapshot sumber tidak dapat diverifikasi."))
		return
	}
	var workbook transactionimport.SourceWorkbook
	if json.Unmarshal(data, &workbook) != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Snapshot sumber tidak dapat dibaca."))
		return
	}
	mapping, _, mappingIssues, err := importMappingForBatch(r.Context(), batch, workbook, repo)
	if err != nil || len(mappingIssues) > 0 {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Mapping sumber tidak valid."))
		return
	}
	orders, _ := transactionimport.NormalizeWorkbook(workbook, mapping)
	orders, err = transactionimport.ApplyResolutions(orders, resolutions)
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Resolusi lama tidak dapat diterapkan."))
		return
	}
	var selected *transactionimport.NormalizedOrder
	for i := range orders {
		ref := orders[i].Fields["source_transaction_ref"].Normalized
		if ref == "" {
			ref = orders[i].Fields["source_invoice_ref"].Normalized
		}
		if ref == request.OccurrenceID {
			selected = &orders[i]
			break
		}
	}
	if selected == nil {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	resolver := transactionimport.SQLCanonicalResolver{DB: s.database}
	resolution := transactionimport.ImportResolution{OccurrenceID: request.OccurrenceID, Field: request.Field, TargetRef: strings.TrimSpace(request.TargetRef), TargetField: strings.TrimSpace(request.TargetField), CanonicalEntityID: strings.TrimSpace(request.CanonicalEntityID), Reason: strings.TrimSpace(request.Reason)}
	if (resolution.TargetRef != "" && resolution.Field != "product" && resolution.Field != "variation") ||
		(resolution.TargetField != "" && resolution.Field != "region") {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Target tidak sesuai dengan domain resolusi."))
		return
	}
	if _, err := transactionimport.ApplyResolutions([]transactionimport.NormalizedOrder{*selected}, []transactionimport.ImportResolution{resolution}); err != nil {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Target resolusi tidak ditemukan atau tidak unik."))
		return
	}
	switch request.Field {
	case "buyer", "crm_customer":
		buyerType := "consumer"
		if request.Field == "crm_customer" {
			buyerType = "crm"
		}
		buyer, resolveErr := resolver.ResolveBuyerByType(r.Context(), batch.ScopeKind, batch.ScopeID, buyerType, resolution.CanonicalEntityID)
		if resolveErr != nil || resolver.ValidateScopePolicy(actor, batch.ScopeKind, batch.ScopeID, buyer) != nil {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Identitas yang dipilih tidak ada atau berada di luar scope."))
			return
		}
	case "product", "variation":
		if resolution.TargetRef == "" {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "target_ref item wajib diisi."))
			return
		}
		canonicalSKU, resolveErr := resolveImportCatalogEntity(r.Context(), s.database, request.Field, resolution.CanonicalEntityID)
		if resolveErr != nil {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Produk atau variasi kanonis tidak aktif atau tidak ditemukan."))
			return
		}
		resolution.CanonicalEntityID = canonicalSKU
	case "voucher":
		var code string
		if err := s.database.QueryRowContext(r.Context(), `SELECT code FROM vouchers WHERE id=? AND agent_id=?`, resolution.CanonicalEntityID, batch.ScopeID).Scan(&code); err != nil {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Voucher aktif tidak ditemukan pada cabang ini."))
			return
		}
		resolution.CanonicalEntityID = code
	case "region":
		if resolution.TargetField != "province_id" && resolution.TargetField != "regency_id" && resolution.TargetField != "district_id" && resolution.TargetField != "village_id" && resolution.TargetField != "address_id" {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "target_field wilayah/alamat tidak valid."))
			return
		}
		if resolution.TargetField == "address_id" {
			buyerID, parseErr := strconv.ParseInt(strings.TrimSpace(selected.Fields["buyer_reference"].Normalized), 10, 64)
			if parseErr != nil || buyerID <= 0 || selected.Fields["buyer_type"].Normalized != "consumer" {
				writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Alamat tersimpan hanya dapat diterapkan pada konsumen."))
				return
			}
			var count int
			if err := s.database.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM konsumen_addresses WHERE id=? AND user_id=?`, resolution.CanonicalEntityID, buyerID).Scan(&count); err != nil || count != 1 {
				writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Alamat tidak dimiliki konsumen yang dipilih."))
				return
			}
		} else if err := validateImportRegionEntity(r.Context(), s.database, resolution.TargetField, resolution.CanonicalEntityID); err != nil {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Wilayah tidak ditemukan atau rantai administrasinya tidak valid."))
			return
		}
	case "sales", "korsal":
		if resolution.TargetRef != "" || resolution.TargetField != "" {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Atribusi berlaku pada transaksi, bukan detail item."))
			return
		}
		entityID, parseErr := strconv.ParseInt(resolution.CanonicalEntityID, 10, 64)
		if parseErr != nil || entityID <= 0 {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "ID atribusi kanonis tidak valid."))
			return
		}
		roles := "r.slug IN ('korsal','korsal-kurir-sub')"
		if request.Field == "sales" {
			roles = "r.slug IN ('sales','sales-kurir-sub')"
		}
		var count int
		query := `SELECT COUNT(*) FROM users u JOIN roles r ON r.id=u.role_id WHERE u.id=? AND u.agent_id=? AND u.deleted_at IS NULL AND u.status='active' AND ` + roles
		if err := s.database.QueryRowContext(r.Context(), query, entityID, batch.ScopeID).Scan(&count); err != nil || count != 1 {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Aktor atribusi kanonis tidak aktif atau berada di luar cabang."))
			return
		}
	default:
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Field resolusi tidak dikenal."))
		return
	}
	keyHash := sha256.Sum256([]byte(fmt.Sprintf("transaction-import-resolution:%d:%d:%s", batch.ID, actor.ID, key)))
	version, err := repo.RecordResolution(r.Context(), batch.ID, uint64(actor.ID), keyHash, resolution, request.ExpectedVersion)
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Resolusi tidak dapat disimpan; jalankan validasi ulang."))
		return
	}
	httpx.OK(w, map[string]any{"occurrence_id": request.OccurrenceID, "resolution_version": version, "validation_state": "needs_revalidation"}, "Resolusi disimpan.", nil)
}

func (s *Server) handleTransactionImportConfirm(w http.ResponseWriter, r *http.Request) {
	batch, ok := s.scopedImportBatch(r)
	if !ok {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	actor := UserFrom(r.Context())
	if actor == nil || !actor.IsRole("agen", "admin", "super_admin") {
		writeError(w, r, forbiddenError(r.Context()))
		return
	}
	idem := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(idem) < 8 || len(idem) > 100 {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Idempotency-Key tidak valid."))
		return
	}
	keyHash := sha256.Sum256([]byte(fmt.Sprintf("transaction-import-confirm:%d:%d:%s", batch.ID, actor.ID, idem)))
	var request struct {
		PreviewID         string `json:"preview_id"`
		ConfirmationToken string `json:"confirmation_token"`
		Versions          struct {
			SourceVersion     string `json:"source_version"`
			MappingVersion    int    `json:"mapping_version"`
			ValidationVersion int    `json:"validation_version"`
			ResolutionVersion int    `json:"resolution_version"`
			PreviewVersion    int    `json:"preview_version"`
		} `json:"versions"`
		OccurrenceIDs []string `json:"occurrence_ids"`
	}
	if err := httpx.DecodeJSON(r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	batchRepo := transactionimport.NewBatchRepository(s.database)
	storedMapping, mappingErr := batchRepo.GetColumnMapping(r.Context(), batch.ID)
	mappingVersion := 1
	if storedMapping != nil {
		mappingVersion = storedMapping.Version
	}
	resolutions, resolutionErr := batchRepo.ListResolutions(r.Context(), batch.ID)
	resolutionVersion := len(resolutions) + 1
	if mappingErr != nil || resolutionErr != nil || request.PreviewID == "" || request.ConfirmationToken == "" || len(request.OccurrenceIDs) == 0 || !s.verifyImportPreview(request.ConfirmationToken, batch, actor, resolutionVersion, mappingVersion) {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Preview kedaluwarsa atau tidak cocok."))
		return
	}
	previewID := importPreviewID(batch, actor, resolutionVersion, mappingVersion)
	if request.PreviewID != previewID || strings.Trim(r.Header.Get("If-Match"), "\" ") != previewID || request.Versions.SourceVersion != fmt.Sprintf("%x", batch.SnapshotChecksum) || request.Versions.MappingVersion != mappingVersion || request.Versions.ValidationVersion != 1 || request.Versions.ResolutionVersion != resolutionVersion || request.Versions.PreviewVersion != 1 {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Versi preview berubah; jalankan validasi ulang."))
		return
	}
	if batch.State == transactionimport.BatchStateConfirmed || batch.State == transactionimport.BatchStateProcessing || batch.State == transactionimport.BatchStateCompleted || batch.State == transactionimport.BatchStateCompletedWithAttn {
		confirmed, confirmErr := transactionimport.NewBatchRepository(s.database).ConfirmBatch(r.Context(), batch.ID, uint64(actor.ID), keyHash)
		if confirmErr == nil && confirmed {
			httpx.WriteJSON(w, http.StatusAccepted, httpx.Envelope{Success: true, Message: "Import sudah dikonfirmasi.", Data: map[string]any{"execution_job_id": strconv.FormatUint(batch.ID, 10), "state": batch.State, "accepted": 0, "rejected": 0}})
			return
		}
		writeError(w, r, httpx.NewError(http.StatusConflict, "Batch sudah dikonfirmasi dengan kunci lain."))
		return
	}
	if batch.State != transactionimport.BatchStatePreviewed {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Batch belum memiliki preview yang dapat dikonfirmasi."))
		return
	}
	namespaceService := &transactionimport.NamespaceService{DB: s.database, Actor: actor}
	ns, err := namespaceService.Authorize(r.Context(), batch.BusinessNamespaceID)
	if err != nil || ns.ConfigVersion != batch.NamespaceConfigVersion || ns.Status != "active" {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Konfigurasi namespace berubah."))
		return
	}
	var checksum [32]byte
	copy(checksum[:], batch.SnapshotChecksum)
	data, err := (transactionimport.SnapshotStore{PrivateRoot: s.cfg.StorageRoot}).Get(fmt.Sprintf("%x", batch.SourceSnapshotID), checksum)
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Snapshot sumber tidak dapat diverifikasi."))
		return
	}
	var workbook transactionimport.SourceWorkbook
	if json.Unmarshal(data, &workbook) != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Snapshot sumber tidak dapat dibaca."))
		return
	}
	mapping, mappingVersion, mappingIssues, err := importMappingForBatch(r.Context(), batch, workbook, batchRepo)
	if err != nil || len(mappingIssues) > 0 {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Mapping sumber tidak lagi valid."))
		return
	}
	orders, issues := transactionimport.NormalizeWorkbook(workbook, mapping)
	if len(issues) > 0 || len(orders) == 0 {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Sumber perlu diperbaiki sebelum dikonfirmasi."))
		return
	}
	orders, err = applyImportResolutions(r.Context(), batch, orders, transactionimport.NewBatchRepository(s.database))
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Resolusi tersimpan tidak dapat diterapkan."))
		return
	}
	requested := make(map[string]bool, len(request.OccurrenceIDs))
	for _, id := range request.OccurrenceIDs {
		if id == "" || requested[id] {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Daftar transaksi konfirmasi tidak valid."))
			return
		}
		requested[id] = true
	}
	resolver := transactionimport.SQLCanonicalResolver{DB: s.database}
	eligible := make([]transactionimport.PreparedImportOrder, 0, len(orders))
	for _, order := range orders {
		ref := order.Fields["source_transaction_ref"].Normalized
		if ref == "" {
			ref = order.Fields["source_invoice_ref"].Normalized
		}
		if !requested[ref] {
			continue
		}
		prepared, prepErr := transactionimport.PrepareImportOrders(ns, []transactionimport.NormalizedOrder{order})
		if prepErr != nil || len(prepared) != 1 {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Identitas transaksi sumber tidak valid."))
			return
		}
		resolved, resolveErr := resolver.ResolveOrder(r.Context(), prepared[0].ImportItem)
		if resolveErr != nil || len(resolved.Issues) > 0 || len(resolved.Lines) != len(order.Details) || resolver.ValidateScopePolicy(actor, batch.ScopeKind, batch.ScopeID, resolved.Buyer) != nil {
			writeError(w, r, httpx.NewError(http.StatusConflict, "Transaksi terpilih tidak lolos validasi canonical."))
			return
		}
		if targetIssues := validateImportTargetRequest(order, 0); len(targetIssues) > 0 || len(resolver.ValidateAttributionReferences(r.Context(), resolved.Buyer, order)) > 0 {
			writeError(w, r, httpx.NewError(http.StatusConflict, "Status atau atribusi sumber tidak lolos rekonsiliasi kanonis."))
			return
		}
		digest, digestErr := transactionimport.FingerprintCanonicalResolvedOrder(order, resolved.Buyer, resolved.Lines, resolved.ResolvedPaymentMethodCode)
		if digestErr != nil {
			writeError(w, r, httpx.NewError(http.StatusConflict, "Fingerprint canonical tidak tersedia."))
			return
		}
		quoteService := &checkout.Quoter{Database: s.database, Messages: func(key string, _ ...string) string { return msg(r.Context(), key) }, Shipping: &shipping.Service{DB: s.database, AppKey: s.cfg.AppKey, Config: s.cfg.Shipping}}
		quoteBuyerID := importQuoteActorID(resolved.Buyer)
		if _, quoteErr := quoteService.Quote(r.Context(), quoteBuyerID, importQuoteRequest(order, resolved)); quoteErr != nil {
			writeError(w, r, httpx.NewError(http.StatusConflict, "Kutipan atau ketersediaan canonical berubah; jalankan preview ulang."))
			return
		}
		prepared[0].CanonicalPayloadFingerprint = digest
		eligible = append(eligible, prepared[0])
	}
	for ref := range requested {
		found := false
		for _, candidate := range eligible {
			if candidate.Identity.Reference == ref || candidate.Identity.SecondaryReference == ref {
				found = true
				break
			}
		}
		if !found {
			writeError(w, r, httpx.NewError(http.StatusConflict, "Transaksi yang dipilih tidak tersedia atau terblokir."))
			return
		}
	}
	if len(eligible) == 0 {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Tidak ada transaksi yang siap dikonfirmasi."))
		return
	}
	items, err := batchRepo.CreateSourceImport(r.Context(), actor.ID, batch.ID, eligible)
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Identitas transaksi berubah atau sudah direkonsiliasi."))
		return
	}
	if err := batchRepo.SetBatchState(r.Context(), batch.ID, transactionimport.BatchStatePreviewed); err != nil {
		writeError(w, r, err)
		return
	}
	byRef := make(map[string]transactionimport.PreparedImportOrder, len(eligible))
	for _, candidate := range eligible {
		byRef[candidate.Identity.Reference] = candidate
	}
	snapshotStore := transactionimport.SnapshotStore{PrivateRoot: s.cfg.StorageRoot}
	accepted := 0
	for _, item := range items {
		if item.ExecutionState != transactionimport.ItemStateReady {
			continue
		}
		candidate, found := byRef[item.NormalizedReference]
		if !found {
			writeError(w, r, httpx.NewError(http.StatusConflict, "Payload transaksi tidak cocok dengan identity."))
			return
		}
		if err := batchRepo.SaveConfirmedPayload(r.Context(), batch.ID, item.ID, uint64(actor.ID), batch.NamespaceConfigVersion, candidate.CanonicalPayloadFingerprint, candidate.SourceNormalized, snapshotStore); err != nil {
			writeError(w, r, err)
			return
		}
		accepted++
	}
	if accepted == 0 {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Tidak ada transaksi baru yang siap dieksekusi."))
		return
	}
	confirmed, err := batchRepo.ConfirmBatch(r.Context(), batch.ID, uint64(actor.ID), keyHash)
	if err != nil || !confirmed {
		if err == nil {
			err = transactionimport.ErrBatchConflict
		}
		writeError(w, r, httpx.NewError(http.StatusConflict, "Konfirmasi tidak dapat dikomit. Jalankan rekonsiliasi batch."))
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, httpx.Envelope{Success: true, Message: "Import dikonfirmasi dan masuk antrean eksekusi.", Data: map[string]any{"execution_job_id": strconv.FormatUint(batch.ID, 10), "state": transactionimport.BatchStateConfirmed, "accepted": accepted, "rejected": len(orders) - accepted}})
}

func (s *Server) handleTransactionImportResume(w http.ResponseWriter, r *http.Request) {
	batch, ok := s.scopedImportBatch(r)
	if !ok {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	actor := UserFrom(r.Context())
	if actor == nil || actor.ID <= 0 || actor.Status != "active" || !actor.IsRole("super_admin", "agen", "admin") {
		writeError(w, r, forbiddenError(r.Context()))
		return
	}
	namespace, err := (&transactionimport.NamespaceService{DB: s.database, Actor: actor}).Authorize(r.Context(), batch.BusinessNamespaceID)
	if err != nil || namespace.ConfigVersion != batch.NamespaceConfigVersion || namespace.Status != "active" {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Namespace atau otorisasi berubah; resume diblokir."))
		return
	}
	var request struct {
		OccurrenceIDs    []string                `json:"occurrence_ids"`
		ExpectedVersions importOperationVersions `json:"expected_versions"`
		Reason           string                  `json:"reason"`
	}
	if err := httpx.DecodeJSON(r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if len(request.OccurrenceIDs) == 0 || len(request.OccurrenceIDs) > 100 || len(strings.TrimSpace(request.Reason)) == 0 || len(request.Reason) > 500 {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Occurrence dan alasan resume wajib diisi."))
		return
	}
	repo := transactionimport.NewBatchRepository(s.database)
	if !s.importOperationVersionsMatch(r.Context(), repo, batch.ID, request.ExpectedVersions) {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Versi batch berubah; jalankan pemeriksaan ulang."))
		return
	}
	items, err := repo.ListItemsByBatch(r.Context(), batch.ID, 0, 1000)
	if err != nil {
		writeError(w, r, err)
		return
	}
	byRef := make(map[string]transactionimport.Item, len(items))
	for _, item := range items {
		byRef[item.NormalizedReference] = item
	}
	accepted := 0
	for _, ref := range request.OccurrenceIDs {
		item, found := byRef[ref]
		if !found {
			writeError(w, r, notFoundError(r.Context()))
			return
		}
		key := sha256.Sum256([]byte(fmt.Sprintf("transaction-import-resume:%d:%d:%d:%s:%s", batch.ID, actor.ID, item.ID, strings.TrimSpace(request.Reason), ref)))
		if err := repo.ResumeRetryableItem(r.Context(), batch.ID, item.ID, uint64(actor.ID), key); err != nil {
			writeError(w, r, httpx.NewError(http.StatusConflict, "Transaksi belum aman untuk di-resume. Rekonsiliasi commit terlebih dahulu."))
			return
		}
		accepted++
	}
	httpx.OK(w, map[string]any{"execution_job_id": strconv.FormatUint(batch.ID, 10), "accepted_occurrences": accepted, "state": transactionimport.BatchStateProcessing}, "Resume disiapkan.", nil)
}

func (s *Server) handleTransactionImportReconcile(w http.ResponseWriter, r *http.Request) {
	batch, ok := s.scopedImportBatch(r)
	if !ok {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	actor := UserFrom(r.Context())
	if actor == nil || actor.Status != "active" || !actor.IsRole("super_admin", "agen", "admin") {
		writeError(w, r, forbiddenError(r.Context()))
		return
	}
	var request struct {
		OccurrenceIDs    []string                `json:"occurrence_ids"`
		ExpectedVersions importOperationVersions `json:"expected_versions"`
	}
	if err := httpx.DecodeJSON(r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if len(request.OccurrenceIDs) == 0 || len(request.OccurrenceIDs) > 100 || !s.importOperationVersionsMatch(r.Context(), transactionimport.NewBatchRepository(s.database), batch.ID, request.ExpectedVersions) {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Occurrence atau versi rekonsiliasi tidak valid."))
		return
	}
	items, err := transactionimport.NewBatchRepository(s.database).ListItemsByBatch(r.Context(), batch.ID, 0, 1000)
	if err != nil {
		writeError(w, r, err)
		return
	}
	byRef := make(map[string]transactionimport.Item, len(items))
	for _, item := range items {
		byRef[item.NormalizedReference] = item
	}
	worker := &transactionimport.ExecutionWorker{DB: s.database, Snapshots: transactionimport.SnapshotStore{PrivateRoot: s.cfg.StorageRoot}, Owner: fmt.Sprintf("reconcile-%d-%d", actor.ID, batch.ID), Lease: 2 * time.Minute}
	results := make([]transactionimport.ReconciliationResult, 0, len(request.OccurrenceIDs))
	for _, ref := range request.OccurrenceIDs {
		item, found := byRef[ref]
		if !found {
			writeError(w, r, notFoundError(r.Context()))
			return
		}
		result, reconcileErr := worker.ReconcileOccurrence(r.Context(), batch.ID, item.ID, uint64(actor.ID))
		if reconcileErr != nil && result.Classification != "unresolved" {
			writeError(w, r, httpx.NewError(http.StatusConflict, "Rekonsiliasi tidak dapat menyimpulkan efek canonical."))
			return
		}
		results = append(results, result)
	}
	httpx.OK(w, map[string]any{"occurrences": results}, "Rekonsiliasi selesai.", nil)
}

type importOperationVersions struct {
	SourceVersion     string `json:"source_version"`
	MappingVersion    int    `json:"mapping_version"`
	ValidationVersion int    `json:"validation_version"`
	ResolutionVersion int    `json:"resolution_version"`
	PreviewVersion    int    `json:"preview_version"`
}

func (s *Server) importOperationVersionsMatch(ctx context.Context, repo *transactionimport.BatchRepository, batchID uint64, versions importOperationVersions) bool {
	batch, err := repo.GetBatch(ctx, batchID)
	if err != nil || versions.SourceVersion != fmt.Sprintf("%x", batch.SnapshotChecksum) {
		return false
	}
	resolutions, err := repo.ListResolutions(ctx, batchID)
	if err != nil {
		return false
	}
	stored, err := repo.GetColumnMapping(ctx, batchID)
	if err != nil {
		return false
	}
	mappingVersion := 1
	if stored != nil {
		mappingVersion = stored.Version
	}
	return versions.MappingVersion == mappingVersion && versions.ValidationVersion == 1 && versions.ResolutionVersion == len(resolutions)+1 && versions.PreviewVersion == 1
}

func importQuoteRequest(order transactionimport.NormalizedOrder, resolved transactionimport.CanonicalValidationResult) checkout.QuoteRequest {
	fields := order.Fields
	destination := checkout.Destination{RecipientName: stringPointer(fields["recipient_name"].Normalized), RecipientPhone: stringPointer(fields["recipient_phone"].Normalized), AddressLine: stringPointer(fields["address_line"].Normalized), PostalCode: stringPointer(fields["postal_code"].Normalized), ProvinceID: stringPointer(fields["province_id"].Normalized), RegencyID: stringPointer(fields["regency_id"].Normalized), DistrictID: stringPointer(fields["district_id"].Normalized), VillageID: stringPointer(fields["village_id"].Normalized)}
	if value := fields["address_id"].Normalized; value != "" {
		if id, err := strconv.ParseInt(value, 10, 64); err == nil && id > 0 {
			destination.AddressID = &id
		}
	}
	if value := fields["latitude"].Normalized; value != "" {
		if f, err := strconv.ParseFloat(value, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			destination.Latitude = &f
		}
	}
	if value := fields["longitude"].Normalized; value != "" {
		if f, err := strconv.ParseFloat(value, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			destination.Longitude = &f
		}
	}
	lines := make([]checkout.QuoteLine, 0, len(order.Details))
	for i, detail := range order.Details {
		if i >= len(resolved.Lines) {
			continue
		}
		line := checkout.QuoteLine{ProductID: resolved.Lines[i].ProductID, Quantity: mustInt(detail["quantity"].Normalized)}
		line.ProductVariationID = resolved.Lines[i].VariationID
		lines = append(lines, line)
	}
	var shippingMethod *string
	if v := fields["shipping_method"].Normalized; v != "" {
		shippingMethod = &v
	}
	var voucherCode *string
	if v := strings.TrimSpace(fields["voucher_code"].Normalized); v != "" {
		voucherCode = &v
	}
	return checkout.QuoteRequest{Lines: lines, Destination: destination, ShippingMethod: shippingMethod, VoucherCode: voucherCode}
}

// CRM-origin orders have no consumer account ID. Their canonical owner is the
// in-scope sales/korsal user whose branch owns the CRM customer; using that
// owner lets the existing Quoter resolve the correct branch while keeping
// customer-address lookup unavailable to CRM imports.
func importQuoteActorID(buyer transactionimport.CanonicalBuyer) int64 {
	if buyer.Role == "crm" {
		return buyer.OwnerUserID
	}
	return buyer.ID
}

func stringPointer(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
func mustInt(v string) int { n, _ := strconv.Atoi(v); return n }

func (s *Server) importActorCanReadFinancial(ctx context.Context) bool {
	actor := UserFrom(ctx)
	return actor != nil && actor.IsRole("super_admin", "agen", "admin")
}

func (s *Server) handleTransactionImportReport(w http.ResponseWriter, r *http.Request) {
	batch, ok := s.scopedImportBatch(r)
	if !ok {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	items, err := transactionimport.NewBatchRepository(s.database).ListItemsByBatch(r.Context(), batch.ID, 0, 1000)
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=transaction-import-%d.csv", batch.ID))
	w.WriteHeader(http.StatusOK)
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"source_reference", "state", "canonical_order_id"})
	for _, item := range items {
		_ = writer.Write([]string{safeCSVCell(item.NormalizedReference), string(item.ExecutionState), nullableID(item.CanonicalOrderID)})
	}
	writer.Flush()
}

func containsSourceMedia(media []string, want string) bool {
	for _, value := range media {
		if value == want {
			return true
		}
	}
	return false
}

func (s *Server) handleTransactionImportTemplateMetadata(w http.ResponseWriter, r *http.Request) {
	fields := transactionimport.ContractFields()
	namespaces, err := (&transactionimport.NamespaceService{DB: s.database, Actor: UserFrom(r.Context())}).ListActive(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	available := make([]map[string]any, 0, len(namespaces))
	for _, ns := range namespaces {
		if containsSourceMedia(ns.AllowedSourceMedia, "xlsx") || containsSourceMedia(ns.AllowedSourceMedia, "google_sheets") {
			grants := make([]map[string]any, 0, len(ns.GoogleSourceGrants))
			for _, grant := range ns.GoogleSourceGrants {
				grants = append(grants, map[string]any{"google_source_id": grant.GoogleSourceID, "sheet_titles": grant.SheetTitles})
			}
			available = append(available, map[string]any{"namespace_id": ns.NamespaceID, "display_name": ns.DisplayName, "config_version": ns.ConfigVersion, "allowed_source_media": ns.AllowedSourceMedia, "google_source_grants": grants})
		}
	}
	base := "/api/v1/agent/transaction-imports/templates/"
	actor := UserFrom(r.Context())
	httpx.OK(w, map[string]any{"contract_version": transactionimport.ContractVersion(), "worksheets": transactionimport.WorksheetNames(), "fields": fields, "business_namespaces": available, "google_sheets_available": s.cfg.GoogleSheets.Enabled && strings.TrimSpace(s.cfg.GoogleSheets.CredentialsPath) != "", "example_available": canDownloadTransactionImportExample(actor, s.cfg.TransactionImportExampleAgentID) && s.transactionImportExampleExists(), "templates": map[string]string{"blank": base + "blank", "example": base + "example"}}, "OK", nil)
}

func canDownloadTransactionImportExample(actor *auth.User, agentID int64) bool {
	if actor == nil || actor.Status != "active" || agentID <= 0 {
		return false
	}
	switch actor.Role {
	case "super_admin":
		return true
	case "agen":
		return actor.ID == agentID && actor.AgentID != nil && *actor.AgentID == agentID
	case "admin":
		return actor.AgentID != nil && *actor.AgentID == agentID
	default:
		return false
	}
}

func (s *Server) transactionImportExamplePath() string {
	if s.cfg.TransactionImportExampleAgentID <= 0 || strings.TrimSpace(s.cfg.StorageRoot) == "" {
		return ""
	}
	return filepath.Join(s.cfg.StorageRoot, "private", "transaction-import", "examples", fmt.Sprintf("agent-%d.xlsx", s.cfg.TransactionImportExampleAgentID))
}

func (s *Server) transactionImportExampleExists() bool {
	path := s.transactionImportExamplePath()
	if path == "" {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0077 == 0 && info.Size() > 0 && info.Size() <= 8<<20
}

func (s *Server) readTransactionImportExample() ([]byte, error) {
	path := s.transactionImportExamplePath()
	if path == "" {
		return nil, os.ErrNotExist
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() <= 0 || info.Size() > 8<<20 {
		return nil, os.ErrNotExist
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
	if err != nil || len(data) == 0 || len(data) > 8<<20 {
		return nil, os.ErrNotExist
	}
	return data, nil
}

func writeNamespaceServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, transactionimport.ErrNamespaceForbidden):
		writeError(w, r, httpx.NewError(http.StatusForbidden, "Akses pengelolaan namespace ditolak."))
	case errors.Is(err, transactionimport.ErrNamespaceInvalid):
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Data namespace tidak valid."))
	case errors.Is(err, transactionimport.ErrNamespaceDuplicate):
		writeError(w, r, httpx.NewError(http.StatusConflict, "Identitas sumber sudah terdaftar pada cabang ini."))
	case errors.Is(err, transactionimport.ErrNamespaceConcurrency):
		writeError(w, r, httpx.NewError(http.StatusConflict, "Konfigurasi namespace telah berubah; muat ulang sebelum menyimpan."))
	case errors.Is(err, transactionimport.ErrNamespaceNotFound):
		writeError(w, r, httpx.NewError(http.StatusNotFound, "Namespace tidak ditemukan."))
	default:
		writeError(w, r, err)
	}
}

func (s *Server) handleTransactionImportNamespaceList(w http.ResponseWriter, r *http.Request) {
	service := &transactionimport.NamespaceService{DB: s.database, Actor: UserFrom(r.Context())}
	items, err := service.ListManageable(r.Context())
	if err != nil {
		writeNamespaceServiceError(w, r, err)
		return
	}
	branches := []transactionimport.AgentNamespaceScope{}
	if service.Actor.Role == "super_admin" {
		branches, err = service.AgentBranches(r.Context())
		if err != nil {
			writeError(w, r, err)
			return
		}
	}
	httpx.OK(w, map[string]any{"namespaces": items, "agent_scopes": branches, "actor_role": service.Actor.Role}, "OK", nil)
}

func (s *Server) handleTransactionImportNamespaceCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var body struct {
		DisplayName            string `json:"display_name"`
		BusinessSourceIdentity string `json:"business_source_identity"`
		AgentScopeID           uint64 `json:"agent_scope_id"`
		TransactionRefUnique   bool   `json:"transaction_ref_unique"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, r, httpx.NewError(http.StatusBadRequest, "Permintaan namespace tidak valid."))
		return
	}
	actor := UserFrom(r.Context())
	service := &transactionimport.NamespaceService{DB: s.database, Actor: actor}
	created, err := service.Create(r.Context(), transactionimport.NamespaceCreateInput{DisplayName: body.DisplayName, BusinessSourceIdentity: body.BusinessSourceIdentity, ScopeKind: "agent", ScopeID: body.AgentScopeID, ReferencePolicy: transactionimport.ReferencePolicy{TransactionRefUnique: body.TransactionRefUnique}, AllowedSourceMedia: []string{"xlsx"}, Status: "active"})
	if err != nil {
		writeNamespaceServiceError(w, r, err)
		return
	}
	httpx.Created(w, created, "Namespace created")
}

func (s *Server) handleTransactionImportNamespaceUpdate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var body struct {
		ExpectedVersion uint64 `json:"expected_version"`
		DisplayName     string `json:"display_name"`
		Status          string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, r, httpx.NewError(http.StatusBadRequest, "Permintaan namespace tidak valid."))
		return
	}
	service := &transactionimport.NamespaceService{DB: s.database, Actor: UserFrom(r.Context())}
	updated, err := service.Update(r.Context(), r.PathValue("namespace"), transactionimport.NamespaceUpdateInput{ExpectedVersion: body.ExpectedVersion, DisplayName: body.DisplayName, Status: body.Status})
	if err != nil {
		writeNamespaceServiceError(w, r, err)
		return
	}
	httpx.OK(w, updated, "Namespace updated", nil)
}

func (s *Server) handleTransactionImportTemplateDownload(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("template")
	var data []byte
	var name string
	var err error
	if kind == "example" {
		if !canDownloadTransactionImportExample(UserFrom(r.Context()), s.cfg.TransactionImportExampleAgentID) {
			writeError(w, r, notFoundError(r.Context()))
			return
		}
		data, err = s.readTransactionImportExample()
		name = "PrimeClassy-Import-Template-Example.xlsx"
	} else {
		data, name, err = transactionimport.TemplateWorkbook(kind)
	}
	if err != nil {
		if kind == "example" {
			writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Template contoh privat belum tersedia."))
		} else {
			writeError(w, r, notFoundError(r.Context()))
		}
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleTransactionImportUnavailable(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Operasi impor ini belum tersedia."))
}

// handleTransactionImportEvidence hands a single confirmed source payment event
// to the existing order proof workflow. The canonical service owns validation,
// private media storage and Finance verification; this adapter never records a
// source declaration as a verified payment.
func (s *Server) handleTransactionImportEvidence(w http.ResponseWriter, r *http.Request) {
	batch, ok := s.scopedImportBatch(r)
	if !ok {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	itemID, err := strconv.ParseUint(r.PathValue("item"), 10, 64)
	if err != nil || itemID == 0 {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	repo := transactionimport.NewBatchRepository(s.database)
	items, err := repo.ListItemsByBatch(r.Context(), batch.ID, 0, 1000)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var item *transactionimport.Item
	for i := range items {
		if items[i].ID == itemID {
			item = &items[i]
			break
		}
	}
	if item == nil || item.CanonicalOrderID == nil || item.ExecutionState != transactionimport.ItemStateAwaitingActor {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	actor := UserFrom(r.Context())
	if actor == nil || !actor.IsRole("super_admin", "agen", "admin") {
		writeError(w, r, forbiddenError(r.Context()))
		return
	}
	var orderAgent int64
	if err := s.database.QueryRowContext(r.Context(), `SELECT agent_id FROM orders WHERE id=?`, *item.CanonicalOrderID).Scan(&orderAgent); err != nil || (!actor.IsRole("super_admin") && (actor.AgentID == nil || *actor.AgentID != orderAgent)) {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	if batch.ScopeKind != "agent" || batch.ScopeID != uint64(orderAgent) {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, (8<<20)+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, r, httpx.NewError(http.StatusBadRequest, "Form bukti pembayaran tidak valid."))
		return
	}
	form, err := readPaymentForm(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	proofErrors := fieldErrors{}
	validateImageFile(r.Context(), proofErrors, "proof", form.files["proof"], true)
	if err := proofErrors.fail(r.Context()); err != nil {
		writeError(w, r, err)
		return
	}
	sourcePaymentRef := strings.TrimSpace(r.FormValue("source_payment_ref"))
	if sourcePaymentRef == "" || len(sourcePaymentRef) > 120 {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Referensi pembayaran sumber wajib dipilih."))
		return
	}
	refs, err := repo.ListExecutionPayloads(r.Context(), batch.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	ref, found := refs[itemID]
	if !found {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Payload pembayaran terkonfirmasi tidak tersedia."))
		return
	}
	checksumBytes, err := hex.DecodeString(ref.Checksum)
	if err != nil || len(checksumBytes) != 32 {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Payload pembayaran tidak dapat diverifikasi."))
		return
	}
	var checksum [32]byte
	copy(checksum[:], checksumBytes)
	encoded, err := (transactionimport.SnapshotStore{PrivateRoot: s.cfg.StorageRoot}).Get(ref.StorageKey, checksum)
	var payload transactionimport.ConfirmedPayload
	if err != nil || json.Unmarshal(encoded, &payload) != nil || payload.BatchID != batch.ID || payload.ItemID != itemID || payload.NamespaceVersion != batch.NamespaceConfigVersion || uint64(payload.ActorID) != batch.CreatedByUserID {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Payload pembayaran tidak dapat diverifikasi."))
		return
	}
	service := s.paymentService(r)
	isCod, err := service.OrderIsCod(r.Context(), int64(*item.CanonicalOrderID))
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Tipe pembayaran order kanonis tidak dapat dibaca."))
		return
	}
	methodCode, err := service.OrderPaymentCode(r.Context(), int64(*item.CanonicalOrderID))
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Metode pembayaran order kanonis tidak dapat dibaca."))
		return
	}
	if !validImportEvidenceHandoff(payload.Order, sourcePaymentRef, isCod, methodCode) {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Referensi, jenis, atau metode deklarasi tidak cocok dengan alur pembayaran order kanonis."))
		return
	}
	var paymentTransactionID int64
	var selectedDeclaredAmount string
	for _, declaration := range payload.Order.Payments {
		if declaration["source_payment_ref"].Normalized == sourcePaymentRef {
			selectedDeclaredAmount = declaration["amount"].Normalized
			break
		}
	}
	err = s.database.QueryRowContext(r.Context(), `SELECT id FROM payment_transactions
		WHERE order_id=? AND JSON_UNQUOTE(JSON_EXTRACT(raw_payload,'$.import_source_payment_ref'))=?
	ORDER BY id DESC LIMIT 1`, *item.CanonicalOrderID, sourcePaymentRef).Scan(&paymentTransactionID)
	if errors.Is(err, sql.ErrNoRows) && isCod {
		for _, declaration := range payload.Order.Payments {
			if declaration["source_payment_ref"].Normalized != sourcePaymentRef || declaration["event_type"].Normalized != "cod_collection" {
				continue
			}
			amount, parseErr := strconv.ParseFloat(declaration["amount"].Normalized, 64)
			if parseErr == nil && amount > 0 {
				transaction, requestErr := service.RequestImportedCODCollection(r.Context(), int64(*item.CanonicalOrderID), actor.ID, actor.Role, sourcePaymentRef, amount)
				if requestErr != nil {
					writeError(w, r, paymentError(r.Context(), requestErr))
					return
				}
				paymentTransactionID = transaction.ID
			}
			break
		}
	}
	if errors.Is(err, sql.ErrNoRows) && !isCod {
		for _, declaration := range payload.Order.Payments {
			if declaration["source_payment_ref"].Normalized != sourcePaymentRef {
				continue
			}
			eventType := declaration["event_type"].Normalized
			if eventType != "installment" && eventType != "settlement" && eventType != "additional_payment" {
				break
			}
			amount, parseErr := strconv.ParseFloat(declaration["amount"].Normalized, 64)
			if parseErr != nil || amount <= 0 {
				break
			}
			transaction, _, requestErr := service.RequestInstallment(r.Context(), orders.InstallmentInput{OrderID: int64(*item.CanonicalOrderID), ActorID: actor.ID, ActorRole: actor.Role, Amount: amount, Channel: "transfer", ImportSourcePaymentRef: sourcePaymentRef})
			if requestErr != nil {
				writeError(w, r, paymentError(r.Context(), requestErr))
				return
			}
			paymentTransactionID = transaction.ID
			break
		}
	}
	if paymentTransactionID == 0 {
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Transaksi pembayaran kanonis tidak dapat dicari."))
			return
		}
		writeError(w, r, httpx.NewError(http.StatusConflict, "Event ini belum memiliki transaksi pembayaran kanonis yang dapat ditautkan."))
		return
	}
	if !isCod {
		for _, declaration := range payload.Order.Payments {
			if declaration["source_payment_ref"].Normalized != sourcePaymentRef {
				continue
			}
			eventType := declaration["event_type"].Normalized
			if eventType == "initial_payment" || eventType == "down_payment" {
				var canonicalAmount string
				if err := s.database.QueryRowContext(r.Context(), `SELECT CAST(amount AS CHAR) FROM payment_transactions WHERE id=? AND order_id=?`, paymentTransactionID, *item.CanonicalOrderID).Scan(&canonicalAmount); err != nil {
					writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Nilai transaksi pembayaran kanonis tidak dapat dibaca."))
					return
				}
				declaredAmount, parseErr := strconv.ParseFloat(declaration["amount"].Normalized, 64)
				canonicalValue, canonicalErr := strconv.ParseFloat(canonicalAmount, 64)
				if parseErr != nil || canonicalErr != nil || math.Round(declaredAmount*100) != math.Round(canonicalValue*100) {
					writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Nilai event awal tidak cocok dengan transaksi pembayaran kanonis."))
					return
				}
			}
			break
		}
	}
	if r.MultipartForm == nil {
		writeError(w, r, httpx.NewError(http.StatusBadRequest, "Form bukti pembayaran tidak valid."))
		return
	}
	if isCod {
		r.MultipartForm.Value["amount"] = []string{selectedDeclaredAmount}
	}
	r.SetPathValue("order", strconv.FormatUint(*item.CanonicalOrderID, 10))
	if isCod {
		s.handlePaymentCodProofForImportEvent(w, r, paymentTransactionID, sourcePaymentRef)
		return
	}
	s.handlePaymentProofForImportEvent(w, r, paymentTransactionID, sourcePaymentRef)
}

func validImportEvidenceHandoff(order transactionimport.NormalizedOrder, sourcePaymentRef string, canonicalCOD bool, canonicalPaymentCode string) bool {
	if len(order.Payments) == 0 || strings.TrimSpace(sourcePaymentRef) == "" || strings.TrimSpace(canonicalPaymentCode) == "" {
		return false
	}
	var selected map[string]transactionimport.FieldValue
	for _, declaration := range order.Payments {
		if declaration["source_payment_ref"].Normalized == sourcePaymentRef {
			if selected != nil {
				return false
			}
			selected = declaration
		}
	}
	if selected == nil {
		return false
	}
	method := transactionimport.CanonicalPaymentMethodCode(selected["payment_method"].Normalized)
	canonical := strings.TrimSpace(canonicalPaymentCode)
	methodMatches := strings.EqualFold(method, canonical) || canonical == "down_payment" && strings.EqualFold(method, "bank_transfer")
	if !methodMatches {
		return false
	}
	eventType := selected["event_type"].Normalized
	if canonicalCOD {
		return eventType == "cod_collection"
	}
	return eventType == "initial_payment" || eventType == "down_payment" || eventType == "installment" || eventType == "settlement" || eventType == "additional_payment"
}

type importQueryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func resolveImportCatalogEntity(ctx context.Context, db importQueryRower, field, id string) (string, error) {
	entityID, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64)
	if err != nil || entityID <= 0 {
		return "", fmt.Errorf("invalid entity id")
	}
	var sku string
	if field == "product" {
		err = db.QueryRowContext(ctx, `SELECT cs.sku FROM catalog_skus cs JOIN products p ON cs.owner_type='product' AND cs.owner_id=p.id WHERE p.id=? AND p.status='active' AND p.deleted_at IS NULL AND p.has_variations=0`, entityID).Scan(&sku)
	} else {
		err = db.QueryRowContext(ctx, `SELECT cs.sku FROM catalog_skus cs JOIN product_variations v ON cs.owner_type='variant' AND cs.owner_id=v.id JOIN products p ON p.id=v.product_id WHERE v.id=? AND v.is_active=1 AND p.status='active' AND p.deleted_at IS NULL`, entityID).Scan(&sku)
	}
	return sku, err
}

func validateImportRegionEntity(ctx context.Context, db importQueryRower, field, id string) error {
	var count int
	var query string
	switch field {
	case "province_id":
		query = `SELECT COUNT(*) FROM provinces WHERE id=?`
	case "regency_id":
		query = `SELECT COUNT(*) FROM regencies WHERE id=?`
	case "district_id":
		query = `SELECT COUNT(*) FROM districts WHERE id=?`
	case "village_id":
		query = `SELECT COUNT(*) FROM villages WHERE id=?`
	default:
		return fmt.Errorf("invalid region field")
	}
	if err := db.QueryRowContext(ctx, query, id).Scan(&count); err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("region not found")
	}
	return nil
}

func (s *Server) handleTransactionImportValidate(w http.ResponseWriter, r *http.Request) {
	batch, ok := s.scopedImportBatch(r)
	if !ok {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	if batch.State == transactionimport.BatchStateConfirmed || batch.State == transactionimport.BatchStateProcessing || batch.State == transactionimport.BatchStateCompleted || batch.State == transactionimport.BatchStateCompletedWithAttn {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Batch yang sudah dikonfirmasi tidak dapat divalidasi ulang."))
		return
	}
	var checksum [32]byte
	copy(checksum[:], batch.SnapshotChecksum)
	data, err := (transactionimport.SnapshotStore{PrivateRoot: s.cfg.StorageRoot}).Get(fmt.Sprintf("%x", batch.SourceSnapshotID), checksum)
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Snapshot sumber tidak dapat diverifikasi."))
		return
	}
	var workbook transactionimport.SourceWorkbook
	if json.Unmarshal(data, &workbook) != nil {
		writeError(w, r, httpx.NewError(http.StatusServiceUnavailable, "Snapshot sumber tidak dapat dibaca."))
		return
	}
	repo := transactionimport.NewBatchRepository(s.database)
	var request struct {
		Mapping                []transactionimport.MappingEntry `json:"mapping"`
		ExpectedMappingVersion int                              `json:"expected_mapping_version"`
		Suggest                bool                             `json:"suggest"`
	}
	if r.Body != nil {
		if err := httpx.DecodeJSON(r, &request); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, r, err)
			return
		}
	}
	stored, err := repo.GetColumnMapping(r.Context(), batch.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var mapping transactionimport.ColumnMapping
	mappingVersion := 1
	var mappingIssues []transactionimport.FieldIssue
	if request.Suggest && len(request.Mapping) == 0 {
		entries := transactionimport.ResolveManualHeaderEntries(workbook)
		mapping, mappingIssues = transactionimport.BuildManualMapping(workbook, entries)
		if len(mappingIssues) == 0 && len(entries) > 0 {
			var storedMapping bool
			if stored != nil {
				storedMapping = true
			}
			if !storedMapping {
				mappingVersion, err = repo.RecordColumnMapping(r.Context(), batch.ID, uint64(UserFrom(r.Context()).ID), entries, 1)
				if err != nil {
					writeError(w, r, err)
					return
				}
			} else {
				mappingVersion = stored.Version
			}
		}
	}
	if len(request.Mapping) > 0 {
		if request.ExpectedMappingVersion < 1 {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Versi mapping wajib diisi."))
			return
		}
		mapping, mappingIssues = transactionimport.BuildManualMapping(workbook, request.Mapping)
		if len(mappingIssues) == 0 {
			mappingVersion, err = repo.RecordColumnMapping(r.Context(), batch.ID, uint64(UserFrom(r.Context()).ID), request.Mapping, request.ExpectedMappingVersion)
			if err != nil {
				writeError(w, r, httpx.NewError(http.StatusConflict, "Pemetaan berubah atau batch tidak lagi dapat dipetakan."))
				return
			}
		}
	} else if request.Suggest && len(request.Mapping) == 0 && len(mappingIssues) == 0 {
		// Suggestion mapping was already built above and persisted if new.
	} else if stored != nil {
		mappingVersion = stored.Version
		mapping, mappingIssues = transactionimport.BuildManualMapping(workbook, stored.Entries)
	} else {
		mapping, err = transactionimport.ResolveHeaders(workbook)
		if err != nil {
			mappingIssues = []transactionimport.FieldIssue{{Code: "mapping_required", Message: "Pemetaan kolom sumber diperlukan sebelum validasi."}}
		} else {
			entries, entryErr := transactionimport.MappingEntriesFromColumns(workbook, mapping)
			if entryErr != nil {
				writeError(w, r, entryErr)
				return
			}
			mappingVersion, err = repo.RecordColumnMapping(r.Context(), batch.ID, uint64(UserFrom(r.Context()).ID), entries, 1)
			if err != nil {
				writeError(w, r, err)
				return
			}
		}
	}
	if len(mappingIssues) > 0 {
		_ = repo.SetBatchState(r.Context(), batch.ID, transactionimport.BatchStateNeedsResolution)
		storedMapping, _ := repo.GetColumnMapping(r.Context(), batch.ID)
		var suggestions []transactionimport.MappingEntry
		if storedMapping != nil {
			suggestions = storedMapping.Entries
		} else {
			suggestions = transactionimport.ResolveManualHeaderEntries(workbook)
		}
		httpx.OK(w, map[string]any{"state": "needs_mapping", "valid": false, "mapping_version": mappingVersion, "mapping": suggestions, "mapping_issues": mappingIssues, "source_sheets": sourceSheetHeaders(workbook), "worksheets": sourceSheetHeaders(workbook), "fields": transactionimport.ContractFields()}, "Mapping required", nil)
		return
	}
	orders, issues := transactionimport.NormalizeWorkbook(workbook, mapping)
	structural, structuralErr := transactionimport.NewValidationService(nil).ValidateStructural(r.Context(), workbook, mapping)
	if structuralErr != nil {
		writeError(w, r, structuralErr)
		return
	}
	issues = append(structural.Issues, issues...)
	orders, err = applyImportResolutions(r.Context(), batch, orders, transactionimport.NewBatchRepository(s.database))
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusConflict, "Resolusi tersimpan tidak dapat diterapkan."))
		return
	}
	actor := UserFrom(r.Context())
	resolver := transactionimport.SQLCanonicalResolver{DB: s.database}
	for i, order := range orders {
		items := transactionimport.ImportItemsFromOrders([]transactionimport.NormalizedOrder{order}, batch.ScopeKind, batch.ScopeID)
		resolved, resolveErr := resolver.ResolveOrder(r.Context(), items[0])
		if resolveErr != nil || len(resolved.Issues) > 0 {
			issues = append(issues, transactionimport.FieldIssue{Row: i + 1, Code: "canonical_validation_unavailable", Message: "Referensi master belum dapat divalidasi."})
			continue
		}
		if scopeErr := resolver.ValidateScopePolicy(actor, batch.ScopeKind, batch.ScopeID, resolved.Buyer); scopeErr != nil {
			issues = append(issues, transactionimport.FieldIssue{Row: i + 1, Field: "buyer_reference", Code: "buyer_out_of_scope", Message: "Pembeli berada di luar cakupan akses."})
		}
		issues = append(issues, resolver.ValidateAttributionReferences(r.Context(), resolved.Buyer, order)...)
		issues = append(issues, validateImportTargetRequest(order, i+1)...)
	}
	state := transactionimport.BatchStateValidated
	if len(issues) > 0 {
		state = transactionimport.BatchStateNeedsResolution
	}
	if err := repo.SetBatchState(r.Context(), batch.ID, state); err != nil {
		writeError(w, r, err)
		return
	}
	httpx.OK(w, map[string]any{"state": state, "validation_version": 1, "mapping_version": mappingVersion, "valid": len(issues) == 0, "transaction_count": len(orders), "issues": issues}, "OK", nil)
}

func (s *Server) handleTransactionImportGoogleCapture(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > 64<<10 {
		writeError(w, r, httpx.NewError(http.StatusRequestEntityTooLarge, "Permintaan Google Sheets terlalu besar."))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var request struct {
		GrantID     string `json:"google_source_id"`
		NamespaceID string `json:"business_namespace_id"`
	}
	if err := httpx.DecodeJSON(r, &request); err != nil {
		writeError(w, r, err)
		return
	}
	if request.NamespaceID == "" || len(request.NamespaceID) > 96 || !transactionimport.ValidateGoogleGrantID(request.GrantID) {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Namespace atau grant Google Sheets tidak valid."))
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(idempotencyKey) < 8 || len(idempotencyKey) > 100 {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Idempotency-Key tidak valid."))
		return
	}
	actor := UserFrom(r.Context())
	namespaces := &transactionimport.NamespaceService{DB: s.database, Actor: actor}
	namespace, err := namespaces.Authorize(r.Context(), request.NamespaceID)
	if err != nil || namespace.Status != "active" || !containsSourceMedia(namespace.AllowedSourceMedia, "google_sheets") {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	reader := &transactionimport.GoogleSheetsReader{DB: s.database, Actor: actor, Timeout: s.cfg.GoogleSheets.Timeout, MaxRows: s.cfg.GoogleSheets.MaxRows, MaxResponseBytes: 16 << 20, Enabled: s.cfg.GoogleSheets.Enabled}
	service := transactionimport.GoogleCaptureService{DB: s.database, Actor: actor, Namespaces: namespaces, Snapshots: transactionimport.SnapshotStore{PrivateRoot: s.cfg.StorageRoot}, Reader: reader, Credentials: &transactionimport.ServiceAccountReadOnlyCredentials{Path: s.cfg.GoogleSheets.CredentialsPath, HTTPClient: &http.Client{Timeout: s.cfg.GoogleSheets.Timeout}}}
	result, err := service.Capture(r.Context(), request.NamespaceID, request.GrantID, namespace.ConfigVersion, idempotencyKey)
	if err != nil {
		status := http.StatusServiceUnavailable
		message := "Capture Google Sheets belum tersedia."
		switch {
		case errors.Is(err, transactionimport.ErrGoogleSheetsNotFound), errors.Is(err, transactionimport.ErrNamespaceNotFound):
			status = http.StatusNotFound
			message = "Grant sumber tidak ditemukan."
		case errors.Is(err, transactionimport.ErrNamespaceForbidden):
			status = http.StatusForbidden
			message = "Akses namespace ditolak."
		case errors.Is(err, transactionimport.ErrBatchConflict), errors.Is(err, transactionimport.ErrNamespaceConcurrency):
			status = http.StatusConflict
			message = "Snapshot atau konfigurasi sumber berubah."
		case errors.Is(err, transactionimport.ErrGoogleSheetsInvalid):
			status = http.StatusUnprocessableEntity
			message = "Worksheet tidak sesuai kontrak Import Transaksi."
		}
		writeError(w, r, httpx.NewError(status, message))
		return
	}
	if result.Batch.ID == 0 {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, httpx.Envelope{Success: false, Message: "Snapshot Google Sheets tidak tersimpan.", Data: map[string]any{"issues": result.StructuralIssues}})
		return
	}
	state := string(result.Batch.State)
	if len(result.StructuralIssues) > 0 {
		state = "needs_mapping"
	}
	httpx.Created(w, map[string]any{"batch_id": result.Batch.ID, "source_id": fmt.Sprintf("%x", result.Batch.SourceSnapshotID), "media_type": "google_sheets", "state": state, "fingerprint": fmt.Sprintf("%x", result.Batch.RawDocumentFingerprint), "captured_at": result.Batch.CreatedAt, "sheet_count": 4, "row_count": len(result.Prepared), "prepared_order_count": len(result.Prepared), "structural_issues": result.StructuralIssues, "namespace_config_version": result.Batch.NamespaceConfigVersion}, "Created")
}
