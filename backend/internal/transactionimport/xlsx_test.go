package transactionimport

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestReadApprovedWorkbooks(t *testing.T) {
	root := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template")
	for _, name := range []string{"PrimeClassy-Import-Template.xlsx", "PrimeClassy-Import-Template-Example.xlsx"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(root, name))
			if err != nil {
				t.Fatal(err)
			}
			workbook, err := ReadXLSX(data)
			if err != nil {
				t.Fatalf("ReadXLSX: %#v", err)
			}
			if workbook.CapturedAt.IsZero() || workbook.CapturedAt.Location() != time.UTC {
				t.Fatalf("capture timestamp missing or not UTC: %v", workbook.CapturedAt)
			}
			mapping, err := ResolveHeaders(workbook)
			if err != nil {
				t.Fatal(err)
			}
			if len(mapping.Fields["Pesanan"]) != 29 {
				t.Fatal("unexpected order mapping")
			}
			validation := NewValidationService(nil)
			result, err := validation.ValidateStructural(context.Background(), workbook, mapping)
			if err != nil || result.State != "parsed" || len(result.Issues) != 0 {
				t.Fatalf("structural result: %+v, %v", result, err)
			}
			if _, err := validation.ValidateDomain(context.Background(), nil); !errors.Is(err, ErrCanonicalValidationUnavailable) {
				t.Fatalf("unwired domain validation must refuse: %v", err)
			}

			orders, err := LinkSourceOrders(workbook, mapping)
			if err != nil {
				t.Fatal(err)
			}
			if name == "PrimeClassy-Import-Template-Example.xlsx" && len(orders) != 8 {
				t.Fatalf("example: got %d orders", len(orders))
			}
			if name == "PrimeClassy-Import-Template.xlsx" && len(orders) != 0 {
				t.Fatal("blank workbook produced orders")
			}
			if normalized, issues := NormalizeWorkbook(workbook, mapping); len(issues) != 0 || len(normalized) != len(orders) {
				t.Fatalf("normalized fixture: orders=%d issues=%+v", len(normalized), issues)
			}

			for sheet, count := range map[string]int{"Pesanan": 29, "Detail Pesanan": 7, "Pembayaran": 8} {
				rows := workbook.Sheets[sheet]
				if len(rows) == 0 || len(rows[0]) != count {
					t.Fatalf("unexpected header for %s", sheet)
				}
			}
			mapping.Fields["Pesanan"]["source_transaction_ref"] = -1
			result, err = validation.ValidateStructural(context.Background(), workbook, mapping)
			if err != nil || result.State != "needs_resolution" || len(result.Issues) != 1 || result.Issues[0].Code != "mapping_invalid" {
				t.Fatalf("invalid mapping result: %+v, %v", result, err)
			}
		})
	}
}

