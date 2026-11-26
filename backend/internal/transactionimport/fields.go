package transactionimport

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const mappingVersion = "0.4-proposed-for-owner-review"

type FieldValue struct {
	Raw        string `json:"raw"`
	Display    string `json:"display"`
	Normalized string `json:"normalized,omitempty"`
}

type NormalizedOrder struct {
	Fields   map[string]FieldValue   `json:"fields"`
	Details  []map[string]FieldValue `json:"details"`
	Payments []map[string]FieldValue `json:"payments"`
}

type PreparedImportOrder struct {
	Identity                    Identity
	SourceSemanticFingerprint   [32]byte
	SourceNormalized            NormalizedOrder
	IdentityPayloadFingerprint  [32]byte
	CanonicalPayloadFingerprint [32]byte
	ImportItem                  ImportItem
}

func DecodeNormalizedOrder(encoded []byte) (NormalizedOrder, error) {
	var order NormalizedOrder
	if len(encoded) == 0 || json.Unmarshal(encoded, &order) != nil {
		return NormalizedOrder{}, ErrInvalidWorkbook
	}
	if order.Fields == nil || len(order.Details) == 0 {
		return NormalizedOrder{}, ErrInvalidWorkbook
	}
	return order, nil
}

func PrepareImportOrders(config *NamespaceConfig, orders []NormalizedOrder) ([]PreparedImportOrder, error) {
	if config == nil {
		return nil, ErrInvalidScope
	}
	prepared := make([]PreparedImportOrder, 0, len(orders))
	for _, order := range orders {
		identity, err := IdentityFromCanonicalNamespace(config, order)
		if err != nil {
			return nil, err
		}
		item := ImportItemsFromOrders([]NormalizedOrder{order}, config.ScopeKind, config.ScopeID)[0]
		identityPayload := identity
		identityPayload.SecondaryReference = ""
		identityDigest := identityPayload.Digest()
		prepared = append(prepared, PreparedImportOrder{Identity: identity, SourceSemanticFingerprint: SourceSemanticFingerprint(order), SourceNormalized: order, ImportItem: item, IdentityPayloadFingerprint: identityDigest})
	}
	return prepared, nil
}

func FingerprintOrder(order NormalizedOrder) ([32]byte, [32]byte, error) {
	semantic, canonical := sha256.New(), sha256.New()
	writeFingerprintMap(semantic, order.Fields, false)
	writeFingerprintMap(canonical, order.Fields, false)
	writeFingerprintFrame(semantic, "__collection_details_count", strconv.Itoa(len(order.Details)))
	writeFingerprintFrame(canonical, "__collection_details_count", strconv.Itoa(len(order.Details)))
	for _, line := range order.Details {
		writeFingerprintMap(semantic, line, false)
		writeFingerprintMap(canonical, line, false)
	}
	writeFingerprintFrame(semantic, "__collection_payments_count", strconv.Itoa(len(order.Payments)))
	writeFingerprintFrame(canonical, "__collection_payments_count", strconv.Itoa(len(order.Payments)))
	for _, payment := range order.Payments {
		writeFingerprintMap(semantic, payment, false)
		writeFingerprintMap(canonical, payment, false)
	}
	var semanticDigest, canonicalDigest [32]byte
	copy(semanticDigest[:], semantic.Sum(nil))
	copy(canonicalDigest[:], canonical.Sum(nil))
	return semanticDigest, canonicalDigest, nil
}

// SourceSemanticFingerprint includes every populated source field, including
// comparison-only columns, before any canonical entity resolution.
func SourceSemanticFingerprint(order NormalizedOrder) [32]byte {
	h := sha256.New()
	writeFingerprintMap(h, order.Fields, false)
	writeFingerprintFrame(h, "__collection_details_count", strconv.Itoa(len(order.Details)))
	for _, row := range order.Details {
		writeFingerprintMap(h, row, false)
	}
	writeFingerprintFrame(h, "__collection_payments_count", strconv.Itoa(len(order.Payments)))
	for _, row := range order.Payments {
		writeFingerprintMap(h, row, false)
	}
	var digest [32]byte
	copy(digest[:], h.Sum(nil))
	return digest
}

