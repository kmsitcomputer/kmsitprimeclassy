package transactionimport

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeApprovedExampleWorkbook(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template-Example.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	workbook, err := ReadXLSX(data)
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := ResolveHeaders(workbook)
	if err != nil {
		t.Fatal(err)
	}
	orders, issues := NormalizeWorkbook(workbook, mapping)
	if len(orders) != 8 {
		t.Fatalf("normalized order count=%d want 8", len(orders))
	}
	if len(issues) != 0 {
		t.Fatalf("unexpected normalization issues: %+v", issues[:min(len(issues), 8)])
	}
	if got := orders[0].Details[0]["quantity"].Normalized; got != "2" {
		t.Fatalf("quantity normalized=%q want 2", got)
	}
	if got := orders[1].Payments[0]["amount"].Normalized; got != "30000.00" {
		t.Fatalf("payment normalized=%q want 30000.00", got)
	}
	if got := orders[0].Fields["buyer_type"].Normalized; got != "consumer" {
		t.Fatalf("approved buyer type normalized=%q want consumer", got)
	}
}

func TestNormalizeTargetStateRejectsUnknownAliasesBeforePreview(t *testing.T) {
	for field, input := range map[string]string{
		"target_order_status":    "completed_fake",
		"target_payment_status":  "settled_by_source",
		"target_shipment_status": "courier_delivered",
	} {
		issues := []FieldIssue{}
		row := normalizeRow(false, "Pesanan", SourceRow{Number: 17, Fields: map[string]SourceCell{field: {Display: input}}}, &issues)
		if row[field].Normalized != "unsupported" {
			t.Errorf("%s normalized unknown value %q as %q", field, input, row[field].Normalized)
		}
		found := false
		for _, issue := range issues {
			if issue.Code == "target_state_unreachable" && issue.Field == field && issue.Row == 17 {
				found = true
			}
		}
		if !found {
			t.Errorf("%s unknown value did not produce a located blocking issue: %+v", field, issues)
		}
	}
	for field, input := range map[string]string{
		"target_order_status":    "terkirim",
		"target_payment_status":  "dibayar sebagian",
		"target_shipment_status": "dikirim",
	} {
		issues := []FieldIssue{}
		row := normalizeRow(false, "Pesanan", SourceRow{Number: 18, Fields: map[string]SourceCell{field: {Display: input}}}, &issues)
		unreachable := false
		for _, issue := range issues {
			if issue.Code == "target_state_unreachable" && issue.Field == field {
				unreachable = true
			}
		}
		if row[field].Normalized == "unsupported" || unreachable {
			t.Errorf("approved target %s=%q rejected as %+v; issues=%+v", field, input, row[field], issues)
		}
	}
}

func TestManualMappingAcceptsRenamedSheetsAndHeaders(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template-Example.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	workbook, err := ReadXLSX(data)
	if err != nil {
		t.Fatal(err)
	}
	for canonical, renamed := range map[string]string{"Pesanan": "Orders", "Detail Pesanan": "Items", "Pembayaran": "PaymentEvents"} {
		workbook.Sheets[renamed] = workbook.Sheets[canonical]
		delete(workbook.Sheets, canonical)
	}
	entries := make([]MappingEntry, 0)
	for role, sourceSheet := range map[string]string{"Pesanan": "Orders", "Detail Pesanan": "Items", "Pembayaran": "PaymentEvents"} {
		for _, field := range ContractFields() {
			if field["worksheet_display_name"] != role {
				continue
			}
			entries = append(entries, MappingEntry{SourceSheet: sourceSheet, SourceSheetRole: role, SourceHeader: field["display_header"].(string), CanonicalField: field["canonical_field"].(string)})
		}
	}
	for sheet, rows := range workbook.Sheets {
		if sheet == "Panduan Pengisian" || len(rows) == 0 {
			continue
		}
		for column := range rows[0] {
			rows[0][column].Display = "mapped_" + rows[0][column].Display
		}
		workbook.Sheets[sheet] = rows
	}
	for index := range entries {
		entries[index].SourceHeader = "mapped_" + entries[index].SourceHeader
		entries[index].AcceptedAlias = true
	}
	mapping, issues := BuildManualMapping(workbook, entries)
	if len(issues) > 0 {
		t.Fatalf("manual mapping issues: %+v", issues)
	}
	orders, issues := NormalizeWorkbook(workbook, mapping)
	if len(issues) > 0 || len(orders) != 8 {
		t.Fatalf("orders=%d issues=%+v", len(orders), issues)
	}
	if orders[0].Details[0]["quantity"].Normalized != "2" {
		t.Fatalf("manual mapping quantity=%q", orders[0].Details[0]["quantity"].Normalized)
	}
}