func TestReadFinalApprovedWorksheetNamesAndAutodetectsColumns(t *testing.T) {
	f := excelize.NewFile()
	if err := f.SetSheetName("Sheet1", "Petunjuk"); err != nil {
		t.Fatal(err)
	}
	for _, sheet := range []string{"Pesanan", "Items", "PaymentEvents"} {
		if _, err := f.NewSheet(sheet); err != nil {
			t.Fatal(err)
		}
	}
	physical := map[string]string{"Pesanan": "Pesanan", "Detail Pesanan": "Items", "Pembayaran": "PaymentEvents"}
	columns := map[string]int{}
	for _, raw := range ContractFields() {
		sheet := raw["worksheet_display_name"].(string)
		field := raw["canonical_field"].(string)
		header := raw["display_header"].(string)
		column := columns[sheet] + 1
		columns[sheet] = column
		cell, err := excelize.CoordinatesToCellName(column, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.SetCellValue(physical[sheet], cell, header); err != nil {
			t.Fatalf("write %s header %s: %v", field, header, err)
		}
	}
	data, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	workbook, err := ReadXLSX(data.Bytes())
	if err != nil {
		t.Fatalf("ReadXLSX final approved sheet names: %v", err)
	}
	mapping, err := ResolveHeaders(workbook)
	if err != nil {
		t.Fatalf("ResolveHeaders final approved sheet names: %v", err)
	}
	if mapping.SourceSheets["Detail Pesanan"] != "Items" || mapping.SourceSheets["Pembayaran"] != "PaymentEvents" {
		t.Fatalf("final approved physical worksheet mapping = %#v", mapping.SourceSheets)
	}
	orders, err := LinkSourceOrders(workbook, mapping)
	if err != nil || len(orders) != 0 {
		t.Fatalf("empty final approved template linked %d orders, err=%v", len(orders), err)
	}
}

func TestReadXLSXAllowsRenamedDataSheetsForExplicitManualMapping(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template-Example.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := book.SetSheetName("Pesanan", "Orders Custom"); err != nil {
		t.Fatal(err)
	}
	var renamed bytes.Buffer
	if _, err := book.WriteTo(&renamed); err != nil {
		t.Fatal(err)
	}
	if err := book.Close(); err != nil {
		t.Fatal(err)
	}

	workbook, err := ReadXLSX(renamed.Bytes())
	if err != nil {
		t.Fatalf("renamed data worksheet rejected: %v", err)
	}
	if _, ok := workbook.Sheets["Orders Custom"]; !ok {
		t.Fatal("renamed worksheet title was not preserved as source data")
	}
	if _, ok := workbook.Sheets["Pesanan"]; ok {
		t.Fatal("parser guessed the renamed worksheet's canonical role")
	}
	if _, err := ResolveHeaders(workbook); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("automatic mapping must fail closed until an explicit role is selected: %v", err)
	}
	if suggestions := ResolveManualHeaderEntries(workbook); len(suggestions) != 15 {
		t.Fatalf("expected exact header suggestions for the two canonically named sheets; got %d", len(suggestions))
	}
}

func TestReadXLSXRejectsDuplicateZipParts(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for _, part := range archive.File {
		reader, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		header := part.FileHeader
		target, err := writer.CreateHeader(&header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := target.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	duplicate, err := writer.Create("xl/workbook.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := duplicate.Write([]byte("duplicate")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadXLSX(out.Bytes()); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("duplicate ZIP part accepted: %v", err)
	}
}

func TestReadXLSXRejectsExcessiveOOXMLNestingBeforeWorkbookParsing(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var nested strings.Builder
	for range maxXMLNestingDepth + 1 {
		nested.WriteString("<x>")
	}
	for range maxXMLNestingDepth + 1 {
		nested.WriteString("</x>")
	}
	sheet := []byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData></sheetData><extLst><ext>` + nested.String() + `</ext></extLst></worksheet>`)
	data = rewriteXLSX(t, data, map[string][]byte{"xl/worksheets/sheet2.xml": sheet}, "", nil)
	if _, err := ReadXLSX(data); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("excessively nested OOXML was accepted: %v", err)
	}
}

func tokenExhaustionXLSX(t testing.TB) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	worksheet := []byte(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData></sheetData><extLst>` + strings.Repeat(`<a/>`, maxXMLTokenCount/2+2) + `</extLst></worksheet>`)
	return rewriteXLSX(t, data, map[string][]byte{"xl/worksheets/sheet2.xml": worksheet}, "", nil)
}

func TestReadXLSXRejectsExcessiveXMLTokenCount(t *testing.T) {
	data := tokenExhaustionXLSX(t)
	if len(data) > maxWorkbookBytes {
		t.Fatalf("compressed adversarial fixture exceeded upload bound: %d bytes", len(data))
	}
	if _, err := ReadXLSX(data); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("accepted XML token exhaustion package: %v", err)
	}
}

