package transactionimport

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

//go:embed approved_headers.json
var approvedHeaders []byte

type headerDefinition struct {
	Sheet       string `json:"worksheet_display_name"`
	Display     string `json:"display_header"`
	Field       string `json:"canonical_field"`
	Alias       string `json:"existing_technical_header_alias"`
	Required    *bool  `json:"required"`
	Description string `json:"description"`
}

type ColumnMapping struct {
	Version string
	// Fields maps each canonical field to its zero-based source column.
	Fields map[string]map[string]int
	// SourceSheets maps each canonical worksheet role to its source title.
	SourceSheets map[string]string
}

// MappingEntry is the approved, explicit source-column to canonical-field decision.
// The original workbook stays immutable; manual mappings are versioned events.
type MappingEntry struct {
	SourceSheet     string `json:"source_sheet"`
	SourceSheetRole string `json:"source_sheet_role,omitempty"`
	SourceHeader    string `json:"source_header"`
	CanonicalField  string `json:"canonical_field"`
	AcceptedAlias   bool   `json:"accepted_alias"`
}

func ContractVersion() string {
	var contract struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(approvedHeaders, &contract)
	return contract.Version
}

func WorksheetNames() []string { return append([]string(nil), importWorksheets[:]...) }

func ContractFields() []map[string]any {
	var contract struct {
		Fields []headerDefinition `json:"fields"`
	}
	_ = json.Unmarshal(approvedHeaders, &contract)
	fields := make([]map[string]any, 0, len(contract.Fields))
	for _, field := range contract.Fields {
		fields = append(fields, map[string]any{"worksheet_display_name": field.Sheet, "display_header": field.Display, "canonical_field": field.Field, "existing_technical_header_alias": field.Alias, "required": field.Required != nil && *field.Required, "description": field.Description})
	}
	return fields
}

// ResolveHeaders recognizes approved display names and technical aliases.
// Ambiguous headers never select a column implicitly.
func ResolveHeaders(source SourceWorkbook) (ColumnMapping, error) {
	var contract struct {
		Version string             `json:"version"`
		Fields  []headerDefinition `json:"fields"`
	}
	if err := json.Unmarshal(approvedHeaders, &contract); err != nil {
		return ColumnMapping{}, err
	}
	result := ColumnMapping{Version: contract.Version, Fields: make(map[string]map[string]int), SourceSheets: make(map[string]string)}
	for _, sheet := range importWorksheets[1:] {
		var rows [][]SourceCell
		sourceSheet := ""
		for title, candidate := range source.Sheets {
			if canonicalSheetName(title) != sheet {
				continue
			}
			if sourceSheet != "" {
				return ColumnMapping{}, fmt.Errorf("%w: ambiguous worksheet role %s", ErrInvalidWorkbook, sheet)
			}
			sourceSheet, rows = title, candidate
		}
		// Canonical and approved legacy display names share the same field map;
		// ambiguity is rejected rather than selecting a worksheet implicitly.
		exists := sourceSheet != ""
		if !exists || len(rows) == 0 {
			return ColumnMapping{}, fmt.Errorf("%w: missing header on %s", ErrInvalidWorkbook, sheet)
		}
		aliases := map[string]string{}
		expected := 0
		for _, field := range contract.Fields {
			if field.Sheet != sheet {
				continue
			}
			expected++
			for _, name := range []string{field.Display, field.Alias} {
				if name != "" {
					aliases[normalizeHeader(name)] = field.Field
				}
			}
		}
		mapping := map[string]int{}
		for col, cell := range rows[0] {
			header := normalizeHeader(cell.Display)
			if header == "" {
				continue
			}
			field, ok := aliases[header]
			if !ok {
				return ColumnMapping{}, fmt.Errorf("%w: unrecognized header on %s column %d", ErrInvalidWorkbook, sheet, col+1)
			}
			if _, duplicate := mapping[field]; duplicate {
				return ColumnMapping{}, fmt.Errorf("%w: duplicate mapping on %s column %d", ErrInvalidWorkbook, sheet, col+1)
			}
			mapping[field] = col
		}
		if len(mapping) != expected {
			return ColumnMapping{}, fmt.Errorf("%w: incomplete headers on %s", ErrInvalidWorkbook, sheet)
		}
		result.Fields[sheet] = mapping
		result.SourceSheets[sheet] = sourceSheet
	}
	return result, nil
}