func TestManualHeaderSuggestionsDoNotGuessRenamedWorksheetRoles(t *testing.T) {
	workbook := SourceWorkbook{Sheets: map[string][][]SourceCell{
		"Order Data":   {{{Display: "No. Transaksi"}}},
		"Line Data":    {{{Display: "Kode Kue"}}},
		"Payment Data": {{{Display: "Referensi Pembayaran"}}},
	}}
	if got := ResolveManualHeaderEntries(workbook); len(got) != 0 {
		t.Fatalf("unsafe implicit role suggestions: %+v", got)
	}
}

func TestApplyResolutionsTargetsAllApprovedDomainsAndDetailOccurrences(t *testing.T) {
	orders := []NormalizedOrder{{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: "TX-1"}}, Details: []map[string]FieldValue{{"source_item_ref": {Normalized: "ITEM-A"}, "sku": {Normalized: "BAD"}}, {"source_item_ref": {Normalized: "ITEM-B"}, "sku": {Normalized: "OLD"}}}}}
	resolutions := []ImportResolution{
		{OccurrenceID: "TX-1", Field: "buyer", CanonicalEntityID: "31"},
		{OccurrenceID: "TX-1", Field: "sales", CanonicalEntityID: "33"},
		{OccurrenceID: "TX-1", Field: "korsal", CanonicalEntityID: "34"},
		{OccurrenceID: "TX-1", Field: "voucher", CanonicalEntityID: "V-1"},
		{OccurrenceID: "TX-1", Field: "region", TargetField: "village_id", CanonicalEntityID: "501"},
		{OccurrenceID: "TX-1", Field: "product", TargetRef: "ITEM-A", CanonicalEntityID: "SKU-A"},
		{OccurrenceID: "TX-1", Field: "variation", TargetRef: "ITEM-B", CanonicalEntityID: "SKU-B"},
	}
	resolved, err := ApplyResolutions(orders, resolutions)
	if err != nil {
		t.Fatal(err)
	}
	got := resolved[0]
	for key, want := range map[string]string{"buyer_reference": "31", "buyer_type": "consumer", "expected_sales_ref": "33", "expected_korsal_ref": "34", "voucher_code": "V-1", "village_id": "501"} {
		if got.Fields[key].Normalized != want {
			t.Errorf("%s=%q want %q", key, got.Fields[key].Normalized, want)
		}
	}
	if got.Details[0]["sku"].Normalized != "SKU-A" || got.Details[1]["sku"].Normalized != "SKU-B" {
		t.Fatalf("wrong detail item target: %+v", got.Details)
	}
	if orders[0].Details[0]["sku"].Normalized != "BAD" {
		t.Fatal("resolution mutated immutable normalized input")
	}
}