func writeFingerprintMap(h hash.Hash, values map[string]FieldValue, sourceOnly bool) {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		value := values[key].Normalized
		if sourceOnly && !isSemanticSourceField(key) {
			continue
		}
		writeFingerprintFrame(h, key, value)
	}
}

func writeFingerprintFrame(h hash.Hash, key, value string) {
	var frame [8]byte
	binary.BigEndian.PutUint32(frame[:4], uint32(len(key)))
	binary.BigEndian.PutUint32(frame[4:], uint32(len(value)))
	_, _ = h.Write(frame[:])
	_, _ = io.WriteString(h, key)
	_, _ = io.WriteString(h, value)
}

func isSemanticSourceField(field string) bool {
	return strings.HasPrefix(field, "source_") || field == "expected_sales_ref" || field == "expected_korsal_ref" || field == "evidence_ref"
}

var requiredFields = map[string]map[string]bool{
	"Pesanan":        {"source_transaction_ref": true, "source_transaction_date": true, "buyer_type": true, "buyer_reference": true, "payment_method": true, "shipping_method": true, "delivery_date": true, "recipient_name": true, "recipient_phone": true, "address_line": true, "province_id": true, "regency_id": true, "district_id": true, "village_id": true, "postal_code": true},
	"Detail Pesanan": {"source_transaction_ref": true, "source_item_ref": true, "sku": true, "quantity": true},
	"Pembayaran":     {"source_transaction_ref": true, "source_payment_ref": true, "event_type": true, "payment_method": true, "amount": true},
}

var dateFields = map[string]bool{"source_transaction_date": true, "delivery_date": true, "requested_delivery_date": true, "declared_event_date": true}
var amountFields = map[string]bool{"dp_amount": true, "source_unit_price": true, "source_line_total": true, "amount": true}
var optionalAmountFields = map[string]bool{"dp_amount": true, "source_unit_price": true, "source_line_total": true}
var integerFields = map[string]bool{"quantity": true, "province_id": true, "regency_id": true, "district_id": true, "village_id": true}
var referenceFields = map[string]bool{"source_transaction_ref": true, "source_invoice_ref": true, "source_item_ref": true, "source_payment_ref": true, "buyer_reference": true, "address_id": true, "sku": true, "expected_sales_ref": true, "expected_korsal_ref": true, "evidence_ref": true}
var textFields = map[string]bool{"buyer_type": true, "payment_method": true, "shipping_method": true, "recipient_name": true, "address_line": true, "source_order_notes": true, "source_order_status": true, "source_payment_status": true, "target_order_status": true, "target_payment_status": true, "target_shipment_status": true, "event_type": true, "source_event_status": true}
var allContractFields = func() map[string]bool {
	var contract struct {
		Fields []headerDefinition `json:"fields"`
	}
	if err := json.Unmarshal(approvedHeaders, &contract); err != nil {
		panic("embedded import field contract is invalid: " + err.Error())
	}
	fields := make(map[string]bool, len(contract.Fields))
	for _, field := range contract.Fields {
		fields[field.Field] = true
	}
	return fields
}()

