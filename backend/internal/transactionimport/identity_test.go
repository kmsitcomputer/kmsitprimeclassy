package transactionimport

import (
	"errors"
	"testing"
)

func TestIdentityReferenceRules(t *testing.T) {
	ns := AuthorizedNamespace{ID: "test-namespace", ScopeKind: "agent", ScopeID: 12, InvoiceReferencesUnique: true}
	a, err := NewIdentity(ns, "00Cafe\u0301", "invoice-a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewIdentity(ns, "00Café", "invoice-b")
	if err != nil || a.Digest() != b.Digest() || a.Reference != "00Café" || a.SecondaryReference != "invoice-a" || b.SecondaryReference != "invoice-b" {
		t.Fatalf("invoice is consistency evidence, not identity: %v, %v", b, err)
	}
	invoice, err := NewIdentity(ns, "", "invoice-a")
	if err != nil || invoice.ReferenceKind != "invoice_ref" || invoice.Digest() == a.Digest() {
		t.Fatalf("invoice fallback: %v, %v", invoice, err)
	}
	if changedInvoice, err := NewIdentity(ns, "00Café", "invoice-c"); err != nil || changedInvoice.Digest() != a.Digest() || changedInvoice.SecondaryReference == a.SecondaryReference {
		t.Fatalf("secondary invoice evidence must differ without changing identity key: %v, %v", changedInvoice, err)
	}
	for _, ref := range []string{" 0001", "0001 ", "00\x001", "\xff"} {
		if _, err := NewIdentity(ns, ref, "invoice-a"); err == nil {
			t.Fatalf("accepted invalid transaction reference %q", ref)
		}
	}
	ns.InvoiceReferencesUnique = false
	if _, err := NewIdentity(ns, "", "invoice-a"); err == nil {
		t.Fatal("accepted invoice fallback without namespace uniqueness")
	}
	prior := a
	if err := ValidatePriorReferenceHistory(Identity{Version: 1, ScopeKind: "agent", ScopeID: 12, NamespaceID: ns.ID, ReferenceKind: "invoice_ref", Reference: "invoice-a"}, &prior); err == nil {
		t.Fatal("identity switched from registered transaction reference to invoice fallback")
	}
	changedSecondary := a
	changedSecondary.SecondaryReference = "invoice-other"
	if err := ValidatePriorReferenceHistory(changedSecondary, &prior); err == nil {
		t.Fatal("changed invoice secondary reference was accepted")
	}
	if _, err := IdentityForCapture(ns, NormalizedOrder{Fields: map[string]FieldValue{"source_invoice_ref": {Normalized: "invoice-a"}}}, &prior); err == nil {
		t.Fatal("capture identity fallback bypassed prior transaction reference history")
	}
	invoicePrior := invoice
	if err := ValidatePriorReferenceHistory(invoice, &invoicePrior); err != nil {
		t.Fatalf("exact invoice-fallback replay rejected: %v", err)
	}
}

func TestAuthorizedNamespaceRequiresExplicitStableTransactionPolicy(t *testing.T) {
	cfg := &NamespaceConfig{NamespaceID: "namespace", ScopeKind: "agent", ScopeID: 4, Status: "active", ConfigVersion: 1, ReferencePolicy: ReferencePolicy{TransactionRefUnique: true}}
	ns, err := AuthorizedNamespaceFromConfig(cfg)
	if err != nil || ns.ID != "namespace" {
		t.Fatalf("namespace mapping=%+v err=%v", ns, err)
	}
	cfg.ReferencePolicy.TransactionRefUnique = false
	if _, err := AuthorizedNamespaceFromConfig(cfg); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("missing stable identity policy accepted: %v", err)
	}
}