func TestFingerprintOrderDeterministicAndSensitive(t *testing.T) {
	order := NormalizedOrder{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: "SRC-1"}, "buyer_reference": {Normalized: "BUYER-1"}}, Details: []map[string]FieldValue{{"sku": {Normalized: "SKU-1"}, "quantity": {Normalized: "2"}}}}
	semantic, canonical, err := FingerprintOrder(order)
	if err != nil {
		t.Fatal(err)
	}
	semanticAgain, canonicalAgain, err := FingerprintOrder(order)
	if err != nil || semantic != semanticAgain || canonical != canonicalAgain {
		t.Fatalf("fingerprints are not stable: %v", err)
	}
	order.Fields["buyer_reference"] = FieldValue{Normalized: "BUYER-2"}
	semanticChanged, canonicalChanged, err := FingerprintOrder(order)
	if err != nil {
		t.Fatal(err)
	}
	if semanticChanged == semantic {
		t.Fatal("source buyer reference change must alter source semantic fingerprint")
	}
	if canonicalChanged == canonical {
		t.Fatal("buyer change must alter canonical payload fingerprint")
	}
	if want := sha256.Sum256([]byte("different")); canonicalChanged == want {
		t.Fatal("unexpected degenerate digest")
	}
}

func TestNormalizeWorkbookRejectsNumericTextIdentifier(t *testing.T) {
	row := SourceRow{Number: 2, Fields: map[string]SourceCell{
		"source_transaction_ref": {Raw: "123", Display: "123"},
		"buyer_type":             {Raw: "consumer", Display: "consumer"},
	}}
	issues := []FieldIssue{}
	values := normalizeRow(false, "Pesanan", row, &issues)
	if values["source_transaction_ref"].Normalized != "123" {
		t.Fatalf("reference=%q", values["source_transaction_ref"].Normalized)
	}
	if len(issues) == 0 {
		t.Fatal("missing required field and type issues should be reported")
	}
}

func TestNormalizeWorkbookRejectsStaleOrTamperedMapping(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template-Example.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	workbook, err := ReadXLSX(data)
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := ResolveHeaders(workbook)
	if err != nil {
		t.Fatal(err)
	}
	mapping.Version = "stale"
	if orders, issues := NormalizeWorkbook(workbook, mapping); len(orders) != 0 || len(issues) != 1 || issues[0].Code != "mapping_version_invalid" {
		t.Fatalf("stale mapping result orders=%d issues=%+v", len(orders), issues)
	}
	mapping, _ = ResolveHeaders(workbook)
	mapping.Fields["Pesanan"]["source_transaction_ref"] = 100
	if orders, issues := NormalizeWorkbook(workbook, mapping); len(orders) != 0 || len(issues) != 1 || issues[0].Code != "mapping_invalid" {
		t.Fatalf("tampered mapping result orders=%d issues=%+v", len(orders), issues)
	}
}

func TestFingerprintOrderIsIndependentOfMapInsertionOrder(t *testing.T) {
	a := NormalizedOrder{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: "T-1"}, "buyer_reference": {Normalized: "C-1"}}}
	b := NormalizedOrder{Fields: map[string]FieldValue{"buyer_reference": {Normalized: "C-1"}, "source_transaction_ref": {Normalized: "T-1"}}}
	_, aCanonical, err := FingerprintOrder(a)
	if err != nil {
		t.Fatal(err)
	}
	_, bCanonical, err := FingerprintOrder(b)
	if err != nil || aCanonical != bCanonical {
		t.Fatalf("map order changed canonical fingerprint: %v", err)
	}
}

func TestFingerprintOrderTracksOrderedRowsAndCounts(t *testing.T) {
	base := NormalizedOrder{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: "T-1"}}, Details: []map[string]FieldValue{{"source_item_ref": {Normalized: "1"}, "sku": {Normalized: "A"}}, {"source_item_ref": {Normalized: "2"}, "sku": {Normalized: "B"}}}}
	_, first, _ := FingerprintOrder(base)
	base.Details[0], base.Details[1] = base.Details[1], base.Details[0]
	_, reversed, _ := FingerprintOrder(base)
	if first == reversed {
		t.Fatal("source row order mutation did not change fingerprint")
	}
	base.Details = base.Details[:1]
	_, shortened, _ := FingerprintOrder(base)
	if shortened == reversed {
		t.Fatal("child row count mutation did not change fingerprint")
	}
}