func TestReadXLSXSheetMetadataRejectsMalformedXML(t *testing.T) {
	for _, raw := range [][]byte{
		[]byte(`<worksheet><sheetData><row><c r="A1"></row></sheetData></worksheet>`),
		[]byte(`<worksheet><sheetData><row><c r="A1" s="not-a-style"/></row></sheetData></worksheet>`),
	} {
		if _, err := readXLSXSheetMetadata(raw, &xlsxXMLBudget{}); !errors.Is(err, ErrInvalidWorkbook) {
			t.Fatalf("malformed worksheet metadata accepted: %v", err)
		}
	}
}

func BenchmarkReadXLSXRejectsTokenExhaustion(b *testing.B) {
	data := tokenExhaustionXLSX(b)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ReadXLSX(data); !errors.Is(err, ErrInvalidWorkbook) {
			b.Fatalf("expected bounded rejection, got %v", err)
		}
	}
}

func BenchmarkReadApprovedExampleXLSX(b *testing.B) {
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template-Example.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ReadXLSX(data); err != nil {
			b.Fatalf("approved example failed to parse: %v", err)
		}
	}
}

func BenchmarkReadXLSXCapacityRows(b *testing.B) {
	for _, count := range []int{100, 1000, 10000} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			data := capacityWorkbook(b, count)
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := ReadXLSX(data); err != nil {
					b.Fatalf("ReadXLSX(%d-row workbook): %v", count, err)
				}
			}
			b.ReportMetric(float64(len(data)), "input-B")
		})
	}
}

func capacityWorkbook(tb testing.TB, orders int) []byte {
	tb.Helper()
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		tb.Fatal(err)
	}
	for row := 2; row < orders+2; row++ {
		for col, value := range []string{"SYNTHETIC-ORDER", "2026-11-26", "BUYER-001", "COD", "1000", "Bandung", "Jawa Barat", "Catatan sintetis"} {
			cell, err := excelize.CoordinatesToCellName(col+1, row)
			if err != nil {
				tb.Fatal(err)
			}
			if err := book.SetCellValue("Pesanan", cell, value); err != nil {
				tb.Fatal(err)
			}
		}
	}
	var out bytes.Buffer
	if _, err := book.WriteTo(&out); err != nil {
		tb.Fatal(err)
	}
	if err := book.Close(); err != nil {
		tb.Fatal(err)
	}
	return out.Bytes()
}

func TestReadXLSXRejectsMacroAndExternalLinks(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range archive.File {
		if strings.HasPrefix(part.Name, "xl/externallinks/") || strings.HasSuffix(part.Name, "vbaProject.bin") {
			t.Fatalf("approved fixture unexpectedly includes active content: %s", part.Name)
		}
	}
	if _, err := ReadXLSX(data); err != nil {
		t.Fatalf("approved workbook rejected: %v", err)
	}
}

