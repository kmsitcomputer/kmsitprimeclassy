package transactionimport

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

var (
	ErrNamespaceNotFound    = errors.New("import business source namespace not found")
	ErrNamespaceInvalid     = errors.New("invalid import business source namespace")
	ErrNamespaceConcurrency = errors.New("import business source namespace config version conflict")
	ErrNamespaceNotActive   = errors.New("import business source namespace is not active")
	ErrNamespaceForbidden   = errors.New("import business source namespace configuration forbidden")
	ErrNamespaceDuplicate   = errors.New("import business source identity already exists for this scope")
)

const (
	NamespaceGroup     = "import.business_source_namespaces"
	NamespaceConfigKey = "namespace."
	namespaceLockGroup = "import.business_source_namespace_locks"
)

type Grant struct {
	GoogleSourceID string   `json:"google_source_id"`
	SpreadsheetID  string   `json:"spreadsheet_id"`
	SheetIDs       []int64  `json:"sheet_ids"`
	SheetTitles    []string `json:"sheet_titles"`
	Roles          []string `json:"roles"`
}

type ReferencePolicy struct {
	TransactionRefUnique    bool `json:"transaction_ref_unique"`
	InvoiceReferencesUnique bool `json:"invoice_references_unique"`
	InvoiceFallbackAllowed  bool `json:"invoice_fallback_allowed"`
}

type NamespaceConfig struct {
	NamespaceID            string          `json:"namespace_id"`
	DisplayName            string          `json:"display_name"`
	BusinessSourceIdentity string          `json:"business_source_identity"`
	ScopeKind              string          `json:"scope_kind"`
	ScopeID                uint64          `json:"scope_id"`
	OwnerUserID            uint64          `json:"owner_user_id"`
	AuthorizedUserIDs      []uint64        `json:"authorized_user_ids,omitempty"`
	Status                 string          `json:"status"`
	AllowedSourceMedia     []string        `json:"allowed_source_media"`
	GoogleSourceGrants     []Grant         `json:"google_source_grants,omitempty"`
	ReferencePolicy        ReferencePolicy `json:"reference_policy"`
	ConfigVersion          uint64          `json:"config_version"`
	CreatedAt              string          `json:"created_at"`
	CreatedBy              string          `json:"created_by"`
	UpdatedAt              string          `json:"updated_at"`
	UpdatedBy              string          `json:"updated_by,omitempty"`
}

type NamespaceCreateInput struct {
	NamespaceID            string
	DisplayName            string
	BusinessSourceIdentity string
	ScopeKind              string
	ScopeID                uint64
	OwnerUserID            uint64
	AuthorizedUserIDs      []uint64
	Status                 string
	AllowedSourceMedia     []string
	GoogleSourceGrants     []Grant
	ReferencePolicy        ReferencePolicy
}

type NamespaceUpdateInput struct {
	ExpectedVersion    uint64
	DisplayName        string
	Status             string
	AllowedSourceMedia []string
	GoogleSourceGrants []Grant
	ReferencePolicy    ReferencePolicy
}

type NamespaceService struct {
	DB    *db.DB
	Actor *auth.User
}

type AgentNamespaceScope struct {
	AgentID uint64 `json:"agent_id"`
	Name    string `json:"name"`
}

var namespaceUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var grantRoles = [...]string{"guidance", "order_header", "order_lines", "payment_events"}

func (s *NamespaceService) canConfigure() bool {
	return s.Actor != nil && s.Actor.ID > 0 && s.Actor.Status == "active" && s.Actor.Role == "super_admin"
}

func (s *NamespaceService) canCreate() bool {
	return s.Actor != nil && s.Actor.ID > 0 && s.Actor.Status == "active" && (s.Actor.Role == "super_admin" || s.Actor.Role == "agen")
}

func newNamespaceUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], nil
}

// canonicalBranch returns the branch derived from the current users/roles rows.
// Request scope and cached AgentID values are never authority for namespace creation.
func (s *NamespaceService) canonicalBranch(ctx context.Context, userID int64) (uint64, string, error) {
	var branchID uint64
	var role, status, name string
	err := s.DB.QueryRowContext(ctx, `SELECT r.slug,u.status,u.name,COALESCE(u.agent_id,0) FROM users u JOIN roles r ON r.id=u.role_id WHERE u.id=? AND u.deleted_at IS NULL`, userID).Scan(&role, &status, &name, &branchID)
	if err != nil || status != "active" || role != s.Actor.Role {
		return 0, "", ErrNamespaceForbidden
	}
	if role == "agen" && branchID == uint64(userID) {
		return branchID, name, nil
	}
	if role == "admin" && branchID > 0 {
		return branchID, name, nil
	}
	return 0, "", ErrNamespaceForbidden
}