// NormalizeWorkbook performs field-aware normalization using raw numeric values
// for Excel dates and display values for text-like identifiers.
func NormalizeWorkbook(workbook SourceWorkbook, mapping ColumnMapping) ([]NormalizedOrder, []FieldIssue) {
	if mapping.Version != mappingVersion || len(mapping.Fields) != len(importWorksheets)-1 {
		return nil, []FieldIssue{{Code: "mapping_version_invalid", Message: "Versi pemetaan tidak sesuai kontrak."}}
	}
	for _, sheet := range importWorksheets[1:] {
		sourceSheet := mapping.SourceSheets[sheet]
		if sourceSheet == "" {
			sourceSheet = sheet
		}
		if len(mapping.Fields[sheet]) == 0 || len(workbook.Sheets[sourceSheet]) == 0 {
			return nil, []FieldIssue{{Sheet: sheet, Code: "mapping_invalid", Message: "Worksheet atau pemetaan tidak tersedia."}}
		}
		for field, column := range mapping.Fields[sheet] {
			if !allContractFields[field] || column < 0 || column >= len(workbook.Sheets[sourceSheet][0]) {
				return nil, []FieldIssue{{Sheet: sheet, Field: field, Code: "mapping_invalid", Message: "Kolom pemetaan tidak valid."}}
			}
		}
	}
	linked, err := LinkSourceOrders(workbook, mapping)
	if err != nil {
		var relationErr *SourceRelationshipError
		if errors.As(err, &relationErr) {
			return nil, []FieldIssue{{Sheet: relationErr.Sheet, Row: relationErr.Row, Code: "relationships_invalid", Message: "Referensi relasi sumber tidak valid."}}
		}
		return nil, []FieldIssue{{Code: "relationships_invalid", Message: "Relasi sumber tidak valid."}}
	}
	orders := make([]NormalizedOrder, 0, len(linked))
	var issues []FieldIssue
	for _, order := range linked {
		current := NormalizedOrder{Fields: normalizeRow(workbook.Date1904, "Pesanan", order.Order, &issues), Details: []map[string]FieldValue{}, Payments: []map[string]FieldValue{}}
		for _, row := range order.Details {
			current.Details = append(current.Details, normalizeRow(workbook.Date1904, "Detail Pesanan", row, &issues))
		}
		for _, row := range order.Payments {
			current.Payments = append(current.Payments, normalizeRow(workbook.Date1904, "Pembayaran", row, &issues))
		}
		orders = append(orders, current)
	}
	return orders, issues
}

func ImportItemsFromOrders(orders []NormalizedOrder, scopeKind string, scopeID uint64) []ImportItem {
	items := make([]ImportItem, 0, len(orders))
	for _, order := range orders {
		item := ImportItem{SourceRef: order.Fields["source_transaction_ref"].Normalized, BuyerType: order.Fields["buyer_type"].Normalized, BuyerReference: order.Fields["buyer_reference"].Normalized, ScopeKind: scopeKind, PaymentMethod: order.Fields["payment_method"].Normalized, VoucherCode: order.Fields["voucher_code"].Normalized, ScopeID: scopeID}
		for _, line := range order.Details {
			quantity, _ := strconv.Atoi(line["quantity"].Normalized)
			item.Details = append(item.Details, ImportDetail{SourceItemRef: line["source_item_ref"].Normalized, SKU: line["sku"].Normalized, Quantity: quantity})
		}
		for _, event := range order.Payments {
			item.Payments = append(item.Payments, ImportPayment{SourcePaymentRef: event["source_payment_ref"].Normalized, EventType: event["event_type"].Normalized, PaymentMethod: event["payment_method"].Normalized, Amount: event["amount"].Normalized, DeclaredEventDate: event["declared_event_date"].Normalized, EvidenceRef: event["evidence_ref"].Normalized, SourceEventStatus: event["source_event_status"].Normalized})
		}
		items = append(items, item)
	}
	return items
}

