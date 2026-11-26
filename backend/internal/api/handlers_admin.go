package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/kmsitcomputer/primeclassy-go/internal/admin"
	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/httpx"
	"github.com/kmsitcomputer/primeclassy-go/internal/i18n"
	"github.com/kmsitcomputer/primeclassy-go/internal/transactionimport"
)

// writeAdminError maps an admin domain error onto the envelope, translating message KEYS.
func writeAdminError(w http.ResponseWriter, r *http.Request, err error) {
	var de *admin.DomainError
	if errors.As(err, &de) {
		ctx := r.Context()
		if de.Status == 422 && len(de.Fields) > 0 {
			// Field values that name a RULE are rendered through the validation catalogue, so the sentence
			// matches the reference exactly.
			out := make(map[string][]string, len(de.Fields))
			for field, msgs := range de.Fields {
				rendered := make([]string, 0, len(msgs))
				for _, m := range msgs {
					switch m {
					case "unique":
						rendered = append(rendered, uniqueField(ctx, field)...)
					default:
						rendered = append(rendered, m)
					}
				}
				out[field] = rendered
			}
			httpx.Failure(w, de.Status, msg(ctx, "system.validation_failed"), out)
			return
		}
		// A message that names a catalogue key (e.g. "language.default_must_be_active") is translated; anything
		// else is already the final sentence the reference returns.
		if strings.HasPrefix(de.Message, "language.") || strings.HasPrefix(de.Message, "settings.") {
			httpx.Failure(w, de.Status, msg(ctx, de.Message), nil)
			return
		}
		httpx.Failure(w, de.Status, de.Message, nil)
		return
	}
	if errors.Is(err, admin.ErrNotFound) {
		writeError(w, r, notFoundError(r.Context()))
		return
	}
	writeError(w, r, err)
}

// handleAdminLanguages is GET /admin/languages.
func (s *Server) handleAdminLanguages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := admin.ListLanguages(ctx, s.database)
	if err != nil {
		writeAdminError(w, r, err)
		return
	}
	httpx.OK(w, rows, "OK", nil)
}

// handleAdminLanguageStore is POST /admin/languages.
func (s *Server) handleAdminLanguageStore(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Code      string `json:"code"`
		Name      string `json:"name"`
		SortOrder *int64 `json:"sort_order"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	fields := map[string][]string{}
	if body.Code == "" {
		fields["code"] = requiredField(ctx, "code")
	} else if len(body.Code) > 5 {
		fields["code"] = maxString(ctx, "code", 5)
	}
	if body.Name == "" {
		fields["name"] = requiredField(ctx, "name")
	} else if len(body.Name) > 50 {
		fields["name"] = maxString(ctx, "name", 50)
	}
	if body.SortOrder != nil && *body.SortOrder < 0 {
		fields["sort_order"] = minNumeric(ctx, "sort_order", 0)
	}
	if len(fields) > 0 {
		writeError(w, r, httpx.Validation(fields))
		return
	}

	row, err := admin.CreateLanguage(ctx, s.database, body.Code, body.Name, body.SortOrder)
	if err != nil {
		writeAdminError(w, r, err)
		return
	}
	httpx.Created(w, row, "Created")
}

// handleAdminLanguageUpdate is PATCH /admin/languages/{language}.
func (s *Server) handleAdminLanguageUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "language")
	if !ok {
		return
	}
	var body struct {
		Code      *string `json:"code"`
		Name      *string `json:"name"`
		SortOrder *int64  `json:"sort_order"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	fields := map[string][]string{}
	if body.Code != nil && (len(*body.Code) == 0 || len(*body.Code) > 5) {
		fields["code"] = maxString(ctx, "code", 5)
	}
	if body.Name != nil && (len(*body.Name) == 0 || len(*body.Name) > 50) {
		fields["name"] = maxString(ctx, "name", 50)
	}
	if body.SortOrder != nil && *body.SortOrder < 0 {
		fields["sort_order"] = minNumeric(ctx, "sort_order", 0)
	}
	if len(fields) > 0 {
		writeError(w, r, httpx.Validation(fields))
		return
	}
	row, err := admin.UpdateLanguage(ctx, s.database, id, body.Code, body.Name, body.SortOrder)
	if err != nil {
		writeAdminError(w, r, err)
		return
	}
	httpx.OK(w, row, "OK", nil)
}

// handleAdminLanguageSetDefault is PATCH /admin/languages/{language}/set-default.
func (s *Server) handleAdminLanguageSetDefault(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "language")
	if !ok {
		return
	}
	row, err := admin.SetDefaultLanguage(r.Context(), s.database, id)
	if err != nil {
		writeAdminError(w, r, err)
		return
	}
	httpx.OK(w, row, "OK", nil)
}

// handleAdminLanguageToggle is PATCH /admin/languages/{language}/toggle-active.
func (s *Server) handleAdminLanguageToggle(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "language")
	if !ok {
		return
	}
	row, err := admin.ToggleLanguage(r.Context(), s.database, id)
	if err != nil {
		writeAdminError(w, r, err)
		return
	}
	httpx.OK(w, row, "OK", nil)
}