// AgentBranches lists canonical active Agent roots for the Super Admin manager.
func (s *NamespaceService) AgentBranches(ctx context.Context) ([]AgentNamespaceScope, error) {
	if !s.canConfigure() {
		return nil, ErrNamespaceForbidden
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT u.id,u.name FROM users u JOIN roles r ON r.id=u.role_id WHERE r.slug='agen' AND u.status='active' AND u.deleted_at IS NULL AND u.agent_id=u.id ORDER BY u.name,u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentNamespaceScope{}
	for rows.Next() {
		var item AgentNamespaceScope
		if err := rows.Scan(&item.AgentID, &item.Name); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListManageable returns all configurations to Super Admin and only the current
// Agent's branch configurations to an Agent. Admin has no namespace-management surface.
func (s *NamespaceService) ListManageable(ctx context.Context) ([]NamespaceConfig, error) {
	if !s.canCreate() {
		return nil, ErrNamespaceForbidden
	}
	var branch uint64
	if s.Actor.Role == "agen" {
		var err error
		branch, _, err = s.canonicalBranch(ctx, s.Actor.ID)
		if err != nil {
			return nil, err
		}
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT value FROM settings WHERE `group`=? AND is_public=0 ORDER BY `key`", NamespaceGroup)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NamespaceConfig{}
	for rows.Next() {
		var raw string
		var ns NamespaceConfig
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(raw), &ns) != nil || ns.ConfigVersion == 0 {
			continue
		}
		if s.Actor.Role == "super_admin" || (ns.ScopeKind == "agent" && ns.ScopeID == branch) {
			out = append(out, ns)
		}
	}
	return out, rows.Err()
}

func validNamespaceMedia(media []string) bool {
	if len(media) == 0 || len(media) > 2 {
		return false
	}
	seen := map[string]bool{}
	for _, medium := range media {
		if (medium != "xlsx" && medium != "google_sheets") || seen[medium] {
			return false
		}
		seen[medium] = true
	}
	return true
}

func validGoogleGrants(grants []Grant) bool {
	seen := map[string]bool{}
	for _, grant := range grants {
		if !validSourceGrantID(grant.GoogleSourceID) || !validSpreadsheetID(grant.SpreadsheetID) ||
			len(grant.Roles) != len(grantRoles) || len(grant.SheetIDs) != len(grantRoles) || len(grant.SheetTitles) != len(grantRoles) || seen[grant.GoogleSourceID] {
			return false
		}
		seen[grant.GoogleSourceID] = true
		ids, titles := map[int64]bool{}, map[string]bool{}
		for i, role := range grant.Roles {
			if role != grantRoles[i] || grant.SheetIDs[i] < 0 || strings.TrimSpace(grant.SheetTitles[i]) == "" || len(grant.SheetTitles[i]) > 100 || ids[grant.SheetIDs[i]] || titles[grant.SheetTitles[i]] {
				return false
			}
			ids[grant.SheetIDs[i]], titles[grant.SheetTitles[i]] = true, true
		}
	}
	return true
}

func validSourceGrantID(value string) bool {
	return len(value) >= 8 && len(value) <= 100 && !strings.ContainsAny(value, "/?#") && strings.TrimSpace(value) == value
}

func validSpreadsheetID(value string) bool {
	if value == "" || len(value) > 256 || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func namespaceSettingKey(id string) string { return NamespaceConfigKey + id }

// Create serializes owner-scope uniqueness and commits config plus audit atomically.
func (s *NamespaceService) Create(ctx context.Context, in NamespaceCreateInput) (*NamespaceConfig, error) {
	if !s.canCreate() {
		return nil, ErrNamespaceForbidden
	}
	if s.Actor.Role == "agen" {
		branch, _, err := s.canonicalBranch(ctx, s.Actor.ID)
		if err != nil {
			return nil, err
		}
		in.ScopeKind = "agent"
		in.ScopeID = branch
		in.OwnerUserID = branch
		in.AuthorizedUserIDs = nil
		in.AllowedSourceMedia = []string{"xlsx"}
		in.GoogleSourceGrants = nil
		in.Status = "active"
	} else {
		switch in.ScopeKind {
		case "agent":
			var exists uint64
			if err := s.DB.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id WHERE u.id=? AND r.slug='agen' AND u.status='active' AND u.deleted_at IS NULL AND u.agent_id=u.id`, in.ScopeID).Scan(&exists); err != nil {
				return nil, ErrNamespaceInvalid
			}
			in.OwnerUserID = exists
		case "account":
			var exists uint64
			if in.OwnerUserID != in.ScopeID || in.ScopeID == 0 || s.DB.QueryRowContext(ctx, "SELECT id FROM users WHERE id=? AND status='active' AND deleted_at IS NULL", in.ScopeID).Scan(&exists) != nil {
				return nil, ErrNamespaceInvalid
			}
		default:
			return nil, ErrNamespaceInvalid
		}
	}
	if in.NamespaceID == "" {
		var err error
		in.NamespaceID, err = newNamespaceUUID()
		if err != nil {
			return nil, err
		}
	}
	if !namespaceUUID.MatchString(in.NamespaceID) || in.ScopeID == 0 || (in.ScopeKind != "account" && in.ScopeKind != "agent") ||
		strings.TrimSpace(in.BusinessSourceIdentity) == "" || len(in.BusinessSourceIdentity) > 255 || strings.TrimSpace(in.DisplayName) == "" || len(in.DisplayName) > 255 || in.OwnerUserID == 0 ||
		(in.ScopeKind == "account" && in.OwnerUserID != in.ScopeID) ||
		(!in.ReferencePolicy.TransactionRefUnique && !in.ReferencePolicy.InvoiceFallbackAllowed) || (in.ReferencePolicy.InvoiceFallbackAllowed && !in.ReferencePolicy.InvoiceReferencesUnique) ||
		!validGoogleGrants(in.GoogleSourceGrants) {
		return nil, ErrNamespaceInvalid
	}
	if in.Status == "" {
		in.Status = "active"
	}
	if len(in.AllowedSourceMedia) == 0 {
		in.AllowedSourceMedia = []string{"xlsx"}
	}
	if (in.Status != "active" && in.Status != "disabled") || !validNamespaceMedia(in.AllowedSourceMedia) {
		return nil, ErrNamespaceInvalid
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	ns := NamespaceConfig{NamespaceID: in.NamespaceID, DisplayName: in.DisplayName, BusinessSourceIdentity: in.BusinessSourceIdentity,
		ScopeKind: in.ScopeKind, ScopeID: in.ScopeID, OwnerUserID: in.OwnerUserID, AuthorizedUserIDs: in.AuthorizedUserIDs,
		Status: in.Status, AllowedSourceMedia: in.AllowedSourceMedia, GoogleSourceGrants: in.GoogleSourceGrants,
		ReferencePolicy: in.ReferencePolicy, ConfigVersion: 1, CreatedAt: now, CreatedBy: fmt.Sprint(s.Actor.ID), UpdatedAt: now}
	err := s.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		sentinel := fmt.Sprintf("import:namespace:lock:%s:%d", in.ScopeKind, in.ScopeID)
		if _, err := tx.ExecContext(ctx, "INSERT INTO settings (`key`,value,`group`,is_public,created_at,updated_at) VALUES (?, '{}', ?,0,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE `key`=`key`", sentinel, namespaceLockGroup); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM settings WHERE `+"`group`"+`=? AND BINARY JSON_UNQUOTE(JSON_EXTRACT(value,'$.business_source_identity'))=? AND JSON_UNQUOTE(JSON_EXTRACT(value,'$.scope_kind'))=? AND JSON_EXTRACT(value,'$.scope_id')=?`, NamespaceGroup, in.BusinessSourceIdentity, in.ScopeKind, in.ScopeID).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return ErrNamespaceDuplicate
		}
		payload, err := json.Marshal(ns)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO settings (`key`,value,`group`,is_public,created_at,updated_at) VALUES (?,?,?,0,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))", namespaceSettingKey(in.NamespaceID), string(payload), NamespaceGroup); err != nil {
			if db.IsDuplicateKey(err) {
				return ErrNamespaceDuplicate
			}
			return err
		}
		return s.auditChange(ctx, tx, ns, "import.namespace_created")
	})
	if err != nil {
		return nil, err
	}
	return &ns, nil
}

