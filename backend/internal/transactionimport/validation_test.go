package transactionimport

import (
	"context"
	"errors"
	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"testing"
)

type fixtureResolver struct {
	buyerErr error
	lines    []CanonicalCatalogLine
	issues   []FieldIssue
}

func (r fixtureResolver) ResolveOrder(context.Context, ImportItem) (CanonicalValidationResult, error) {
	if r.buyerErr != nil {
		return CanonicalValidationResult{}, r.buyerErr
	}
	return CanonicalValidationResult{Buyer: CanonicalBuyer{ID: 1}, Lines: r.lines, Issues: r.issues}, nil
}

func TestValidateDomainPreservesRowIssuesWithoutLosingResolvedLines(t *testing.T) {
	service := NewCanonicalValidationService(nil, fixtureResolver{lines: []CanonicalCatalogLine{{ProductID: 5, Active: true}}, issues: []FieldIssue{{Field: "payment_method", Code: "payment_method_not_found", Message: "not available"}}})
	result, err := service.ValidateDomain(context.Background(), []ImportItem{{BuyerType: "consumer", ScopeKind: "account", ScopeID: 1, Details: []ImportDetail{{SKU: "A", Quantity: 1}}}})
	if err != nil || result.State != "needs_resolution" || len(result.Issues) != 1 || result.Issues[0].Code != "payment_method_not_found" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestValidateDomainKeepsRowLevelIssuesOnPartialCanonicalResolution(t *testing.T) {
	service := NewCanonicalValidationService(nil, fixtureResolver{issues: []FieldIssue{{Field: "sku", Column: 1, Code: "sku_not_found"}}})
	result, err := service.ValidateDomain(context.Background(), []ImportItem{{BuyerType: "consumer", Details: []ImportDetail{{SKU: "BAD", Quantity: 1}}}})
	if err != nil || result.State != "needs_resolution" || len(result.Issues) != 1 || result.Issues[0].Row != 1 || result.Issues[0].Code != "sku_not_found" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

type partialResolver struct{}

func (partialResolver) ResolveOrder(_ context.Context, item ImportItem) (CanonicalValidationResult, error) {
	return CanonicalValidationResult{Buyer: CanonicalBuyer{ID: 1}, Lines: nil, Issues: []FieldIssue{{Field: "sku", Code: "sku_not_found"}}}, nil
}

func TestValidateDomainDoesNotCallMissingLineResolved(t *testing.T) {
	service := NewCanonicalValidationService(nil, partialResolver{})
	result, err := service.ValidateDomain(context.Background(), []ImportItem{{Details: []ImportDetail{{SKU: "x", Quantity: 1}}}})
	if err != nil || result.State != "needs_resolution" || len(result.Issues) != 1 || result.Issues[0].Code != "sku_not_found" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestCanonicalScopePolicyAllowsOnlyOwnerImportRolesOnTheirBranch(t *testing.T) {
	resolver := SQLCanonicalResolver{}
	agentID := int64(20)
	buyer := CanonicalBuyer{ID: 100, Role: "konsumen", AgentID: &agentID}
	for _, role := range []string{"agen", "admin"} {
		actor := &auth.User{ID: 21, Role: role, AgentID: &agentID, Status: "active"}
		if err := resolver.ValidateScopePolicy(actor, "agent", 20, buyer); err != nil {
			t.Errorf("%s denied in-branch buyer: %v", role, err)
		}
	}
	actor := &auth.User{ID: 21, Role: "sales", AgentID: &agentID, Status: "active"}
	if !errors.Is(resolver.ValidateScopePolicy(actor, "agent", 20, buyer), ErrEntityNotFound) {
		t.Fatal("Sales unexpectedly retained import access")
	}
	otherAgent := int64(30)
	for _, role := range []string{"agen", "admin"} {
		actor := &auth.User{ID: 21, Role: role, AgentID: &otherAgent, Status: "active"}
		if !errors.Is(resolver.ValidateScopePolicy(actor, "agent", 20, buyer), ErrEntityNotFound) {
			t.Errorf("%s accepted foreign Agent scope", role)
		}
	}
}

func TestCanonicalScopePolicyAcceptsOnlyInScopeCRMBuyer(t *testing.T) {
	resolver := SQLCanonicalResolver{}
	agentID := int64(20)
	actor := &auth.User{ID: 21, Role: "admin", AgentID: &agentID, Status: "active"}
	buyer := CanonicalBuyer{ID: 100, Role: "crm", AgentID: &agentID, OwnerUserID: 33}
	if err := resolver.ValidateScopePolicy(actor, "agent", 20, buyer); err != nil {
		t.Fatalf("in-scope CRM buyer denied: %v", err)
	}
	otherAgent := int64(30)
	buyer.AgentID = &otherAgent
	if !errors.Is(resolver.ValidateScopePolicy(actor, "agent", 20, buyer), ErrEntityNotFound) {
		t.Fatal("out-of-scope CRM buyer accepted")
	}
}

func ptrInt64(value int64) *int64 { return &value }

func TestValidateDomainFailsClosedByDefaultAndScopesFixtures(t *testing.T) {
	if _, err := NewValidationService(nil).ValidateDomain(context.Background(), nil); !errors.Is(err, ErrCanonicalValidationUnavailable) {
		t.Fatalf("default canonical result=%v", err)
	}
	service := NewCanonicalValidationService(nil, fixtureResolver{lines: []CanonicalCatalogLine{{ProductID: 2, Active: true}}})
	result, err := service.ValidateDomain(context.Background(), []ImportItem{{BuyerType: "consumer", ScopeKind: "account", ScopeID: 1, BuyerReference: "1", Details: []ImportDetail{{SKU: "SKU-1", Quantity: 1}}}})
	if err != nil || result.State != "validated" || len(result.Issues) != 0 {
		t.Fatalf("domain result=%+v err=%v", result, err)
	}
}

func TestValidateDomainUnknownAndUnavailableAreDifferent(t *testing.T) {
	unknown := NewCanonicalValidationService(nil, fixtureResolver{buyerErr: ErrEntityNotFound})
	result, err := unknown.ValidateDomain(context.Background(), []ImportItem{{BuyerType: "consumer"}})
	if err != nil || result.State != "needs_resolution" || len(result.Issues) != 1 {
		t.Fatalf("unknown result=%+v err=%v", result, err)
	}
	unavailable := NewCanonicalValidationService(nil, fixtureResolver{buyerErr: ErrCanonicalValidationUnavailable})
	if _, err := unavailable.ValidateDomain(context.Background(), []ImportItem{{}}); !errors.Is(err, ErrCanonicalValidationUnavailable) {
		t.Fatalf("unavailable result=%v", err)
	}
}

func TestValidateDomainRejectsMismatchedCanonicalLineCount(t *testing.T) {
	service := NewCanonicalValidationService(nil, fixtureResolver{lines: nil})
	_, err := service.ValidateDomain(context.Background(), []ImportItem{{BuyerType: "consumer", ScopeKind: "account", ScopeID: 1, BuyerReference: "1", Details: []ImportDetail{{SKU: "SKU", Quantity: 1}}}})
	if !errors.Is(err, ErrCanonicalValidationUnavailable) {
		t.Fatalf("missing canonical line should fail closed, got %v", err)
	}
}

func TestValidateSourceDomainRequiresApprovedIdentityAndPaymentDeclarations(t *testing.T) {
	service := NewValidationService(nil)
	base := NormalizedOrder{
		Fields:  map[string]FieldValue{"source_transaction_ref": {Normalized: "TX-1"}},
		Details: []map[string]FieldValue{{"quantity": {Normalized: "1"}}},
	}
	issues, err := service.ValidateSourceDomain(context.Background(), []NormalizedOrder{base}, false)
	if err != nil || len(issues) != 0 {
		t.Fatalf("valid source issues=%+v err=%v", issues, err)
	}
	missingIdentity := base
	missingIdentity.Fields = map[string]FieldValue{}
	issues, err = service.ValidateSourceDomain(context.Background(), []NormalizedOrder{missingIdentity}, false)
	if err != nil || len(issues) != 1 || issues[0].Code != "identity_reference_missing" {
		t.Fatalf("missing identity issues=%+v err=%v", issues, err)
	}
	badPayment := base
	badPayment.Payments = []map[string]FieldValue{{"event_type": {Normalized: "paid"}, "amount": {Normalized: "10.00"}}}
	issues, err = service.ValidateSourceDomain(context.Background(), []NormalizedOrder{badPayment}, false)
	if err != nil || len(issues) != 1 || issues[0].Code != "payment_event_type_invalid" {
		t.Fatalf("invalid payment issues=%+v err=%v", issues, err)
	}
	invoiceFallback := NormalizedOrder{Fields: map[string]FieldValue{"source_invoice_ref": {Normalized: "INV-1"}}, Details: base.Details}
	issues, err = service.ValidateSourceDomain(context.Background(), []NormalizedOrder{invoiceFallback}, true)
	if err != nil || len(issues) != 0 {
		t.Fatalf("approved invoice fallback issues=%+v err=%v", issues, err)
	}
}

func TestApprovedPaymentEventLabelsNormalizeWithoutMakingPaymentsCanonical(t *testing.T) {
	cases := map[string]string{
		"Pembayaran Awal": "initial_payment", "Uang Muka (DP)": "down_payment",
		"Cicilan": "installment", "Pelunasan": "settlement",
		"Pembayaran Tambahan": "additional_payment", "Penagihan COD": "cod_collection",
	}
	for display, expected := range cases {
		if got := NormalizeEventType(display); got != expected {
			t.Errorf("NormalizeEventType(%q)=%q, want %q", display, got, expected)
		}
	}
	if got := NormalizeEventType("paid"); got != "paid" {
		t.Fatalf("unknown payment label was unexpectedly rewritten: %q", got)
	}
}