func TestReadXLSXRejectsWorkbookExternalReferences(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for _, part := range archive.File {
		reader, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		if part.Name == "xl/workbook.xml" {
			content = bytes.Replace(content, []byte("</x:workbook>"), []byte("<x:externalReferences><x:externalReference r:id=\"external1\"/></x:externalReferences></x:workbook>"), 1)
		}
		header := part.FileHeader
		target, err := writer.CreateHeader(&header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := target.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadXLSX(out.Bytes()); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("workbook external reference accepted: %v", err)
	}
}

func TestReadXLSXRejectsAdversarialPackageAndCellPayloads(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		data []byte
	}{
		{name: "path traversal part", data: rewriteXLSX(t, data, nil, "../outside.xml", []byte("x"))},
		{name: "malformed cell reference", data: rewriteXLSX(t, data, map[string][]byte{"xl/worksheets/sheet2.xml": bytes.Replace(dataPart(t, data, "xl/worksheets/sheet2.xml"), []byte(` r="A1"`), nil, 1)}, "", nil)},
		{name: "duplicate cell coordinate", data: func() []byte {
			sheet := dataPart(t, data, "xl/worksheets/sheet2.xml")
			cellStart := bytes.Index(sheet, []byte(`<x:c r="A1"`))
			if cellStart < 0 {
				t.Fatal("approved template does not contain expected first cell")
			}
			cellEnd := bytes.Index(sheet[cellStart:], []byte(`</x:c>`))
			if cellEnd < 0 {
				t.Fatal("approved template does not contain expected first cell")
			}
			cell := append([]byte(nil), sheet[cellStart:cellStart+cellEnd+len(`</x:c>`)]...)
			return rewriteXLSX(t, data, map[string][]byte{"xl/worksheets/sheet2.xml": bytes.Replace(sheet, []byte(`</x:row>`), append(cell, []byte(`</x:row>`)...), 1)}, "", nil)
		}()},
		{name: "metadata coordinate outside supported width", data: rewriteXLSX(t, data, map[string][]byte{"xl/worksheets/sheet2.xml": bytes.Replace(dataPart(t, data, "xl/worksheets/sheet2.xml"), []byte(`r="A1"`), []byte(`r="BM1"`), 1)}, "", nil)},
		{name: "noncanonical cell coordinate", data: rewriteXLSX(t, data, map[string][]byte{"xl/worksheets/sheet2.xml": bytes.Replace(dataPart(t, data, "xl/worksheets/sheet2.xml"), []byte(`r="A1"`), []byte(`r="a1"`), 1)}, "", nil)},
		{name: "worksheet relationship traversal", data: rewriteXLSX(t, data, map[string][]byte{"xl/_rels/workbook.xml.rels": bytes.Replace(dataPart(t, data, "xl/_rels/workbook.xml.rels"), []byte(`/xl/worksheets/sheet1.xml`), []byte(`/xl/../outside.xml`), 1)}, "", nil)},
		{name: "worksheet relationship external URI", data: rewriteXLSX(t, data, map[string][]byte{"xl/_rels/workbook.xml.rels": bytes.Replace(dataPart(t, data, "xl/_rels/workbook.xml.rels"), []byte(`/xl/worksheets/sheet1.xml`), []byte(`https://example.invalid/sheet.xml`), 1)}, "", nil)},
		{name: "duplicate worksheet relationship id", data: rewriteXLSX(t, data, map[string][]byte{"xl/_rels/workbook.xml.rels": bytes.Replace(dataPart(t, data, "xl/_rels/workbook.xml.rels"), []byte(`Id="R166a14de0595402f"`), []byte(`Id="Rdccd6ff0b8de4a50"`), 1)}, "", nil)},
		{name: "expanded package bomb", data: rewriteXLSX(t, data, nil, "xl/oversized.bin", bytes.Repeat([]byte("A"), maxExpandedBytes+1))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadXLSX(tc.data); !errors.Is(err, ErrInvalidWorkbook) {
				t.Fatalf("adversarial XLSX accepted: %v", err)
			}
		})
	}
}

func TestReadXLSXRejectsFormulaAndOverwideWorksheet(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template.xlsx")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := book.SetCellFormula("Pesanan", "A2", "1+1"); err != nil {
		t.Fatal(err)
	}
	var formula bytes.Buffer
	if _, err := book.WriteTo(&formula); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadXLSX(formula.Bytes()); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("formula cell accepted: %v", err)
	}
	if err := book.SetCellFormula("Pesanan", "A2", ""); err != nil {
		t.Fatal(err)
	}
	if err := book.SetCellValue("Pesanan", "BM1", "outside approved width"); err != nil {
		t.Fatal(err)
	}
	var wide bytes.Buffer
	if _, err := book.WriteTo(&wide); err != nil {
		t.Fatal(err)
	}
	if err := book.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadXLSX(wide.Bytes()); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("over-wide worksheet accepted: %v", err)
	}
}