func (s *NamespaceService) Get(ctx context.Context, id string) (*NamespaceConfig, error) {
	if !namespaceUUID.MatchString(id) {
		return nil, ErrNamespaceNotFound
	}
	var raw string
	err := s.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`=? AND is_public=0", namespaceSettingKey(id), NamespaceGroup).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNamespaceNotFound
	}
	if err != nil {
		return nil, err
	}
	var ns NamespaceConfig
	if json.Unmarshal([]byte(raw), &ns) != nil || ns.NamespaceID != id || ns.ConfigVersion == 0 || !validNamespaceMedia(ns.AllowedSourceMedia) || !validGoogleGrants(ns.GoogleSourceGrants) {
		return nil, ErrNamespaceInvalid
	}
	return &ns, nil
}

func (s *NamespaceService) ListActive(ctx context.Context) ([]NamespaceConfig, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT value FROM settings WHERE `group`=? AND is_public=0 ORDER BY `key`", NamespaceGroup)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NamespaceConfig
	for rows.Next() {
		var raw string
		var ns NamespaceConfig
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(raw), &ns) != nil || ns.ConfigVersion == 0 {
			continue
		}
		if ns.Status == "active" && s.authorizedFor(ctx, &ns) {
			out = append(out, ns)
		}
	}
	return out, rows.Err()
}

func (s *NamespaceService) Update(ctx context.Context, id string, in NamespaceUpdateInput) (*NamespaceConfig, error) {
	if !s.canConfigure() {
		return nil, ErrNamespaceForbidden
	}
	if in.ExpectedVersion == 0 {
		return nil, ErrNamespaceConcurrency
	}
	updated, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if updated.Status == "retired" {
		return nil, ErrNamespaceInvalid
	}
	if in.DisplayName != "" {
		updated.DisplayName = in.DisplayName
	}
	if in.Status != "" && in.Status != updated.Status {
		if !validStatusTransition(updated.Status, in.Status) {
			return nil, ErrNamespaceInvalid
		}
		updated.Status = in.Status
	}
	if in.AllowedSourceMedia != nil {
		if !validNamespaceMedia(in.AllowedSourceMedia) {
			return nil, ErrNamespaceInvalid
		}
		updated.AllowedSourceMedia = in.AllowedSourceMedia
	}
	if in.GoogleSourceGrants != nil {
		if !validGoogleGrants(in.GoogleSourceGrants) {
			return nil, ErrNamespaceInvalid
		}
		updated.GoogleSourceGrants = in.GoogleSourceGrants
	}
	if in.ReferencePolicy != (ReferencePolicy{}) && in.ReferencePolicy != updated.ReferencePolicy {
		return nil, ErrNamespaceInvalid
	}
	updated.ConfigVersion++
	updated.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	updated.UpdatedBy = fmt.Sprint(s.Actor.ID)
	err = s.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var raw string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`=? FOR UPDATE", namespaceSettingKey(id), NamespaceGroup).Scan(&raw); err != nil {
			return err
		}
		var prior NamespaceConfig
		if json.Unmarshal([]byte(raw), &prior) != nil {
			return ErrNamespaceInvalid
		}
		if prior.ConfigVersion != in.ExpectedVersion {
			return ErrNamespaceConcurrency
		}
		if prior.NamespaceID != updated.NamespaceID || prior.BusinessSourceIdentity != updated.BusinessSourceIdentity || prior.ScopeKind != updated.ScopeKind || prior.ScopeID != updated.ScopeID || prior.OwnerUserID != updated.OwnerUserID || prior.ReferencePolicy != updated.ReferencePolicy || prior.CreatedAt != updated.CreatedAt || prior.CreatedBy != updated.CreatedBy {
			return ErrNamespaceInvalid
		}
		payload, err := json.Marshal(updated)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE settings SET value=?,updated_at=UTC_TIMESTAMP(6) WHERE `key`=? AND `group`=?", string(payload), namespaceSettingKey(id), NamespaceGroup); err != nil {
			return err
		}
		return s.auditChange(ctx, tx, *updated, "import.namespace_updated")
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *NamespaceService) auditChange(ctx context.Context, tx *sql.Tx, ns NamespaceConfig, event string) error {
	details, err := json.Marshal(struct {
		NamespaceID   string `json:"namespace_id"`
		ConfigVersion uint64 `json:"config_version"`
		Status        string `json:"status"`
	}{ns.NamespaceID, ns.ConfigVersion, ns.Status})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO activity_logs (causer_id,event,properties,created_at) VALUES (?,?,?,UTC_TIMESTAMP(6))", s.Actor.ID, event, string(details))
	return err
}