func FingerprintCanonicalResolvedOrder(order NormalizedOrder, resolvedBuyer CanonicalBuyer, resolvedLines []CanonicalCatalogLine, resolvedPaymentMethodCode string) ([32]byte, error) {
	if resolvedBuyer.ID <= 0 || len(resolvedLines) != len(order.Details) || resolvedPaymentMethodCode == "" || (resolvedBuyer.Role != "konsumen" && resolvedBuyer.Role != "crm") {
		return [32]byte{}, ErrCanonicalValidationUnavailable
	}
	lines := make([]map[string]FieldValue, len(order.Details))
	for i, sourceLine := range order.Details {
		if resolvedLines[i].ProductID <= 0 || !resolvedLines[i].Active {
			return [32]byte{}, ErrCanonicalValidationUnavailable
		}
		line := map[string]FieldValue{"product_id": {Normalized: strconv.FormatInt(resolvedLines[i].ProductID, 10)}, "quantity": sourceLine["quantity"]}
		if resolvedLines[i].VariationID != nil {
			line["product_variation_id"] = FieldValue{Normalized: strconv.FormatInt(*resolvedLines[i].VariationID, 10)}
		}
		lines[i] = line
	}
	canonicalBuyerType := "consumer"
	if resolvedBuyer.Role == "crm" {
		canonicalBuyerType = "crm"
	}
	canonical := NormalizedOrder{Fields: map[string]FieldValue{"buyer_type": {Normalized: canonicalBuyerType}, "canonical_buyer_id": {Normalized: strconv.FormatInt(resolvedBuyer.ID, 10)}, "payment_method": {Normalized: resolvedPaymentMethodCode}, "voucher_code": order.Fields["voucher_code"], "shipping_method": order.Fields["shipping_method"], "delivery_date": order.Fields["delivery_date"], "address_id": order.Fields["address_id"], "recipient_name": order.Fields["recipient_name"], "recipient_phone": order.Fields["recipient_phone"], "address_line": order.Fields["address_line"], "province_id": order.Fields["province_id"], "regency_id": order.Fields["regency_id"], "district_id": order.Fields["district_id"], "village_id": order.Fields["village_id"], "postal_code": order.Fields["postal_code"], "latitude": order.Fields["latitude"], "longitude": order.Fields["longitude"], "dp_amount": order.Fields["dp_amount"]}, Details: lines}
	if resolvedBuyer.AgentID != nil {
		canonical.Fields["canonical_agent_id"] = FieldValue{Normalized: strconv.FormatInt(*resolvedBuyer.AgentID, 10)}
	}
	if resolvedBuyer.SalesID != nil {
		canonical.Fields["canonical_sales_id"] = FieldValue{Normalized: strconv.FormatInt(*resolvedBuyer.SalesID, 10)}
	}
	if resolvedBuyer.KorsalID != nil {
		canonical.Fields["canonical_korsal_id"] = FieldValue{Normalized: strconv.FormatInt(*resolvedBuyer.KorsalID, 10)}
	}
	if resolvedBuyer.OwnerUserID > 0 {
		canonical.Fields["crm_owner_user_id"] = FieldValue{Normalized: strconv.FormatInt(resolvedBuyer.OwnerUserID, 10)}
	}
	_, digest, _ := FingerprintOrder(canonical)
	return digest, nil
}

func FingerprintCanonicalOrderAndPaymentHandoff(order NormalizedOrder, resolved CanonicalValidationResult) ([32]byte, []byte, error) {
	orderDigest, err := FingerprintCanonicalResolvedOrder(order, resolved.Buyer, resolved.Lines, resolved.ResolvedPaymentMethodCode)
	if err != nil {
		return [32]byte{}, nil, err
	}
	handoff, err := json.Marshal(resolved.CanonicalPaymentDeclarations)
	if err != nil {
		return [32]byte{}, nil, ErrCanonicalValidationUnavailable
	}
	return orderDigest, handoff, nil
}

