package transactionimport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLinkSourceOrdersChildReferencesScopedToParent(t *testing.T) {
	workbook := SourceWorkbook{Sheets: map[string][][]SourceCell{
		"Pesanan":        {{}, {{Display: "ORDER-A"}}, {{Display: "ORDER-B"}}},
		"Detail Pesanan": {{}, {{Display: "ORDER-A"}, {Display: "LINE-1"}}, {{Display: "ORDER-B"}, {Display: "LINE-1"}}},
		"Pembayaran":     {{}, {{Display: "ORDER-A"}, {Display: "PAY-1"}}, {{Display: "ORDER-B"}, {Display: "PAY-1"}}},
	}}
	mapping := ColumnMapping{Fields: map[string]map[string]int{
		"Pesanan":        {"source_transaction_ref": 0},
		"Detail Pesanan": {"source_transaction_ref": 0, "source_item_ref": 1},
		"Pembayaran":     {"source_transaction_ref": 0, "source_payment_ref": 1},
	}}
	orders, err := LinkSourceOrders(workbook, mapping)
	if err != nil || len(orders) != 2 || len(orders[0].Details) != 1 || len(orders[1].Payments) != 1 {
		t.Fatalf("links=%+v err=%v", orders, err)
	}
}

func TestLinkSourceOrdersReportsWorksheetAndRowForEveryRelationshipFailure(t *testing.T) {
	tests := []struct {
		name string
		book SourceWorkbook
		sheet string
		row int
	}{
		{
			name: "duplicate parent reference",
			book: relationFixture([][]string{{"ORDER-A"}, {"ORDER-A"}}, nil, nil),
			sheet: "Pesanan", row: 3,
		},
		{
			name: "orphan detail parent",
			book: relationFixture([][]string{{"ORDER-A"}}, [][]string{{"MISSING", "ITEM-1"}}, nil),
			sheet: "Detail Pesanan", row: 2,
		},
		{
			name: "missing detail reference",
			book: relationFixture([][]string{{"ORDER-A"}}, [][]string{{"ORDER-A", ""}}, nil),
			sheet: "Detail Pesanan", row: 2,
		},
		{
			name: "duplicate child reference",
			book: relationFixture([][]string{{"ORDER-A"}}, [][]string{{"ORDER-A", "ITEM-1"}, {"ORDER-A", "ITEM-1"}}, nil),
			sheet: "Detail Pesanan", row: 3,
		},
		{
			name: "orphan payment parent",
			book: relationFixture([][]string{{"ORDER-A"}}, [][]string{{"ORDER-A", "ITEM-1"}}, [][]string{{"MISSING", "PAY-1"}}),
			sheet: "Pembayaran", row: 2,
		},
		{
			name: "missing payment reference",
			book: relationFixture([][]string{{"ORDER-A"}}, [][]string{{"ORDER-A", "ITEM-1"}}, [][]string{{"ORDER-A", ""}}),
			sheet: "Pembayaran", row: 2,
		},
		{
			name: "duplicate payment reference",
			book: relationFixture([][]string{{"ORDER-A"}}, [][]string{{"ORDER-A", "ITEM-1"}}, [][]string{{"ORDER-A", "PAY-1"}, {"ORDER-A", "PAY-1"}}),
			sheet: "Pembayaran", row: 3,
		},
		{
			name: "missing order detail",
			book: relationFixture([][]string{{"ORDER-A"}}, nil, nil),
			sheet: "Pesanan", row: 2,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LinkSourceOrders(tc.book, relationMapping())
			var relationshipErr *SourceRelationshipError
			if !errors.As(err, &relationshipErr) || !errors.Is(err, ErrInvalidWorkbook) {
				t.Fatalf("error=%v, want typed invalid-workbook relationship error", err)
			}
			if relationshipErr.Sheet != tc.sheet || relationshipErr.Row != tc.row {
				t.Fatalf("location=%s row %d, want %s row %d", relationshipErr.Sheet, relationshipErr.Row, tc.sheet, tc.row)
			}
		})
	}
}

func TestStructuralValidationPreservesRelationshipIssueLocation(t *testing.T) {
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
	workbook.Sheets["Detail Pesanan"][1][0].Display = "UNKNOWN-PARENT"
	result, err := NewValidationService(nil).ValidateStructural(context.Background(), workbook, mapping)
	if err != nil || result.State != "needs_resolution" || result.IssueCounts.Error != 1 || len(result.Issues) != 1 {
		t.Fatalf("structural result=%+v err=%v", result, err)
	}
	issue := result.Issues[0]
	if issue.Sheet != "Detail Pesanan" || issue.Row != 2 || issue.Code != "validation_failed" {
		t.Fatalf("structural relationship issue lost source location: %+v", issue)
	}
	_, fieldIssues := NormalizeWorkbook(workbook, mapping)
	if len(fieldIssues) != 1 || fieldIssues[0].Sheet != "Detail Pesanan" || fieldIssues[0].Row != 2 || fieldIssues[0].Code != "relationships_invalid" {
		t.Fatalf("normalization relationship issue lost source location: %+v", fieldIssues)
	}
}

func relationMapping() ColumnMapping {
	return ColumnMapping{Fields: map[string]map[string]int{
		"Pesanan": {"source_transaction_ref": 0},
		"Detail Pesanan": {"source_transaction_ref": 0, "source_item_ref": 1},
		"Pembayaran": {"source_transaction_ref": 0, "source_payment_ref": 1},
	}}
}

func relationFixture(orders, details, payments [][]string) SourceWorkbook {
	return SourceWorkbook{Sheets: map[string][][]SourceCell{
		"Pesanan":        relationRows(orders),
		"Detail Pesanan": relationRows(details),
		"Pembayaran":     relationRows(payments),
	}}
}

func relationRows(rows [][]string) [][]SourceCell {
	result := [][]SourceCell{{SourceCell{Display: "ref"}, SourceCell{Display: "child_ref"}}}
	for _, row := range rows {
		cells := make([]SourceCell, len(row))
		for i, value := range row {
			cells[i] = SourceCell{Display: value}
		}
		result = append(result, cells)
	}
	return result
}