func (s *NamespaceService) Authorize(ctx context.Context, id string) (*NamespaceConfig, error) {
	ns, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if ns.Status != "active" {
		return nil, ErrNamespaceNotActive
	}
	if !s.authorizedFor(ctx, ns) {
		return nil, ErrNamespaceNotFound
	}
	return ns, nil
}

func (s *NamespaceService) CurrentVersion(ctx context.Context, id string) (uint64, error) {
	if _, err := s.Authorize(ctx, id); err != nil {
		return 0, err
	}
	var raw string
	if err := s.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`=? AND is_public=0", namespaceSettingKey(id), NamespaceGroup).Scan(&raw); err != nil {
		return 0, ErrNamespaceNotFound
	}
	var current NamespaceConfig
	if json.Unmarshal([]byte(raw), &current) != nil || current.ConfigVersion == 0 || current.NamespaceID != id {
		return 0, ErrNamespaceInvalid
	}
	return current.ConfigVersion, nil
}

func (s *NamespaceService) ResolveGoogleGrant(ctx context.Context, namespaceID, sourceID string) (*NamespaceConfig, Grant, error) {
	if !validSourceGrantID(sourceID) {
		return nil, Grant{}, ErrNamespaceNotFound
	}
	ns, err := s.Authorize(ctx, namespaceID)
	if err != nil {
		return nil, Grant{}, err
	}
	if !slices.Contains(ns.AllowedSourceMedia, "google_sheets") {
		return nil, Grant{}, ErrNamespaceNotFound
	}
	for _, grant := range ns.GoogleSourceGrants {
		if grant.GoogleSourceID == sourceID {
			return ns, grant, nil
		}
	}
	return nil, Grant{}, ErrNamespaceNotFound
}

func GrantA1Ranges(grant Grant, maxRows int) (map[string]string, error) {
	if maxRows <= 0 || maxRows > 100000 || !validGoogleGrants([]Grant{grant}) {
		return nil, ErrNamespaceInvalid
	}
	widths := map[string]int{"guidance": 1, "order_header": 29, "order_lines": 7, "payment_events": 8}
	out := make(map[string]string, len(grant.Roles))
	for i, role := range grant.Roles {
		end := googleColumn(widths[role])
		out[role] = quoteA1SheetTitle(grant.SheetTitles[i]) + "!A1:" + end + fmt.Sprint(maxRows)
	}
	return out, nil
}

func quoteA1SheetTitle(title string) string {
	return "'" + strings.ReplaceAll(title, "'", "''") + "'"
}

func googleColumn(n int) string {
	var out string
	for n > 0 {
		n--
		out = string(rune('A'+n%26)) + out
		n /= 26
	}
	return out
}

func (s *NamespaceService) authorizedFor(ctx context.Context, ns *NamespaceConfig) bool {
	if s.Actor == nil || s.Actor.ID <= 0 || s.Actor.Status != "active" || ns.ScopeID == 0 {
		return false
	}
	if len(ns.AuthorizedUserIDs) > 0 && !slices.Contains(ns.AuthorizedUserIDs, uint64(s.Actor.ID)) {
		return false
	}
	if !s.Actor.IsRole("super_admin", "agen", "admin") {
		return false
	}
	switch ns.ScopeKind {
	case "account":
		return uint64(s.Actor.ID) == ns.ScopeID
	case "agent":
		if s.Actor.Role == "super_admin" {
			return true
		}
		if s.Actor.Role != "agen" && s.Actor.Role != "admin" {
			return false
		}
		var role, status string
		var branch uint64
		if err := s.DB.QueryRowContext(ctx, `SELECT r.slug,u.status,COALESCE(u.agent_id,0) FROM users u JOIN roles r ON r.id=u.role_id WHERE u.id=? AND u.deleted_at IS NULL`, s.Actor.ID).Scan(&role, &status, &branch); err != nil {
			return false
		}
		return status == "active" && role == s.Actor.Role && branch > 0 && branch == ns.ScopeID && s.Actor.AgentID != nil && uint64(*s.Actor.AgentID) == branch
	default:
		return false
	}
}

func validStatusTransition(from, to string) bool {
	switch from {
	case "active":
		return to == "disabled" || to == "retired"
	case "disabled":
		return to == "retired"
	}
	return false
}
