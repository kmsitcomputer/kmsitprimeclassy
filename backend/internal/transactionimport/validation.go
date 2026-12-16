package transactionimport

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

var (
	ErrValidationFailed               = errors.New("import validation failed")
	ErrEntityAmbiguous                = errors.New("import entity is ambiguous")
	ErrStructuralInvalid              = errors.New("import structural validation failed")
	ErrCanonicalValidationUnavailable = errors.New("canonical import validation is unavailable")
	ErrEntityNotFound                 = errors.New("canonical import entity not found")
)

// FieldIssue is a single validation issue.
type FieldIssue struct {
	Field   string `json:"field,omitempty"`
	Sheet   string `json:"sheet,omitempty"`
	Row     int    `json:"row,omitempty"`
	Column  int    `json:"column,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ValidationResult is the outcome of structural and domain validation.
type ValidationResult struct {
	ValidationVersion int          `json:"validation_version"`
	MappingVersion    int          `json:"mapping_version"`
	State             string       `json:"state"`
	IssueCounts       IssueCounts  `json:"issue_counts"`
	Issues            []FieldIssue `json:"issues"`
}

// IssueCounts aggregates validation issues by severity.
type IssueCounts struct {
	Error   int `json:"error"`
	Warning int `json:"warning"`
	Info    int `json:"info"`
}

// ImportItem is a normalized import item for validation.
type ImportItem struct {
	ID             uint64
	SourceRef      string
	BuyerType      string
	BuyerReference string
	ScopeKind      string
	PaymentMethod  string
	VoucherCode    string
	ScopeID        uint64
	Details        []ImportDetail
	Payments       []ImportPayment
}

// ImportDetail is one detail line.
type ImportDetail struct {
	SourceItemRef string
	SKU           string
	Quantity      int
}

// ImportPayment is one payment event.
type ImportPayment struct {
	SourcePaymentRef  string
	EventType         string
	PaymentMethod     string
	Amount            string
	DeclaredEventDate string
	EvidenceRef       string
	SourceEventStatus string
}

// ValidationService runs structural and canonical domain validation without business side effects.
type ValidationService struct {
	DB               *db.DB
	Resolver         CanonicalResolver
	CanonicalEnabled bool
}

type CanonicalBuyer struct {
	ID            int64
	Role          string
	CRMCustomerID int64
	OwnerUserID   int64
	AgentID       *int64
	KorsalID      *int64
	SalesID       *int64
}

type CanonicalCatalogLine struct {
	ProductID   int64
	VariationID *int64
	Active      bool
}

type CanonicalValidationResult struct {
	Buyer                        CanonicalBuyer
	Lines                        []CanonicalCatalogLine
	Issues                       []FieldIssue
	ResolvedPaymentMethodCode    string
	CanonicalPaymentDeclarations [][]byte
}

type CanonicalResolver interface {
	ResolveOrder(context.Context, ImportItem) (CanonicalValidationResult, error)
}

type SQLCanonicalResolver struct {
	DB *db.DB
}

func (r SQLCanonicalResolver) ValidateScopePolicy(actor *auth.User, scopeKind string, scopeID uint64, buyer CanonicalBuyer) error {
	if actor == nil || actor.ID <= 0 || actor.Status != "active" || scopeID == 0 {
		return ErrCanonicalValidationUnavailable
	}
	if scopeKind == "agent" {
		if actor.IsRole("super_admin") {
			return nil
		}
		if actor.AgentID == nil || *actor.AgentID <= 0 || uint64(*actor.AgentID) != scopeID {
			return ErrEntityNotFound
		}
	} else if scopeKind == "account" {
		if uint64(actor.ID) != scopeID {
			return ErrEntityNotFound
		}
	} else {
		return ErrCanonicalValidationUnavailable
	}
	if !actor.IsRole("super_admin", "agen", "admin") {
		return ErrEntityNotFound
	}
	if buyer.Role == "crm" {
		if buyer.AgentID == nil || uint64(*buyer.AgentID) != scopeID {
			return ErrEntityNotFound
		}
		if actor.IsRole("super_admin") || (actor.AgentID != nil && uint64(*actor.AgentID) == scopeID) {
			return nil
		}
		return ErrEntityNotFound
	}
	if buyer.Role != "konsumen" {
		return ErrEntityNotFound
	}
	switch {
	case actor.IsRole("super_admin"):
		if scopeKind == "agent" {
			return nil
		}
	case actor.IsRole("agen", "admin"):
		if actor.AgentID != nil && buyer.AgentID != nil && *actor.AgentID == *buyer.AgentID {
			return nil
		}
	}
	return ErrEntityNotFound
}

func (r SQLCanonicalResolver) ResolveOrder(ctx context.Context, item ImportItem) (CanonicalValidationResult, error) {
	if r.DB == nil {
		return CanonicalValidationResult{}, ErrCanonicalValidationUnavailable
	}
	if item.BuyerType != "crm" && item.BuyerType != "crm_customer" && item.BuyerType != "consumer" && item.BuyerType != "konsumen" {
		return CanonicalValidationResult{}, ErrEntityNotFound
	}
	buyer, err := r.ResolveBuyerByType(ctx, item.ScopeKind, item.ScopeID, item.BuyerType, item.BuyerReference)
	if err != nil {
		if errors.Is(err, ErrEntityNotFound) {
			return CanonicalValidationResult{Issues: []FieldIssue{{Field: "buyer_reference", Code: "buyer_not_found", Message: "Pembeli tidak ditemukan pada scope yang diizinkan."}}}, nil
		}
		return CanonicalValidationResult{}, err
	}
	resolved := CanonicalValidationResult{Buyer: buyer, Lines: make([]CanonicalCatalogLine, 0, len(item.Details))}
	for index, detail := range item.Details {
		line, err := r.ResolveCatalogLine(ctx, item.ScopeKind, item.ScopeID, detail.SKU)
		if err != nil {
			if errors.Is(err, ErrEntityNotFound) {
				resolved.Issues = append(resolved.Issues, FieldIssue{Column: index + 1, Field: "sku", Code: "sku_not_found", Message: "SKU tidak ditemukan."})
				continue
			}
			return CanonicalValidationResult{}, err
		}
		resolved.Lines = append(resolved.Lines, line)
	}
	if item.PaymentMethod != "" {
		code := CanonicalPaymentMethodCode(item.PaymentMethod)
		rows, err := r.DB.QueryContext(ctx, `SELECT code FROM payment_methods
			WHERE is_active=1 AND (LOWER(code)=LOWER(?) OR LOWER(name)=LOWER(?))
			ORDER BY (LOWER(code)=LOWER(?)) DESC LIMIT 2`, code, item.PaymentMethod, code)
		if err != nil {
			return CanonicalValidationResult{}, ErrCanonicalValidationUnavailable
		}
		var methods []string
		for rows.Next() {
			var method string
			if scanErr := rows.Scan(&method); scanErr != nil {
				rows.Close()
				return CanonicalValidationResult{}, ErrCanonicalValidationUnavailable
			}
			methods = append(methods, method)
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			rows.Close()
			return CanonicalValidationResult{}, ErrCanonicalValidationUnavailable
		}
		if closeErr := rows.Close(); closeErr != nil {
			return CanonicalValidationResult{}, ErrCanonicalValidationUnavailable
		}
		if len(methods) != 1 {
			resolved.Issues = append(resolved.Issues, FieldIssue{Field: "payment_method", Code: "payment_method_not_found", Message: "Metode pembayaran tidak tersedia."})
		} else {
			resolved.ResolvedPaymentMethodCode = methods[0]
		}
	}
	if item.ScopeKind != "agent" && item.ScopeKind != "account" {
		return CanonicalValidationResult{}, ErrCanonicalValidationUnavailable
	}
	// Preserve source events for separate payment review only. This canonical
	// payload deliberately contains no verified/paid state or payment write intent.
	for _, payment := range item.Payments {
		encoded, err := json.Marshal(map[string]string{"source_payment_ref": payment.SourcePaymentRef, "event_type": payment.EventType, "payment_method": payment.PaymentMethod, "declared_amount": payment.Amount, "declared_event_date": payment.DeclaredEventDate, "evidence_ref": payment.EvidenceRef, "source_event_status": payment.SourceEventStatus})
		if err != nil {
			return CanonicalValidationResult{}, ErrCanonicalValidationUnavailable
		}
		resolved.CanonicalPaymentDeclarations = append(resolved.CanonicalPaymentDeclarations, []byte("\""+base64.StdEncoding.EncodeToString(encoded)+"\""))
	}
	return resolved, nil
}

// CanonicalPaymentMethodCode normalizes the locked template aliases to the
// same method codes used by canonical checkout/payment services.
func CanonicalPaymentMethodCode(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "cod":
		return "cod"
	case "transfer bank":
		return "bank_transfer"
	case "uang muka (dp)":
		return "down_payment"
	default:
		return strings.TrimSpace(value)
	}
}

func (r SQLCanonicalResolver) ResolveBuyer(ctx context.Context, scopeKind string, scopeID uint64, reference string) (CanonicalBuyer, error) {
	if scopeKind != "account" && scopeKind != "agent" || scopeID == 0 {
		return CanonicalBuyer{}, ErrCanonicalValidationUnavailable
	}
	buyerID, parseErr := strconv.ParseInt(reference, 10, 64)
	if parseErr != nil || buyerID <= 0 {
		return CanonicalBuyer{}, ErrEntityNotFound
	}
	var buyer CanonicalBuyer
	var agentID, korsalID, salesID sql.NullInt64
	err := r.DB.QueryRowContext(ctx, `SELECT u.id,r.slug,u.agent_id,u.korsal_id,u.sales_id FROM users u JOIN roles r ON r.id=u.role_id WHERE u.id=? AND u.deleted_at IS NULL AND u.status='active' AND r.slug='konsumen'`, buyerID).Scan(&buyer.ID, &buyer.Role, &agentID, &korsalID, &salesID)
	if errors.Is(err, sql.ErrNoRows) {
		return CanonicalBuyer{}, ErrEntityNotFound
	}
	if err != nil {
		return CanonicalBuyer{}, err
	}
	if agentID.Valid {
		buyer.AgentID = &agentID.Int64
	}
	if korsalID.Valid {
		buyer.KorsalID = &korsalID.Int64
	}
	if salesID.Valid {
		buyer.SalesID = &salesID.Int64
	}
	if scopeKind == "agent" && (buyer.AgentID == nil || uint64(*buyer.AgentID) != scopeID) {
		return CanonicalBuyer{}, ErrEntityNotFound
	}
	if scopeKind == "account" && uint64(buyer.ID) != scopeID {
		return CanonicalBuyer{}, ErrEntityNotFound
	}
	return buyer, nil
}
func (r SQLCanonicalResolver) ResolveBuyerByType(ctx context.Context, scopeKind string, scopeID uint64, buyerType, reference string) (CanonicalBuyer, error) {
	if buyerType == "consumer" || buyerType == "konsumen" {
		return r.ResolveBuyer(ctx, scopeKind, scopeID, reference)
	}
	if buyerType == "crm" || buyerType == "crm_customer" {
		return r.ResolveCRMBuyer(ctx, scopeKind, scopeID, reference)
	}
	return CanonicalBuyer{}, ErrEntityNotFound
}

func (r SQLCanonicalResolver) ResolveCRMBuyer(ctx context.Context, scopeKind string, scopeID uint64, reference string) (CanonicalBuyer, error) {
	if r.DB == nil || scopeKind != "agent" || scopeID == 0 {
		return CanonicalBuyer{}, ErrEntityNotFound
	}
	id, err := strconv.ParseInt(strings.TrimSpace(reference), 10, 64)
	if err != nil || id <= 0 {
		return CanonicalBuyer{}, ErrEntityNotFound
	}
	var buyer CanonicalBuyer
	var agentID, ownerID, korsalID, ownerAgentID sql.NullInt64
	var archived sql.NullTime
	var ownerRole string
	err = r.DB.QueryRowContext(ctx, `SELECT c.id,c.agent_id,c.owner_user_id,c.archived_at,u.korsal_id,u.agent_id,r.slug
		FROM crm_customers c JOIN users u ON u.id=c.owner_user_id JOIN roles r ON r.id=u.role_id
		WHERE c.id=? AND c.archived_at IS NULL`, id).Scan(&buyer.ID, &agentID, &ownerID, &archived, &korsalID, &ownerAgentID, &ownerRole)
	if errors.Is(err, sql.ErrNoRows) || archived.Valid || !agentID.Valid || uint64(agentID.Int64) != scopeID {
		return CanonicalBuyer{}, ErrEntityNotFound
	}
	if err != nil {
		return CanonicalBuyer{}, err
	}
	if !ownerID.Valid || (ownerRole != "sales" && ownerRole != "sales-kurir-sub" && ownerRole != "korsal" && ownerRole != "korsal-kurir-sub") {
		return CanonicalBuyer{}, ErrEntityNotFound
	}
	buyer.OwnerUserID = ownerID.Int64
	if korsalID.Valid {
		buyer.KorsalID = &korsalID.Int64
	}
	if ownerAgentID.Valid {
		buyer.AgentID = &ownerAgentID.Int64
	}
	if buyer.AgentID == nil || *buyer.AgentID != agentID.Int64 {
		return CanonicalBuyer{}, ErrEntityNotFound
	}
	buyer.Role = "crm"
	buyer.CRMCustomerID = id
	if ownerRole == "sales" || ownerRole == "sales-kurir-sub" {
		owner := buyer.OwnerUserID
		buyer.SalesID = &owner
	} else if ownerRole == "korsal" || ownerRole == "korsal-kurir-sub" {
		owner := buyer.OwnerUserID
		buyer.KorsalID = &owner
	}
	return buyer, nil
}

func (r SQLCanonicalResolver) ValidateAttributionReferences(ctx context.Context, buyer CanonicalBuyer, order NormalizedOrder) []FieldIssue {
	checks := []struct {
		field, expected, role string
		canonical             *int64
	}{
		{field: "expected_sales_ref", expected: strings.TrimSpace(order.Fields["expected_sales_ref"].Normalized), role: "sales", canonical: buyer.SalesID},
		{field: "expected_korsal_ref", expected: strings.TrimSpace(order.Fields["expected_korsal_ref"].Normalized), role: "korsal", canonical: buyer.KorsalID},
	}
	issues := make([]FieldIssue, 0)
	for _, check := range checks {
		if check.expected == "" {
			continue
		}
		if check.canonical == nil || *check.canonical <= 0 || buyer.AgentID == nil {
			issues = append(issues, FieldIssue{Field: check.field, Code: "attribution_mismatch", Message: "Referensi atribusi sumber tidak cocok dengan relasi kanonis."})
			continue
		}
		var count int
		roles := "r.slug IN ('korsal','korsal-kurir-sub')"
		if check.role == "sales" {
			roles = "r.slug IN ('sales','sales-kurir-sub')"
		}
		query := `SELECT COUNT(*) FROM users u JOIN roles r ON r.id=u.role_id WHERE u.id=? AND u.deleted_at IS NULL AND ` + roles +
			` AND u.agent_id=? AND (CAST(u.id AS CHAR)=? OR u.referral_code=?)`
		if err := r.DB.QueryRowContext(ctx, query, *check.canonical, *buyer.AgentID, check.expected, check.expected).Scan(&count); err != nil || count != 1 {
			issues = append(issues, FieldIssue{Field: check.field, Code: "attribution_mismatch", Message: "Referensi atribusi sumber tidak cocok dengan relasi kanonis."})
		}
	}
	return issues
}

func (r SQLCanonicalResolver) ResolveCatalogLine(ctx context.Context, scopeKind string, scopeID uint64, sku string) (CanonicalCatalogLine, error) {
	_ = scopeID
	if r.DB == nil || (scopeKind != "agent" && scopeKind != "account") {
		return CanonicalCatalogLine{}, ErrCanonicalValidationUnavailable
	}
	if strings.TrimSpace(sku) == "" {
		return CanonicalCatalogLine{}, ErrEntityNotFound
	}
	// catalog_skus is the canonical global registry. Its polymorphic owner is
	// explicit: product rows map to simple products, variant rows map to
	// product_variations and must retain their actual variation ID.
	var ownerType string
	var ownerID int64
	err := r.DB.QueryRowContext(ctx, `SELECT owner_type, owner_id FROM catalog_skus WHERE sku=?`, sku).Scan(&ownerType, &ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return CanonicalCatalogLine{}, ErrEntityNotFound
	}
	if err != nil {
		return CanonicalCatalogLine{}, ErrCanonicalValidationUnavailable
	}
	switch ownerType {
	case "product":
		var active, hasVariations int
		err = r.DB.QueryRowContext(ctx, `SELECT (status='active'), has_variations FROM products WHERE id=? AND deleted_at IS NULL`, ownerID).Scan(&active, &hasVariations)
		if errors.Is(err, sql.ErrNoRows) {
			return CanonicalCatalogLine{}, ErrEntityNotFound
		}
		if err != nil {
			return CanonicalCatalogLine{}, ErrCanonicalValidationUnavailable
		}
		// Variation parents do not have orderable product-level SKUs.
		if hasVariations != 0 {
			return CanonicalCatalogLine{}, ErrEntityNotFound
		}
		return CanonicalCatalogLine{ProductID: ownerID, Active: active == 1}, nil
	case "variant":
		var productID int64
		var variationActive, productActive, hasVariations int
		err = r.DB.QueryRowContext(ctx, `SELECT v.product_id, v.is_active, (p.status='active'), p.has_variations
			FROM product_variations v JOIN products p ON p.id=v.product_id
			WHERE v.id=? AND p.deleted_at IS NULL`, ownerID).Scan(&productID, &variationActive, &productActive, &hasVariations)
		if errors.Is(err, sql.ErrNoRows) {
			return CanonicalCatalogLine{}, ErrEntityNotFound
		}
		if err != nil {
			return CanonicalCatalogLine{}, ErrCanonicalValidationUnavailable
		}
		if hasVariations != 1 {
			return CanonicalCatalogLine{}, ErrEntityNotFound
		}
		variationID := ownerID
		return CanonicalCatalogLine{ProductID: productID, VariationID: &variationID, Active: variationActive == 1 && productActive == 1}, nil
	default:
		// Unknown/retired registry owner types are not candidates for a new order.
		return CanonicalCatalogLine{}, ErrEntityNotFound
	}
}

// NewValidationService builds a validation service.
func NewValidationService(d *db.DB) *ValidationService {
	return &ValidationService{DB: d}
}

func NewCanonicalValidationService(d *db.DB, resolver CanonicalResolver) *ValidationService {
	return &ValidationService{DB: d, Resolver: resolver, CanonicalEnabled: resolver != nil}
}

// ValidateStructural checks approved data worksheets, headers and row relationships.
// Required domain fields and typed values are checked separately before confirmation.
func (s *ValidationService) ValidateStructural(ctx context.Context, workbook SourceWorkbook, mapping ColumnMapping) (ValidationResult, error) {
	if err := ctx.Err(); err != nil {
		return ValidationResult{}, err
	}
	result := ValidationResult{State: "parsed", Issues: []FieldIssue{}}
	addIssue := func(sheet, code, message string) {
		result.State = "needs_resolution"
		result.IssueCounts.Error++
		result.Issues = append(result.Issues, FieldIssue{Sheet: sheet, Code: code, Message: message})
	}
	// Worksheet titles are source data, not contract identities. A validated
	// manual mapping binds each source title to exactly one canonical role.
	if _, issues := ValidateColumnMapping(workbook, mapping); len(issues) > 0 {
		result.State = "needs_resolution"
		result.IssueCounts.Error += len(issues)
		result.Issues = append(result.Issues, issues...)
		return result, nil
	}
	if result.IssueCounts.Error == 0 {
		if _, err := LinkSourceOrders(workbook, mapping); err != nil {
			var relationshipErr *SourceRelationshipError
			if errors.As(err, &relationshipErr) {
				result.State = "needs_resolution"
				result.IssueCounts.Error++
				result.Issues = append(result.Issues, FieldIssue{Sheet: relationshipErr.Sheet, Row: relationshipErr.Row, Code: "validation_failed", Message: "Referensi pesanan, detail, atau pembayaran tidak valid."})
			} else {
				addIssue("", "validation_failed", "Referensi pesanan, detail, atau pembayaran tidak valid.")
			}
		}
	}
	return result, nil
}

// ValidateDomain must not advertise success before canonical lookups are wired.
func (s *ValidationService) ValidateDomain(ctx context.Context, items []ImportItem) (ValidationResult, error) {
	if err := ctx.Err(); err != nil {
		return ValidationResult{}, err
	}
	if !s.CanonicalEnabled || s.Resolver == nil {
		return ValidationResult{}, ErrCanonicalValidationUnavailable
	}
	result := ValidationResult{State: "validated", Issues: []FieldIssue{}}
	for index, item := range items {
		resolved, err := s.Resolver.ResolveOrder(ctx, item)
		if err != nil {
			if errors.Is(err, ErrCanonicalValidationUnavailable) {
				return ValidationResult{}, ErrCanonicalValidationUnavailable
			}
			if errors.Is(err, ErrEntityNotFound) {
				result.Issues = append(result.Issues, FieldIssue{Row: index + 1, Code: "canonical_reference_not_found", Message: "Referensi kanonis tidak ditemukan dalam scope."})
				continue
			}
			return ValidationResult{}, ErrCanonicalValidationUnavailable
		}
		for _, issue := range resolved.Issues {
			issue.Row = index + 1
			result.Issues = append(result.Issues, issue)
		}
		if len(resolved.Lines) != len(item.Details) {
			if len(resolved.Issues) == 0 {
				return ValidationResult{}, ErrCanonicalValidationUnavailable
			}
		}
		for detailIndex, detail := range item.Details {
			if detailIndex >= len(resolved.Lines) {
				continue
			}
			if detail.Quantity <= 0 {
				result.Issues = append(result.Issues, FieldIssue{Row: index + 1, Column: detailIndex + 1, Field: "quantity", Code: "quantity_invalid", Message: "Kuantitas tidak valid."})
			}
			if !resolved.Lines[detailIndex].Active || resolved.Lines[detailIndex].ProductID <= 0 {
				result.Issues = append(result.Issues, FieldIssue{Row: index + 1, Column: detailIndex + 1, Field: "sku", Code: "sku_inactive", Message: "SKU tidak aktif."})
			}
		}
	}
	result.IssueCounts.Error = len(result.Issues)
	if result.IssueCounts.Error > 0 {
		result.State = "needs_resolution"
	}
	return result, nil
}

func (s *ValidationService) ValidatePreparedDomain(ctx context.Context, prepared []PreparedImportOrder, scopeID uint64) (ValidationResult, error) {
	if err := ctx.Err(); err != nil {
		return ValidationResult{}, err
	}
	if s.Resolver == nil || !s.CanonicalEnabled {
		return ValidationResult{}, ErrCanonicalValidationUnavailable
	}
	orders := make([]ImportItem, len(prepared))
	for i, item := range prepared {
		orders[i] = item.ImportItem
		orders[i].ScopeID = scopeID
	}
	result, err := s.ValidateDomain(ctx, orders)
	if err != nil {
		return ValidationResult{}, err
	}
	return result, nil
}

func (s *ValidationService) BuildResolvedCanonicalFingerprints(ctx context.Context, prepared []PreparedImportOrder) ([][32]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !s.CanonicalEnabled || s.Resolver == nil {
		return nil, ErrCanonicalValidationUnavailable
	}
	digests := make([][32]byte, len(prepared))
	for i, item := range prepared {
		resolved, err := s.Resolver.ResolveOrder(ctx, item.ImportItem)
		if err != nil {
			return nil, ErrCanonicalValidationUnavailable
		}
		if len(resolved.Issues) > 0 || resolved.Buyer.ID <= 0 || (resolved.Buyer.Role != "konsumen" && resolved.Buyer.Role != "crm") || resolved.ResolvedPaymentMethodCode == "" || len(resolved.Lines) != len(item.SourceNormalized.Details) {
			return nil, ErrCanonicalValidationUnavailable
		}
		digests[i], err = FingerprintCanonicalResolvedOrder(item.SourceNormalized, resolved.Buyer, resolved.Lines, resolved.ResolvedPaymentMethodCode)
		if err != nil {
			return nil, err
		}
	}
	return digests, nil
}

func (s *ValidationService) ValidateSourceDomain(ctx context.Context, items []NormalizedOrder, invoiceFallbackAllowed bool) ([]FieldIssue, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var issues []FieldIssue
	for index, order := range items {
		if err := ValidateOrderContract(order, invoiceFallbackAllowed); err != nil {
			var contractErr *ContractError
			if errors.As(err, &contractErr) {
				issues = append(issues, FieldIssue{Row: index + 1, Field: contractErr.Field, Code: contractErr.Code, Message: "Data sumber transaksi tidak valid."})
				continue
			}
			return nil, err
		}
	}
	return issues, nil
}