func normalizeRow(date1904 bool, sheet string, row SourceRow, issues *[]FieldIssue) map[string]FieldValue {
	out := make(map[string]FieldValue, len(row.Fields))
	for field, cell := range row.Fields {
		value := FieldValue{Raw: cell.Raw, Display: cell.Display}
		if field == "buyer_type" {
			value.Normalized = NormalizeBuyerType(cell.Display)
			out[field] = value
			if value.Normalized == "unsupported" {
				addFieldIssue(issues, sheet, row.Number, field, "buyer_type_unsupported")
			}
			continue
		}
		if field == "event_type" {
			value.Normalized = NormalizeEventType(cell.Display)
			out[field] = value
			continue
		}
		if field == "target_order_status" || field == "target_payment_status" || field == "target_shipment_status" {
			value.Normalized = NormalizeTargetState(field, cell.Display)
			out[field] = value
			if value.Normalized == "unsupported" {
				addFieldIssue(issues, sheet, row.Number, field, "target_state_unreachable")
			}
			continue
		}
		if !utf8.ValidString(cell.Raw) || !utf8.ValidString(cell.Display) {
			addFieldIssue(issues, sheet, row.Number, field, "invalid_encoding")
		}
		if field == "buyer_reference" || field == "sku" || field == "address_id" || field == "province_id" || field == "regency_id" || field == "district_id" || field == "village_id" {
			if cell.Raw != "" && cell.Display != "" && cell.Raw != cell.Display {
				addFieldIssue(issues, sheet, row.Number, field, "numeric_text_identifier")
			}
		}
		if strings.ContainsFunc(cell.Display, unicode.IsControl) || strings.ContainsFunc(cell.Raw, unicode.IsControl) {
			addFieldIssue(issues, sheet, row.Number, field, "control_character")
		}
		switch {
		case dateFields[field]:
			var err error
			if field == "source_transaction_date" || field == "declared_event_date" {
				value.Normalized, err = NormalizeDate(cell.Raw, date1904)
				if err == nil && value.Normalized == "" && strings.TrimSpace(cell.Display) != "" {
					value.Normalized, err = NormalizeDate(cell.Display, date1904)
				}
			} else {
				value.Normalized, err = NormalizeDateOnly(cell.Raw, date1904)
				if err == nil && value.Normalized == "" && strings.TrimSpace(cell.Display) != "" {
					value.Normalized, err = NormalizeDateOnly(cell.Display, date1904)
				}
			}
			if err != nil {
				addFieldIssue(issues, sheet, row.Number, field, "invalid_date")
			}
		case amountFields[field]:
			var err error
			if strings.TrimSpace(cell.Raw) == "" && strings.TrimSpace(cell.Display) == "" && optionalAmountFields[field] {
				value.Normalized = ""
				break
			}
			value.Normalized, err = NormalizeAmount(cell.Raw)
			if err == nil && value.Normalized == "" && strings.TrimSpace(cell.Display) != "" {
				value.Normalized, err = NormalizeAmount(cell.Display)
			}
			if err != nil {
				addFieldIssue(issues, sheet, row.Number, field, "invalid_amount")
			}
		case integerFields[field]:
			var err error
			raw := cell.Display
			if field != "quantity" {
				raw = cell.Raw
			}
			if field == "quantity" && cell.Raw != "" && cell.Raw != cell.Display {
				addFieldIssue(issues, sheet, row.Number, field, "numeric_text_identifier")
			}
			if raw == "" {
				raw = cell.Display
			}
			value.Normalized, err = NormalizeInteger(raw)
			if err != nil {
				addFieldIssue(issues, sheet, row.Number, field, "invalid_integer")
			}
			if field == "quantity" && err == nil {
				if n, e := strconv.ParseUint(value.Normalized, 10, 32); e != nil || n == 0 {
					addFieldIssue(issues, sheet, row.Number, field, "invalid_quantity")
				}
			}
		case referenceFields[field]:
			var err error
			raw := cell.Display
			if strings.TrimSpace(raw) == "" && !requiredFields[sheet][field] {
				value.Normalized = ""
				break
			}
			if cell.Raw != "" && cell.Raw != cell.Display {
				err = ErrInvalidReference
			} else {
				value.Normalized, err = NormalizeReference(raw)
			}
			if err != nil {
				addFieldIssue(issues, sheet, row.Number, field, "invalid_reference")
			}
		case textFields[field]:
			value.Normalized = strings.TrimSpace(cell.Display)
			if value.Normalized == "" && cell.Raw != "" {
				value.Normalized = strings.TrimSpace(cell.Raw)
			}
			if value.Normalized == "" && requiredFields[sheet][field] {
				addFieldIssue(issues, sheet, row.Number, field, "required")
			}
		default:
			if !allContractFields[field] {
				addFieldIssue(issues, sheet, row.Number, field, "unsupported_field")
			} else {
				value.Normalized = strings.TrimSpace(cell.Display)
				if field == "latitude" || field == "longitude" {
					var normalized string
					var err error
					normalized, err = NormalizeCoordinate(value.Normalized, field == "latitude")
					if err != nil {
						addFieldIssue(issues, sheet, row.Number, field, "invalid_coordinate")
					} else {
						value.Normalized = normalized
					}
				}
			}
		}
		if requiredFields[sheet][field] && strings.TrimSpace(value.Normalized) == "" {
			addFieldIssue(issues, sheet, row.Number, field, "required")
		}
		out[field] = value
	}
	for field := range requiredFields[sheet] {
		if _, present := out[field]; !present {
			addFieldIssue(issues, sheet, row.Number, field, "required")
		}
	}
	return out
}

func addFieldIssue(issues *[]FieldIssue, sheet string, row int, field, code string) {
	*issues = append(*issues, FieldIssue{Sheet: sheet, Row: row, Field: field, Code: code, Message: fmt.Sprintf("Nilai %s tidak valid atau wajib diisi.", field)})
}