func FuzzReadXLSXDoesNotPanic(f *testing.F) {
	root := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template")
	base, err := os.ReadFile(filepath.Join(root, "PrimeClassy-Import-Template.xlsx"))
	if err != nil {
		f.Fatalf("read approved blank workbook seed: %v", err)
	}
	// The approved workbook's formatted order sheet is 73 KiB, larger than
	// this fuzz target's test-only 64 KiB mutation cap. Seeding it made the
	// most important corpus input skip on every execution and the fuzz runner's
	// coverage counter appeared stuck. Start from a compact, valid order sheet;
	// deterministic adversarial tests continue to cover the production limits.
	f.Add([]byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>TX-1</t></is></c><c r="B1"><v>1</v></c></row></sheetData></worksheet>`))
	f.Add([]byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData></sheetData></worksheet>`))
	f.Add([]byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1"><f>1+1</f><v>2</v></c></row></sheetData></worksheet>`))
	f.Add([]byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1"><v>1</v></c><c r="A1"><v>2</v></c></row></sheetData></worksheet>`))
	f.Add([]byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="BM1"><v>1</v></c></row></sheetData></worksheet>`))
	f.Add([]byte("not XML"))
	f.Fuzz(func(t *testing.T, sheetXML []byte) {
		// Keep the mutation harness responsive. The production parser still
		// receives the full approved part limit in deterministic adversarial
		// tests, including token exhaustion and expanded-package cases.
		if len(sheetXML) > 64<<10 {
			t.Skip()
		}
		archive := rewriteXLSX(t, base, map[string][]byte{"xl/worksheets/sheet2.xml": sheetXML}, "", nil)
		_, _ = ReadXLSX(archive)
	})
}

func FuzzReadXLSXArchiveDoesNotPanic(f *testing.F) {
	f.Add([]byte("not-a-zip"))
	f.Add([]byte{0x50, 0x4b, 0x03, 0x04})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > maxWorkbookBytes {
			t.Skip()
		}
		_, _ = ReadXLSX(data)
	})
}

func xlsxPart(data []byte, name string) ([]byte, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, entry := range archive.File {
		if entry.Name != name {
			continue
		}
		file, err := entry.Open()
		if err != nil {
			return nil, err
		}
		defer file.Close()
		return io.ReadAll(io.LimitReader(file, maxWorksheetXMLPartBytes+1))
	}
	return nil, errors.New("worksheet part not found")
}

func FuzzReadXLSXMetadataDoesNotPanic(f *testing.F) {
	f.Add([]byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData></worksheet>`))
	f.Add([]byte(`<worksheet><sheetData><row><c r="A1"/><c r="A1"/></row></sheetData></worksheet>`))
	f.Add([]byte(`<worksheet><sheetData><row><c r="BM1"/></row></sheetData></worksheet>`))
	f.Add([]byte("not XML"))
	f.Fuzz(func(t *testing.T, sheetXML []byte) {
		if len(sheetXML) > maxWorksheetXMLPartBytes {
			t.Skip()
		}
		archive, err := fuzzMetadataArchive(sheetXML)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = readXLSXMetadata(archive)
	})
}

func fuzzMetadataArchive(sheetXML []byte) ([]byte, error) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	parts := map[string][]byte{
		"xl/workbook.xml":            []byte(`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Pesanan" sheetId="1" r:id="rId1"/></sheets></workbook>`),
		"xl/_rels/workbook.xml.rels": []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="/xl/worksheets/sheet1.xml"/></Relationships>`),
		"xl/worksheets/sheet1.xml":   sheetXML,
	}
	for name, contents := range parts {
		part, err := writer.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write(contents); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return archive.Bytes(), nil
}

func dataPart(t *testing.T, data []byte, name string) []byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range archive.File {
		if part.Name != name {
			continue
		}
		r, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(r)
		closeErr := r.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read ZIP part: %v %v", readErr, closeErr)
		}
		return body
	}
	t.Fatalf("missing ZIP part %q", name)
	return nil
}

func rewriteXLSX(t testing.TB, data []byte, replace map[string][]byte, extraName string, extra []byte) []byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for _, part := range archive.File {
		r, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(r)
		closeErr := r.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read ZIP part: %v %v", readErr, closeErr)
		}
		if changed, ok := replace[part.Name]; ok {
			body = changed
		}
		header := part.FileHeader
		entry, err := writer.CreateHeader(&header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if extraName != "" {
		entry, err := writer.Create(extraName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(extra); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