func TestNewIdentityFromOrderUsesInvoiceOnlyWhenProvenUnique(t *testing.T) {
	ns := AuthorizedNamespace{ID: "namespace", ScopeKind: "agent", ScopeID: 7}
	order := NormalizedOrder{Fields: map[string]FieldValue{"source_invoice_ref": {Normalized: "INV-1"}}}
	if _, err := NewIdentityFromOrder(ns, order); err == nil {
		t.Fatal("invoice fallback accepted without namespace uniqueness evidence")
	}
	ns.InvoiceReferencesUnique = true
	id, err := NewIdentityFromOrder(ns, order)
	if err != nil || id.ReferenceKind != "invoice_ref" || id.Reference != "INV-1" {
		t.Fatalf("invoice fallback identity=%+v err=%v", id, err)
	}
	order.Fields["source_transaction_ref"] = FieldValue{Normalized: "TX-1"}
	id, err = NewIdentityFromOrder(ns, order)
	if err != nil || id.ReferenceKind != "transaction_ref" || id.Reference != "TX-1" || id.SecondaryReference != "INV-1" {
		t.Fatalf("primary identity=%+v err=%v", id, err)
	}
}

func TestSourceSemanticFingerprintIncludesComparisonOnlyFields(t *testing.T) {
	order := NormalizedOrder{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: "TX-1"}, "expected_sales_ref": {Normalized: "SALES-A"}}}
	first := SourceSemanticFingerprint(order)
	order.Fields["expected_sales_ref"] = FieldValue{Normalized: "SALES-B"}
	if second := SourceSemanticFingerprint(order); second == first {
		t.Fatal("comparison-only source field must affect semantic fingerprint")
	}
}

func TestValidateOrderContractKeepsPaymentEventsAsDeclarations(t *testing.T) {
	order := NormalizedOrder{
		Fields:   map[string]FieldValue{"source_transaction_ref": {Normalized: "TX-1"}},
		Details:  []map[string]FieldValue{{"quantity": {Normalized: "2"}}},
		Payments: []map[string]FieldValue{{"source_payment_ref": {Normalized: "PAY-1"}, "event_type": {Normalized: "down_payment"}, "payment_method": {Normalized: "transfer"}, "amount": {Normalized: "125.00"}, "declared_event_date": {Normalized: "2026-11-24T10:00:00+07:00"}, "evidence_ref": {Normalized: "local-evidence"}, "source_event_status": {Normalized: "received"}}},
	}
	if err := ValidateOrderContract(order, false); err != nil {
		t.Fatal(err)
	}
	encoded, err := EncodePaymentDeclarations(order)
	if err != nil {
		t.Fatal(err)
	}
	var declarations []map[string]string
	if err := json.Unmarshal(encoded, &declarations); err != nil {
		t.Fatal(err)
	}
	if len(declarations) != 1 || declarations[0]["declared_amount"] != "125.00" || declarations[0]["source_event_status"] != "received" {
		t.Fatalf("declaration=%s", encoded)
	}
	order.Payments[0]["amount"] = FieldValue{Normalized: "-1.00"}
	if err := ValidateDeclaredPayments(order); err == nil {
		t.Fatal("negative declared payment accepted")
	}
}