// ResolveManualHeaderEntries returns safe exact-match suggestions for the
// interactive mapping studio, including when source worksheet titles differ.
func ResolveManualHeaderEntries(source SourceWorkbook) []MappingEntry {
	var contract struct {
		Fields []headerDefinition `json:"fields"`
	}
	if json.Unmarshal(approvedHeaders, &contract) != nil {
		return nil
	}
	entries := make([]MappingEntry, 0, len(contract.Fields))
	for _, canonicalRole := range importWorksheets[1:] {
		var sourceSheet string
		for title := range source.Sheets {
			if canonicalSheetName(title) == canonicalRole {
				sourceSheet = title
				break
			}
		}
		if sourceSheet == "" {
			continue
		}
		rows := source.Sheets[sourceSheet]
		aliases := map[string]headerDefinition{}
		for _, definition := range contract.Fields {
			if definition.Sheet != canonicalRole {
				continue
			}
			for _, name := range []string{definition.Display, definition.Alias} {
				if name != "" {
					aliases[normalizeHeader(name)] = definition
				}
			}
		}
		for _, cell := range rows[0] {
			if definition, found := aliases[normalizeHeader(cell.Display)]; found {
				entries = append(entries, MappingEntry{SourceSheet: sourceSheet, SourceSheetRole: canonicalRole, SourceHeader: cell.Display, CanonicalField: definition.Field})
			}
		}
	}
	return entries
}

func canonicalGoogleRole(title string) string {
	switch strings.ToLower(strings.TrimSpace(title)) {
	case "pesanan", "orders", "order":
		return "Pesanan"
	case "detail pesanan", "items", "order items":
		return "Detail Pesanan"
	case "pembayaran", "paymentevents", "payments":
		return "Pembayaran"
	default:
		return ""
	}
}

func canonicalSheetName(title string) string {
	if title == "Pesanan" || title == "Detail Pesanan" || title == "Pembayaran" {
		return title
	}
	return canonicalGoogleRole(title)
}

func BuildManualMapping(source SourceWorkbook, entries []MappingEntry) (ColumnMapping, []FieldIssue) {
	var contract struct {
		Version string             `json:"version"`
		Fields  []headerDefinition `json:"fields"`
	}
	if json.Unmarshal(approvedHeaders, &contract) != nil || len(entries) == 0 || len(entries) > len(contract.Fields) {
		return ColumnMapping{}, []FieldIssue{{Code: "mapping_invalid", Message: "Pemetaan kolom tidak valid."}}
	}
	definitions := make(map[string]headerDefinition, len(contract.Fields))
	for _, definition := range contract.Fields {
		definitions[definition.Sheet+"\x00"+definition.Field] = definition
	}
	result := ColumnMapping{Version: contract.Version, Fields: make(map[string]map[string]int), SourceSheets: make(map[string]string)}
	usedFields, usedColumns := map[string]bool{}, map[string]bool{}
	for _, sheet := range importWorksheets[1:] {
		result.Fields[sheet] = map[string]int{}
	}
	roles := map[string]string{}
	for _, entry := range entries {
		sheet, header, field := strings.TrimSpace(entry.SourceSheet), normalizeHeader(entry.SourceHeader), strings.TrimSpace(entry.CanonicalField)
		role := strings.TrimSpace(entry.SourceSheetRole)
		definition, ok := definitionForField(definitions, role, field)
		if !ok || header == "" || sheet == "" || role == "" {
			return ColumnMapping{}, []FieldIssue{{Sheet: sheet, Field: field, Code: "mapping_invalid", Message: "Worksheet, header, atau field kanonis tidak dikenal."}}
		}
		rows, exists := source.Sheets[sheet]
		if !exists || len(rows) == 0 {
			return ColumnMapping{}, []FieldIssue{{Sheet: sheet, Code: "worksheet_missing", Message: "Worksheet sumber tidak ditemukan."}}
		}
		if current := result.SourceSheets[definition.Sheet]; current != "" && current != sheet {
			return ColumnMapping{}, []FieldIssue{{Sheet: sheet, Field: field, Code: "mapping_sheet_conflict", Message: "Field dari satu worksheet kanonis harus berasal dari worksheet sumber yang sama."}}
		}
		if current := roles[definition.Sheet]; current != "" && current != role {
			return ColumnMapping{}, []FieldIssue{{Sheet: sheet, Field: field, Code: "mapping_role_conflict", Message: "Role worksheet tidak konsisten untuk field kanonis."}}
		}
		if canonical, ok := source.Sheets[definition.Sheet]; ok && len(canonical) > 0 && sheet != definition.Sheet {
			// A title that is already a canonical role is authoritative; never let
			// an unrelated source sheet shadow it.
			return ColumnMapping{}, []FieldIssue{{Sheet: sheet, Field: field, Code: "mapping_role_conflict", Message: "Worksheet sumber ambigu terhadap nama worksheet kanonis."}}
		}
		result.SourceSheets[definition.Sheet] = sheet
		roles[definition.Sheet] = role
		column := -1
		for index, cell := range rows[0] {
			if normalizeHeader(cell.Display) == header {
				if column != -1 {
					return ColumnMapping{}, []FieldIssue{{Sheet: sheet, Field: field, Code: "mapping_ambiguous", Message: "Header sumber berulang; pemetaan tidak dapat dipastikan."}}
				}
				column = index
			}
		}
		if column < 0 || usedFields[definition.Sheet+"\x00"+field] || usedColumns[sheet+"\x00"+strconv.Itoa(column)] {
			return ColumnMapping{}, []FieldIssue{{Sheet: sheet, Field: field, Code: "mapping_duplicate_or_missing", Message: "Kolom sumber hilang atau dipetakan lebih dari sekali."}}
		}
		isApprovedName := header == normalizeHeader(definition.Display) || header == normalizeHeader(definition.Alias) && definition.Alias != ""
		if !isApprovedName && !entry.AcceptedAlias {
			return ColumnMapping{}, []FieldIssue{{Sheet: sheet, Field: field, Column: column + 1, Code: "mapping_alias_not_accepted", Message: "Konfirmasi eksplisit diperlukan untuk alias sumber."}}
		}
		usedFields[definition.Sheet+"\x00"+field] = true
		usedColumns[sheet+"\x00"+strconv.Itoa(column)] = true
		result.Fields[definition.Sheet][field] = column
	}
	var issues []FieldIssue
	for _, definition := range contract.Fields {
		if definition.Required != nil && *definition.Required && !usedFields[definition.Sheet+"\x00"+definition.Field] {
			issues = append(issues, FieldIssue{Sheet: definition.Sheet, Field: definition.Field, Code: "mapping_required", Message: "Field wajib belum dipetakan."})
		}
	}
	if len(issues) > 0 {
		return ColumnMapping{}, issues
	}
	return result, nil
}

