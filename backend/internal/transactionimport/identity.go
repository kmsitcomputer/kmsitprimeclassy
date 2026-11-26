package transactionimport

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var (
	ErrInvalidScope     = errors.New("invalid import identity scope")
	ErrInvalidReference = errors.New("invalid import identity reference")
)

// AuthorizedNamespace contains identity inputs resolved by the server.
// The caller must check current namespace access before constructing a key.
type AuthorizedNamespace struct {
	ID                      string
	ScopeKind               string
	ScopeID                 uint64
	InvoiceReferencesUnique bool
}

// Identity is the complete durable key. Compare the tuple after digest lookup.
type Identity struct {
	Version            uint16 `json:"identity_version"`
	ScopeKind          string `json:"account_scope_kind"`
	ScopeID            uint64 `json:"account_scope_id"`
	NamespaceID        string `json:"business_namespace_id"`
	ReferenceKind      string `json:"reference_kind"`
	Reference          string `json:"normalized_reference"`
	SecondaryReference string `json:"secondary_reference,omitempty"`
}

func IdentityFromCanonicalNamespace(ns *NamespaceConfig, order NormalizedOrder) (Identity, error) {
	authorized, err := AuthorizedNamespaceFromConfig(ns)
	if err != nil {
		return Identity{}, err
	}
	return NewIdentityFromOrder(authorized, order)
}

// NewIdentity constructs a candidate key. The repository must check prior
// reference history before claiming it, particularly when using invoice fallback.
func NewIdentity(ns AuthorizedNamespace, transactionRef, invoiceRef string) (Identity, error) {
	if ns.ID == "" || ns.ScopeID == 0 || (ns.ScopeKind != "account" && ns.ScopeKind != "agent") {
		return Identity{}, ErrInvalidScope
	}
	kind, ref := "transaction_ref", transactionRef
	if transactionRef == "" {
		if !ns.InvoiceReferencesUnique {
			return Identity{}, ErrInvalidReference
		}
		kind, ref = "invoice_ref", invoiceRef
	} else if strings.TrimSpace(invoiceRef) != "" {
		if !utf8.ValidString(invoiceRef) || strings.TrimSpace(invoiceRef) != invoiceRef || strings.ContainsFunc(invoiceRef, unicode.IsControl) || len(norm.NFC.String(invoiceRef)) > 191 {
			return Identity{}, ErrInvalidReference
		}
	}
	if ref == "" || !utf8.ValidString(ref) || strings.TrimSpace(ref) != ref || strings.ContainsFunc(ref, unicode.IsControl) {
		return Identity{}, ErrInvalidReference
	}
	ref = norm.NFC.String(ref)
	if len(ref) > 191 {
		return Identity{}, ErrInvalidReference
	}
	identity := Identity{Version: 1, ScopeKind: ns.ScopeKind, ScopeID: ns.ScopeID, NamespaceID: ns.ID, ReferenceKind: kind, Reference: ref}
	if transactionRef != "" && strings.TrimSpace(invoiceRef) != "" {
		identity.SecondaryReference = norm.NFC.String(invoiceRef)
	}
	return identity, nil
}

func NewIdentityFromOrder(ns AuthorizedNamespace, order NormalizedOrder) (Identity, error) {
	transactionRef := order.Fields["source_transaction_ref"].Normalized
	invoiceRef := order.Fields["source_invoice_ref"].Normalized
	id, err := NewIdentity(ns, transactionRef, invoiceRef)
	if err != nil {
		return Identity{}, err
	}
	return id, nil
}

// ValidatePriorReferenceHistory blocks switching identity key type after an item
// has ever been registered under the same immutable transaction reference.
func ValidatePriorReferenceHistory(candidate Identity, prior *Identity) error {
	if prior == nil {
		return nil
	}
	if prior.Version != candidate.Version || prior.ScopeKind != candidate.ScopeKind || prior.ScopeID != candidate.ScopeID || prior.NamespaceID != candidate.NamespaceID {
		return ErrIdentityCollision
	}
	if prior.ReferenceKind == "transaction_ref" && candidate.ReferenceKind != "transaction_ref" {
		return ErrInvalidReference
	}
	if prior.ReferenceKind == "invoice_ref" && candidate.ReferenceKind == "transaction_ref" {
		return ErrInvalidReference
	}
	if prior.ReferenceKind == candidate.ReferenceKind && prior.Reference != candidate.Reference {
		return ErrInvalidReference
	}
	if prior.ReferenceKind == "invoice_ref" && candidate.ReferenceKind == "invoice_ref" && prior.Reference != candidate.Reference {
		return ErrInvalidReference
	}
	if prior.SecondaryReference != "" && candidate.SecondaryReference != "" && prior.SecondaryReference != candidate.SecondaryReference {
		return ErrInvalidReference
	}
	return nil
}

func IdentityForCapture(ns AuthorizedNamespace, order NormalizedOrder, prior *Identity) (Identity, error) {
	candidate, err := NewIdentityFromOrder(ns, order)
	if err != nil {
		return Identity{}, err
	}
	if err := ValidatePriorReferenceHistory(candidate, prior); err != nil {
		return Identity{}, err
	}
	return candidate, nil
}

func AuthorizedNamespaceFromConfig(config *NamespaceConfig) (AuthorizedNamespace, error) {
	if config == nil || config.Status != "active" || config.NamespaceID == "" || config.ConfigVersion == 0 || config.ScopeID == 0 || config.ReferencePolicy.TransactionRefUnique == false {
		return AuthorizedNamespace{}, ErrInvalidScope
	}
	return AuthorizedNamespace{ID: config.NamespaceID, ScopeKind: config.ScopeKind, ScopeID: config.ScopeID, InvoiceReferencesUnique: config.ReferencePolicy.InvoiceReferencesUnique && config.ReferencePolicy.InvoiceFallbackAllowed}, nil
}

// Digest uses the ordered fields of the versioned identity struct.
func (i Identity) Digest() [32]byte {
	// SecondaryReference is consistency evidence, not an identity-key component.
	encoded, _ := json.Marshal(struct {
		Version       uint16 `json:"identity_version"`
		ScopeKind     string `json:"account_scope_kind"`
		ScopeID       uint64 `json:"account_scope_id"`
		NamespaceID   string `json:"business_namespace_id"`
		ReferenceKind string `json:"reference_kind"`
		Reference     string `json:"normalized_reference"`
	}{i.Version, i.ScopeKind, i.ScopeID, i.NamespaceID, i.ReferenceKind, i.Reference})
	return sha256.Sum256(encoded)
}