// handleAdminSettingsShow is GET /admin/settings (manage-system-config).
func (s *Server) handleAdminSettingsShow(w http.ResponseWriter, r *http.Request) {
	settings, err := admin.Settings(r.Context(), s.database)
	if err != nil {
		writeAdminError(w, r, err)
		return
	}
	namespaces, err := (&transactionimport.NamespaceService{DB: s.database, Actor: UserFrom(r.Context())}).ListActive(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	settings["transaction_import_namespaces"] = namespaces
	httpx.OK(w, settings, "OK", nil)
}

// handleAdminSettingsUpdate is PUT /admin/settings.
//
// The request validator only accepts DEFINED keys with the documented types; unknown keys are ignored exactly
// like the reference (WebsiteSettingKeys::isValid guards the write loop).
func (s *Server) handleAdminSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body map[string]any
	if err := httpx.DecodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	var namespaceResult *transactionimport.NamespaceConfig
	if raw, exists := body["transaction_import_namespace"]; exists && raw != nil {
		for key := range body {
			if key != "transaction_import_namespace" && admin.IsKnownSetting(key) {
				writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Simpan konfigurasi namespace dan pengaturan situs secara terpisah."))
				return
			}
		}
		namespace, err := s.applyTransactionImportNamespaceSetting(ctx, UserFrom(ctx), raw)
		if err != nil {
			writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity, "Konfigurasi namespace tidak valid atau versinya berubah."))
			return
		}
		namespaceResult = namespace
	}
	fields := map[string][]string{}
	for key, value := range body {
		if !admin.IsKnownSetting(key) {
			continue // ignored, not an error (matches the reference)
		}
		if admin.SettingIsJSON(key) {
			switch value.(type) {
			case map[string]any, []any, nil:
			default:
				fields[key] = invalidChoice(ctx, key)
			}
			continue
		}
		if value == nil {
			continue
		}
		if key == "site_contact_email" {
			text, ok := value.(string)
			if !ok {
				fields[key] = []string{i18n.ValidationMessage(LocaleFrom(ctx), "email", key)}
				continue
			}
			parsed, err := mail.ParseAddress(text)
			if err != nil || parsed.Address != text || !strings.Contains(text, "@") {
				fields[key] = []string{i18n.ValidationMessage(LocaleFrom(ctx), "email", key)}
				continue
			}
		}
		if _, ok := value.(string); !ok {
			// JSON media ids arrive as numbers; the reference accepts them as strings/ints, so accept any
			// scalar and let the service stringify it.
			switch value.(type) {
			case float64, bool:
			default:
				fields[key] = invalidChoice(ctx, key)
			}
		}
	}
	if len(fields) > 0 {
		writeError(w, r, httpx.Validation(fields))
		return
	}
	settings, err := admin.UpdateSettings(ctx, s.database, body)
	if err != nil {
		writeAdminError(w, r, err)
		return
	}
	if namespaceResult != nil {
		settings["transaction_import_namespace"] = namespaceResult
	}
	httpx.OK(w, settings, msg(ctx, "settings.updated"), nil)
}

func (s *Server) applyTransactionImportNamespaceSetting(ctx context.Context, actor *auth.User, raw any) (*transactionimport.NamespaceConfig, error) {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var request struct {
		Action                 string                            `json:"action"`
		NamespaceID            string                            `json:"namespace_id"`
		ExpectedVersion        uint64                            `json:"expected_version"`
		DisplayName            string                            `json:"display_name"`
		BusinessSourceIdentity string                            `json:"business_source_identity"`
		ScopeKind              string                            `json:"scope_kind"`
		ScopeID                uint64                            `json:"scope_id"`
		OwnerUserID            uint64                            `json:"owner_user_id"`
		AuthorizedUserIDs      []uint64                          `json:"authorized_user_ids"`
		Status                 string                            `json:"status"`
		AllowedSourceMedia     []string                          `json:"allowed_source_media"`
		GoogleSourceGrants     []transactionimport.Grant         `json:"google_source_grants"`
		ReferencePolicy        transactionimport.ReferencePolicy `json:"reference_policy"`
	}
	if err := json.Unmarshal(encoded, &request); err != nil {
		return nil, err
	}
	service := &transactionimport.NamespaceService{DB: s.database, Actor: actor}
	switch request.Action {
	case "create":
		return service.Create(ctx, transactionimport.NamespaceCreateInput{NamespaceID: request.NamespaceID, DisplayName: request.DisplayName, BusinessSourceIdentity: request.BusinessSourceIdentity, ScopeKind: request.ScopeKind, ScopeID: request.ScopeID, OwnerUserID: request.OwnerUserID, AuthorizedUserIDs: request.AuthorizedUserIDs, Status: request.Status, AllowedSourceMedia: request.AllowedSourceMedia, GoogleSourceGrants: request.GoogleSourceGrants, ReferencePolicy: request.ReferencePolicy})
	case "update":
		return service.Update(ctx, request.NamespaceID, transactionimport.NamespaceUpdateInput{ExpectedVersion: request.ExpectedVersion, DisplayName: request.DisplayName, Status: request.Status, AllowedSourceMedia: request.AllowedSourceMedia, GoogleSourceGrants: request.GoogleSourceGrants, ReferencePolicy: request.ReferencePolicy})
	default:
		return nil, transactionimport.ErrNamespaceInvalid
	}
}