func definitionForField(definitions map[string]headerDefinition, sourceSheet, field string) (headerDefinition, bool) {
	for _, definition := range definitions {
		if definition.Sheet == sourceSheet && definition.Field == field {
			return definition, true
		}
	}
	return headerDefinition{}, false
}

func ValidateColumnMapping(source SourceWorkbook, mapping ColumnMapping) (ColumnMapping, []FieldIssue) {
	if mapping.Version != ContractVersion() || len(mapping.Fields) != len(importWorksheets)-1 {
		return ColumnMapping{}, []FieldIssue{{Code: "mapping_version_invalid", Message: "Versi pemetaan tidak sesuai kontrak."}}
	}
	entries := make([]MappingEntry, 0)
	for _, sheet := range importWorksheets[1:] {
		sourceSheet := mapping.SourceSheets[sheet]
		if sourceSheet == "" {
			sourceSheet = sheet
		}
		rows, ok := source.Sheets[sourceSheet]
		if !ok || len(rows) == 0 {
			return ColumnMapping{}, []FieldIssue{{Sheet: sourceSheet, Code: "worksheet_missing", Message: "Worksheet wajib tidak ditemukan."}}
		}
		for field, column := range mapping.Fields[sheet] {
			if column < 0 || column >= len(rows[0]) {
				return ColumnMapping{}, []FieldIssue{{Sheet: sheet, Field: field, Code: "mapping_invalid", Message: "Indeks kolom pemetaan tidak valid."}}
			}
			entries = append(entries, MappingEntry{SourceSheet: sourceSheet, SourceSheetRole: sheet, SourceHeader: rows[0][column].Display, CanonicalField: field, AcceptedAlias: true})
		}
	}
	return BuildManualMapping(source, entries)
}

func MappingEntriesFromColumns(source SourceWorkbook, mapping ColumnMapping) ([]MappingEntry, error) {
	validated, issues := ValidateColumnMapping(source, mapping)
	if len(issues) > 0 {
		return nil, ErrStructuralInvalid
	}
	var contract struct {
		Fields []headerDefinition `json:"fields"`
	}
	if json.Unmarshal(approvedHeaders, &contract) != nil {
		return nil, ErrStructuralInvalid
	}
	entries := make([]MappingEntry, 0)
	for _, definition := range contract.Fields {
		column, ok := validated.Fields[definition.Sheet][definition.Field]
		if !ok {
			continue
		}
		sourceSheet := validated.SourceSheets[definition.Sheet]
		if sourceSheet == "" {
			sourceSheet = definition.Sheet
		}
		entries = append(entries, MappingEntry{SourceSheet: sourceSheet, SourceSheetRole: definition.Sheet, SourceHeader: source.Sheets[sourceSheet][0][column].Display, CanonicalField: definition.Field, AcceptedAlias: true})
	}
	return entries, nil
}

func normalizeHeader(s string) string {
	return norm.NFC.String(strings.TrimSpace(s))
}