func TestCanonicalFingerprintUsesResolvedBuyerAndCatalogNotSourcePrices(t *testing.T) {
	order := NormalizedOrder{Fields: map[string]FieldValue{"payment_method": {Normalized: "transfer"}, "source_unit_price": {Normalized: "100.00"}}, Details: []map[string]FieldValue{{"quantity": {Normalized: "2"}, "source_unit_price": {Normalized: "100.00"}}}}
	resolved := []CanonicalCatalogLine{{ProductID: 10, Active: true}}
	buyer := CanonicalBuyer{ID: 5, Role: "konsumen"}
	a, err := FingerprintCanonicalResolvedOrder(order, buyer, resolved, "transfer")
	if err != nil {
		t.Fatal(err)
	}
	order.Fields["source_unit_price"] = FieldValue{Normalized: "999.00"}
	order.Details[0]["source_unit_price"] = FieldValue{Normalized: "999.00"}
	b, err := FingerprintCanonicalResolvedOrder(order, buyer, resolved, "transfer")
	if err != nil || a != b {
		t.Fatalf("source declared prices altered server canonical digest: %v", err)
	}
	otherBuyer := CanonicalBuyer{ID: 6, Role: "konsumen"}
	c, err := FingerprintCanonicalResolvedOrder(order, otherBuyer, resolved, "transfer")
	if err != nil || a == c {
		t.Fatalf("resolved buyer did not alter canonical digest: %v", err)
	}
	d, err := FingerprintCanonicalResolvedOrder(order, buyer, resolved, "cod")
	if err != nil || d == a {
		t.Fatalf("resolved payment method did not alter canonical digest: %v", err)
	}
	order.Fields["voucher_code"] = FieldValue{Normalized: "UNVERIFIED-VOUCHER"}
	e, err := FingerprintCanonicalResolvedOrder(order, buyer, resolved, "transfer")
	if err != nil || e == a {
		t.Fatalf("voucher intent must be bound into canonical digest: %v", err)
	}
}

func TestCanonicalPayloadFingerprintExcludesSourcePaymentDeclaration(t *testing.T) {
	order := NormalizedOrder{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: "TX"}, "payment_method": {Normalized: "transfer"}}, Details: []map[string]FieldValue{{"quantity": {Normalized: "1"}}}}
	lines := []CanonicalCatalogLine{{ProductID: 3, Active: true}}
	a, err := FingerprintCanonicalResolvedOrder(order, CanonicalBuyer{ID: 9, Role: "konsumen"}, lines, "transfer")
	if err != nil {
		t.Fatal(err)
	}
	order.Payments = []map[string]FieldValue{{"source_payment_ref": {Normalized: "PAY-A"}, "amount": {Normalized: "100.00"}}}
	b, err := FingerprintCanonicalResolvedOrder(order, CanonicalBuyer{ID: 9, Role: "konsumen"}, lines, "transfer")
	if err != nil || a != b {
		t.Fatalf("source payment declaration altered canonical order/payment truth digest: %v", err)
	}
}

func TestCanonicalFingerprintSeparatesConsumerAndCRMIdentities(t *testing.T) {
	order := NormalizedOrder{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: "SRC-1"}}, Details: []map[string]FieldValue{{"quantity": {Normalized: "1"}}}}
	lines := []CanonicalCatalogLine{{ProductID: 8, Active: true}}
	consumerDigest, err := FingerprintCanonicalResolvedOrder(order, CanonicalBuyer{ID: 9, Role: "konsumen"}, lines, "transfer")
	if err != nil {
		t.Fatal(err)
	}
	crmDigest, err := FingerprintCanonicalResolvedOrder(order, CanonicalBuyer{ID: 9, Role: "crm", CRMCustomerID: 9}, lines, "transfer")
	if err != nil {
		t.Fatal(err)
	}
	if consumerDigest == crmDigest {
		t.Fatal("consumer and CRM canonical identities shared a payload fingerprint")
	}
}

