package transactionimport

import (
	"fmt"
	"sort"
	"strings"
)

type SourceRelationshipError struct {
	Sheet  string
	Row    int
	Reason string
}

func (e *SourceRelationshipError) Error() string {
	return fmt.Sprintf("%v: %s row %d: %s", ErrInvalidWorkbook, e.Sheet, e.Row, e.Reason)
}

func (e *SourceRelationshipError) Unwrap() error { return ErrInvalidWorkbook }

// SourceRow retains the worksheet row number for validation issues.
type SourceRow struct {
	Number int
	Fields map[string]SourceCell
}

type SourceOrder struct {
	Order    SourceRow
	Details  []SourceRow
	Payments []SourceRow
}

// LinkSourceOrders checks the template's parent-child constraints without
// resolving business entities or writing any domain records.
func LinkSourceOrders(source SourceWorkbook, mapping ColumnMapping) ([]SourceOrder, error) {
	orders := []SourceOrder{}
	parents := map[string]int{}
	orderRefs := map[int]string{}
	for _, sheet := range importWorksheets[1:] {
		columns := mapping.Fields[sheet]
		sourceSheet := mapping.SourceSheets[sheet]
		if sourceSheet == "" {
			sourceSheet = sheet
		}
		rows := source.Sheets[sourceSheet]
		if len(columns) == 0 || len(rows) == 0 {
			return nil, fmt.Errorf("%w: missing mapped worksheet %s", ErrInvalidWorkbook, sheet)
		}
		childRefs := map[int]map[string]bool{}
		for index, cells := range rows[1:] {
			row := SourceRow{Number: index + 2, Fields: make(map[string]SourceCell)}
			nonempty := false
			for _, cell := range cells {
				if cell.Raw != "" || cell.Display != "" {
					nonempty = true
					break
				}
			}
			if !nonempty {
				continue
			}
			for field, col := range columns {
				if col >= 0 && col < len(cells) {
					row.Fields[field] = cells[col]
				}
			}
			ref, refErr := NormalizeReference(row.Fields["source_transaction_ref"].Display)
			if refErr != nil {
				return nil, relationshipError(sheet, row.Number, "missing order reference")
			}
			parent, exists := parents[ref]
			if sheet == "Pesanan" {
				if exists {
					return nil, relationshipError(sheet, row.Number, "duplicate order reference")
				}
				parents[ref] = len(orders)
				orderRefs[len(orders)] = ref
				orders = append(orders, SourceOrder{Order: row})
				continue
			}
			if !exists {
				return nil, relationshipError(sheet, row.Number, "unknown parent order")
			}
			key := "source_item_ref"
			if sheet == "Pembayaran" {
				key = "source_payment_ref"
			}
			childValue, childErr := NormalizeReference(row.Fields[key].Display)
			if childErr != nil {
				return nil, relationshipError(sheet, row.Number, "missing child reference")
			}
			child := orderRefs[parent] + "\x00" + childValue
			if childRefs[parent] == nil {
				childRefs[parent] = map[string]bool{}
			}
			if childRefs[parent][child] {
				return nil, relationshipError(sheet, row.Number, "duplicate child reference")
			}
			childRefs[parent][child] = true
			if sheet == "Pembayaran" {
				orders[parent].Payments = append(orders[parent].Payments, row)
			} else {
				orders[parent].Details = append(orders[parent].Details, row)
			}
		}
	}
	for _, order := range orders {
		if len(order.Details) == 0 {
			return nil, relationshipError("Pesanan", order.Order.Number, "missing order detail")
		}
	}
	// Canonical child ordering stabilizes normalization and payload fingerprints
	// without losing the source worksheet row number.
	for i := range orders {
		sort.SliceStable(orders[i].Details, func(a, b int) bool {
			return strings.Compare(orders[i].Details[a].Fields["source_item_ref"].Display, orders[i].Details[b].Fields["source_item_ref"].Display) < 0
		})
		sort.SliceStable(orders[i].Payments, func(a, b int) bool {
			return strings.Compare(orders[i].Payments[a].Fields["source_payment_ref"].Display, orders[i].Payments[b].Fields["source_payment_ref"].Display) < 0
		})
	}
	return orders, nil
}

func relationshipError(sheet string, row int, reason string) error {
	return &SourceRelationshipError{Sheet: sheet, Row: row, Reason: reason}
}