func TestCanonicalOrderAndPaymentHandoffAreSeparated(t *testing.T) {
	order := NormalizedOrder{Fields: map[string]FieldValue{"payment_method": {Normalized: "transfer"}}, Details: []map[string]FieldValue{{"quantity": {Normalized: "1"}}}}
	resolved := CanonicalValidationResult{Buyer: CanonicalBuyer{ID: 4, Role: "konsumen"}, Lines: []CanonicalCatalogLine{{ProductID: 8, Active: true}}, ResolvedPaymentMethodCode: "transfer", CanonicalPaymentDeclarations: [][]byte{[]byte(`{"source_payment_ref":"P-1","declared_amount":"100.00"}`)}}
	orderDigest, handoff, err := FingerprintCanonicalOrderAndPaymentHandoff(order, resolved)
	if err != nil || orderDigest == ([32]byte{}) {
		t.Fatalf("order digest=%x err=%v", orderDigest, err)
	}
	var encodedDeclarations []string
	if err := json.Unmarshal(handoff, &encodedDeclarations); err != nil {
		t.Fatal(err)
	}
	decoded, _ := base64.StdEncoding.DecodeString(strings.Trim(encodedDeclarations[0], "\""))
	if strings.Contains(string(decoded), "verified") || !strings.Contains(string(decoded), "declared_amount") {
		t.Fatalf("unsafe payment handoff=%s", handoff)
	}
	first := append([]byte(nil), handoff...)
	resolved.CanonicalPaymentDeclarations[0] = []byte(`{"source_payment_ref":"P-1","declared_amount":"999.00"}`)
	nextDigest, nextHandoff, err := FingerprintCanonicalOrderAndPaymentHandoff(order, resolved)
	if err != nil || nextDigest != orderDigest || bytes.Equal(first, nextHandoff) {
		t.Fatalf("payment source changed canonical order fingerprint or not handoff: %v", err)
	}
}

func TestPrepareImportOrdersBindsNamespaceIdentityAndSourceSemantics(t *testing.T) {
	config := &NamespaceConfig{NamespaceID: "namespace", ScopeKind: "agent", ScopeID: 7, Status: "active", ConfigVersion: 1, ReferencePolicy: ReferencePolicy{TransactionRefUnique: true}}
	order := NormalizedOrder{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: "TX-01"}, "source_invoice_ref": {Normalized: "INV-01"}, "buyer_type": {Normalized: "consumer"}, "buyer_reference": {Normalized: "9"}}, Details: []map[string]FieldValue{{"source_item_ref": {Normalized: "LINE-1"}, "sku": {Normalized: "SKU-1"}, "quantity": {Normalized: "2"}}}}
	prepared, err := PrepareImportOrders(config, []NormalizedOrder{order})
	if err != nil || len(prepared) != 1 {
		t.Fatalf("prepared=%+v err=%v", prepared, err)
	}
	if prepared[0].Identity.Reference != "TX-01" || prepared[0].Identity.SecondaryReference != "INV-01" || prepared[0].ImportItem.ScopeID != 7 || prepared[0].SourceSemanticFingerprint == ([32]byte{}) {
		t.Fatalf("prepared identity/data inconsistent: %+v", prepared[0])
	}
	order.Fields["source_invoice_ref"] = FieldValue{Normalized: "INV-02"}
	next, err := PrepareImportOrders(config, []NormalizedOrder{order})
	if err != nil {
		t.Fatal(err)
	}
	if next[0].Identity.Digest() != prepared[0].Identity.Digest() || next[0].Identity.SecondaryReference == prepared[0].Identity.SecondaryReference || next[0].SourceSemanticFingerprint == prepared[0].SourceSemanticFingerprint {
		t.Fatal("secondary invoice change must preserve identity key and change semantic evidence")
	}
	if next[0].IdentityPayloadFingerprint != prepared[0].IdentityPayloadFingerprint {
		t.Fatal("invoice secondary reference must not leak into identity payload digest")
	}
}

func TestApplyResolutionsRejectsMissingOrAmbiguousItem(t *testing.T) {
	order := NormalizedOrder{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: "TX"}}}
	resolution := ImportResolution{OccurrenceID: "TX", Field: "product", TargetRef: "LINE", CanonicalEntityID: "SKU"}
	if _, err := ApplyResolutions([]NormalizedOrder{order}, []ImportResolution{resolution}); err != ErrEntityNotFound {
		t.Fatalf("missing item: %v", err)
	}
	line := map[string]FieldValue{"source_item_ref": {Normalized: "LINE"}}
	order.Details = []map[string]FieldValue{line, line}
	if _, err := ApplyResolutions([]NormalizedOrder{order}, []ImportResolution{resolution}); err != ErrBatchConflict {
		t.Fatalf("ambiguous item: %v", err)
	}
}
