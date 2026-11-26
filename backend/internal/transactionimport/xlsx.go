package transactionimport

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

const (
	maxWorkbookBytes         = 10 << 20
	maxExpandedBytes         = 64 << 20
	maxSheetRows             = 100001
	maxSheetColumns          = 64
	maxWorkbookCells         = 400000
	maxZipEntries            = 256
	maxWorkbookXMLPartBytes  = 8 << 20
	maxWorksheetXMLPartBytes = 8 << 20
	maxXMLNestingDepth       = 128
	maxXMLTokenCount         = 2_000_000
)

var ErrInvalidWorkbook = errors.New("invalid or unsupported import workbook")
var importWorksheets = [...]string{"Panduan Pengisian", "Pesanan", "Detail Pesanan", "Pembayaran"}

type SourceCell struct {
	Raw          string `json:"raw"`
	Display      string `json:"display"`
	Formula      bool   `json:"formula"`
	LiteralType  string `json:"literal_type,omitempty"`
	CellType     string `json:"cell_type"`
	NumberFormat string `json:"number_format"`
	Coordinate   string `json:"coordinate"`
}

type SourceWorkbook struct {
	Date1904   bool                      `json:"date1904"`
	Locale     string                    `json:"locale,omitempty"`
	TimeZone   string                    `json:"time_zone,omitempty"`
	CapturedAt time.Time                 `json:"captured_at"`
	Sheets     map[string][][]SourceCell `json:"sheets"`
}

type xlsxCellMetadata struct {
	Type    string `xml:"t,attr"`
	Style   int    `xml:"s,attr"`
	Formula bool   `xml:"f"`
}
type xlsxSheetMetadata struct {
	Name           string `xml:"name,attr"`
	RelationshipID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
}
type xlsxRelationship struct {
	ID     string `xml:"Id,attr"`
	Target string `xml:"Target,attr"`
	Type   string `xml:"Type,attr"`
}

type xlsxXMLBudget struct {
	tokens int
	depth  int
	rows   int
	cells  int
}

// validateXLSXXMLBudget scans without building a tree so deeply nested or
// element-dense OOXML cannot force unbounded XML tree allocation before the
// workbook and worksheet limits are applied.
func validateXLSXXMLBudget(raw []byte, budget *xlsxXMLBudget) error {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	for {
		// RawToken avoids copying every token's name/attributes. We only need
		// element boundaries and local names for the preflight budget; full
		// namespace and XML-tree validation still runs in xml.Unmarshal after
		// this bounded streaming pass.
		token, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return ErrInvalidWorkbook
		}
		budget.tokens++
		if budget.tokens > maxXMLTokenCount {
			return ErrInvalidWorkbook
		}
		switch element := token.(type) {
		case xml.StartElement:
			budget.depth++
			if budget.depth > maxXMLNestingDepth {
				return ErrInvalidWorkbook
			}
			localName := element.Name.Local
			if colon := strings.LastIndexByte(localName, ':'); colon >= 0 {
				localName = localName[colon+1:]
			}
			switch localName {
			case "row":
				budget.rows++
				if budget.rows > (len(importWorksheets)-1)*maxSheetRows {
					return ErrInvalidWorkbook
				}
			case "c":
				budget.cells++
				if budget.cells > maxWorkbookCells {
					return ErrInvalidWorkbook
				}
			}
		case xml.EndElement:
			budget.depth--
			if budget.depth < 0 {
				return ErrInvalidWorkbook
			}
		}
	}
}

func readXLSXMetadata(data []byte) (map[string]map[string]xlsxCellMetadata, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrInvalidWorkbook
	}
	files := make(map[string]*zip.File, len(archive.File))
	for _, f := range archive.File {
		clean := filepath.ToSlash(filepath.Clean(f.Name))
		if clean != f.Name || strings.HasPrefix(clean, "../") || path.IsAbs(clean) || strings.Contains(f.Name, "\\") || strings.ContainsRune(f.Name, 0) {
			return nil, ErrInvalidWorkbook
		}
		if _, exists := files[f.Name]; exists {
			return nil, ErrInvalidWorkbook
		}
		files[f.Name] = f
	}
	read := func(name string, max int64) ([]byte, error) {
		f := files[name]
		if f == nil {
			return nil, fmt.Errorf("missing zip part %q", name)
		}
		r, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open zip part %q: %w", name, err)
		}
		defer r.Close()
		b, err := io.ReadAll(io.LimitReader(r, max+1))
		if err != nil || int64(len(b)) > max {
			return nil, fmt.Errorf("read zip part %q: length=%d err=%v", name, len(b), err)
		}
		return b, nil
	}

	var workbook struct {
		Sheets             []xlsxSheetMetadata `xml:"sheets>sheet"`
		Connections        *struct{}           `xml:"connections"`
		ExternalReferences []struct{}          `xml:"externalReferences>externalReference"`
		DefinedNames       []struct {
			Content string `xml:",chardata"`
		} `xml:"definedNames>definedName"`
	}
	budget := &xlsxXMLBudget{}
	data, err = read("xl/workbook.xml", 8<<20)
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if err != nil {
		return nil, fmt.Errorf("%w: workbook metadata", ErrInvalidWorkbook)
	}
	if err := validateXLSXXMLBudget(data, budget); err != nil {
		return nil, err
	}
	if xmlErr := xml.Unmarshal(data, &workbook); xmlErr != nil {
		return nil, ErrInvalidWorkbook
	}
	if workbook.Connections != nil || len(workbook.ExternalReferences) > 0 {
		return nil, ErrInvalidWorkbook
	}
	for _, name := range workbook.DefinedNames {
		if strings.Contains(strings.ToLower(name.Content), "[") || strings.Contains(strings.ToLower(name.Content), "http") {
			return nil, ErrInvalidWorkbook
		}
	}
	if len(workbook.Sheets) == 0 {
		return nil, ErrInvalidWorkbook
	}
	sheetNames := make(map[string]struct{}, len(workbook.Sheets))
	sheetIDs := make(map[string]struct{}, len(workbook.Sheets))
	for _, sheet := range workbook.Sheets {
		name := strings.TrimSpace(sheet.Name)
		if name == "" || sheet.RelationshipID == "" {
			return nil, ErrInvalidWorkbook
		}
		if _, exists := sheetNames[name]; exists {
			return nil, ErrInvalidWorkbook
		}
		if _, exists := sheetIDs[sheet.RelationshipID]; exists {
			return nil, ErrInvalidWorkbook
		}
		sheetNames[name] = struct{}{}
		sheetIDs[sheet.RelationshipID] = struct{}{}
	}
	var relDoc struct {
		Relationships []xlsxRelationship `xml:"Relationship"`
	}
	data, err = read("xl/_rels/workbook.xml.rels", 4<<20)
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if err != nil {
		return nil, ErrInvalidWorkbook
	}
	if err := validateXLSXXMLBudget(data, budget); err != nil {
		return nil, err
	}
	if xmlErr := xml.Unmarshal(data, &relDoc); xmlErr != nil {
		return nil, ErrInvalidWorkbook
	}
	relationships := map[string]string{}
	for _, rel := range relDoc.Relationships {
		if strings.HasSuffix(rel.Type, "/worksheet") {
			if rel.ID == "" || rel.Target == "" {
				return nil, ErrInvalidWorkbook
			}
			if _, exists := relationships[rel.ID]; exists {
				return nil, ErrInvalidWorkbook
			}
			if strings.Contains(rel.Target, ":") || strings.HasPrefix(rel.Target, "//") || strings.Contains(rel.Target, "\\") || hasDotDotPathSegment(rel.Target) {
				return nil, ErrInvalidWorkbook
			}
			targetPath := rel.Target
			if strings.HasPrefix(targetPath, "/") {
				targetPath = strings.TrimPrefix(targetPath, "/")
			} else {
				targetPath = path.Join("xl", targetPath)
			}
			target := path.Clean(targetPath)
			if strings.HasPrefix(target, "../") {
				return nil, fmt.Errorf("%w: unsafe relationship target %q", ErrInvalidWorkbook, target)
			}
			relationships[rel.ID] = target
		}
	}
	if len(relationships) == 0 {
		return nil, ErrInvalidWorkbook
	}
	metadata := make(map[string]map[string]xlsxCellMetadata, len(workbook.Sheets))
	for _, sheet := range workbook.Sheets {
		target, ok := relationships[sheet.RelationshipID]
		if !ok {
			return nil, fmt.Errorf("%w: missing worksheet relationship %s", ErrInvalidWorkbook, sheet.RelationshipID)
		}
		raw, err := read(target, 8<<20)
		if err != nil {
			return nil, ErrInvalidWorkbook
		}
		raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		cells, err := readXLSXSheetMetadata(raw, budget)
		if err != nil {
			return nil, err
		}
		metadata[sheet.Name] = cells
	}
	return metadata, nil
}

// readXLSXSheetMetadata validates worksheet XML and collects only the cell
// attributes needed by the import reader. xml.Unmarshal materialized the full
// worksheet tree before building this map, duplicating large sheets in memory.
func readXLSXSheetMetadata(raw []byte, budget *xlsxXMLBudget) (map[string]xlsxCellMetadata, error) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	stack := make([]xml.Name, 0, 16)
	cells := make(map[string]xlsxCellMetadata)
	var current *struct {
		reference string
		metadata  xlsxCellMetadata
	}
	for {
		token, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			if len(stack) != 0 || current != nil {
				return nil, ErrInvalidWorkbook
			}
			return cells, nil
		}
		if err != nil {
			return nil, ErrInvalidWorkbook
		}
		budget.tokens++
		if budget.tokens > maxXMLTokenCount {
			return nil, ErrInvalidWorkbook
		}
		switch element := token.(type) {
		case xml.StartElement:
			budget.depth++
			if budget.depth > maxXMLNestingDepth {
				return nil, ErrInvalidWorkbook
			}
			if element.Name.Local == "row" {
				budget.rows++
				if budget.rows > (len(importWorksheets)-1)*maxSheetRows {
					return nil, ErrInvalidWorkbook
				}
			}
			if element.Name.Local == "c" {
				budget.cells++
				if budget.cells > maxWorkbookCells {
					return nil, ErrInvalidWorkbook
				}
			}
			if element.Name.Local == "c" && len(stack) >= 2 && stack[len(stack)-1].Local == "row" && stack[len(stack)-2].Local == "sheetData" {
				if current != nil {
					return nil, ErrInvalidWorkbook
				}
				current = &struct {
					reference string
					metadata  xlsxCellMetadata
				}{}
				for _, attr := range element.Attr {
					if attr.Name.Space != "" {
						continue
					}
					switch attr.Name.Local {
					case "r":
						current.reference = attr.Value
					case "t":
						current.metadata.Type = attr.Value
					case "s":
						style, parseErr := strconv.Atoi(attr.Value)
						if parseErr != nil || style < 0 {
							return nil, ErrInvalidWorkbook
						}
						current.metadata.Style = style
					}
				}
			}
			if current != nil && element.Name.Local == "f" {
				current.metadata.Formula = true
			}
			stack = append(stack, element.Name)
		case xml.EndElement:
			if len(stack) == 0 || stack[len(stack)-1] != element.Name {
				return nil, ErrInvalidWorkbook
			}
			if element.Name.Local == "c" && current != nil {
				if current.reference == "" {
					return nil, ErrInvalidWorkbook
				}
				col, rowNumber, coordinateErr := excelize.CellNameToCoordinates(current.reference)
				if coordinateErr != nil || col < 1 || col > maxSheetColumns || rowNumber < 1 || rowNumber > maxSheetRows {
					return nil, ErrInvalidWorkbook
				}
				canonicalReference, canonicalErr := excelize.CoordinatesToCellName(col, rowNumber)
				if canonicalErr != nil || current.reference != canonicalReference {
					return nil, ErrInvalidWorkbook
				}
				if _, exists := cells[current.reference]; exists {
					return nil, ErrInvalidWorkbook
				}
				cells[current.reference] = current.metadata
				current = nil
			}
			stack = stack[:len(stack)-1]
			budget.depth--
			if budget.depth < 0 {
				return nil, ErrInvalidWorkbook
			}
		}
	}
}

func hasDotDotPathSegment(value string) bool {
	for _, segment := range strings.Split(strings.TrimPrefix(value, "/"), "/") {
		if segment == ".." {
			return true
		}
	}
	return false
}

// ReadXLSX extracts source values without invoking formula evaluation.
func ReadXLSX(data []byte) (SourceWorkbook, error) {
	if len(data) == 0 || len(data) > maxWorkbookBytes {
		return SourceWorkbook{}, ErrInvalidWorkbook
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) > maxZipEntries {
		return SourceWorkbook{}, ErrInvalidWorkbook
	}
	var expanded uint64
	for _, entry := range archive.File {
		if entry.UncompressedSize64 > maxExpandedBytes-expanded {
			return SourceWorkbook{}, ErrInvalidWorkbook
		}
		expanded += entry.UncompressedSize64
	}
	// Validate OOXML structure, relationship targets and every declared cell
	// coordinate before handing the archive to Excelize. This keeps malformed
	// metadata from triggering expensive general-purpose workbook parsing first.
	cellMetadata, err := readXLSXMetadata(data)
	if err != nil {
		return SourceWorkbook{}, fmt.Errorf("read XLSX metadata: %w", err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: maxExpandedBytes, UnzipXMLSizeLimit: 8 << 20})
	if err != nil {
		return SourceWorkbook{}, ErrInvalidWorkbook
	}
	defer book.Close()
	sheetNames := book.GetSheetList()
	if len(sheetNames) != len(importWorksheets) {
		return SourceWorkbook{}, ErrInvalidWorkbook
	}
	hasGuide := false
	for _, name := range sheetNames {
		if canonicalGuideSheetName(name) {
			hasGuide = true
			break
		}
	}
	if !hasGuide {
		return SourceWorkbook{}, ErrInvalidWorkbook
	}
	props, err := book.GetWorkbookProps()
	if err != nil {
		return SourceWorkbook{}, ErrInvalidWorkbook
	}
	source := SourceWorkbook{Date1904: props.Date1904 != nil && *props.Date1904, CapturedAt: time.Now().UTC(), Sheets: make(map[string][][]SourceCell)}
	totalCells := 0
	styleFormats := make(map[int]string)
	dataSheetCount := 0
	for _, name := range sheetNames {
		if canonicalGuideSheetName(name) {
			continue
		}
		if strings.TrimSpace(name) == "" {
			return SourceWorkbook{}, ErrInvalidWorkbook
		}
		dataSheetCount++
		iter, err := book.Rows(name)
		if err != nil {
			return SourceWorkbook{}, ErrInvalidWorkbook
		}
		rows, err := readSheet(book, iter, name, &totalCells, cellMetadata[name], styleFormats)
		closeErr := iter.Close()
		if err != nil {
			return SourceWorkbook{}, err
		}
		if closeErr != nil {
			return SourceWorkbook{}, ErrInvalidWorkbook
		}
		source.Sheets[name] = rows
	}
	if dataSheetCount != len(importWorksheets)-1 {
		return SourceWorkbook{}, ErrInvalidWorkbook
	}
	return source, nil
}

func canonicalGuideSheetName(title string) bool {
	switch strings.ToLower(strings.TrimSpace(title)) {
	case "panduan pengisian", "petunjuk":
		return true
	default:
		return false
	}
}

func readSheet(book *excelize.File, iter *excelize.Rows, name string, totalCells *int, metadata map[string]xlsxCellMetadata, styleFormats map[int]string) ([][]SourceCell, error) {
	// Rows.Columns already streams formatted display values. A second streaming
	// iterator supplies raw values in one pass; GetCellValue per cell reparses
	// the worksheet repeatedly and caused allocation growth proportional to
	// rows × cells × worksheet size on larger workbooks.
	rawIter, err := book.Rows(name)
	if err != nil {
		return nil, ErrInvalidWorkbook
	}
	defer rawIter.Close()
	var rows [][]SourceCell
	for row := 1; iter.Next(); row++ {
		if !rawIter.Next() {
			return nil, ErrInvalidWorkbook
		}
		if row > maxSheetRows {
			return nil, ErrInvalidWorkbook
		}
		display, err := iter.Columns()
		if err != nil || len(display) > maxSheetColumns {
			return nil, ErrInvalidWorkbook
		}
		raw, err := rawIter.Columns(excelize.Options{RawCellValue: true})
		if err != nil || len(raw) != len(display) {
			return nil, ErrInvalidWorkbook
		}
		*totalCells += len(display)
		if *totalCells > maxWorkbookCells {
			return nil, ErrInvalidWorkbook
		}
		cells := make([]SourceCell, len(display))
		for col, value := range display {
			addr, err := excelize.CoordinatesToCellName(col+1, row)
			if err != nil {
				return nil, ErrInvalidWorkbook
			}
			meta, exists := metadata[addr]
			if !exists {
				meta = xlsxCellMetadata{Type: "n"}
			}
			if meta.Formula {
				return nil, fmt.Errorf("%w: %s %s", ErrInvalidWorkbook, name, addr)
			}
			rawValue := raw[col]
			typeOfCell := literalCellType(meta.Type, rawValue)
			numberFormat, cached := styleFormats[meta.Style]
			if !cached {
				if style, styleErr := book.GetStyle(meta.Style); styleErr == nil {
					if style.CustomNumFmt != nil {
						numberFormat = *style.CustomNumFmt
					} else {
						numberFormat = excelBuiltinNumberFormat(style.NumFmt)
					}
				}
				styleFormats[meta.Style] = numberFormat
			}
			if numberFormat != "" {
				if typeOfCell == "number" && isExcelDateNumberFormat(numberFormat) {
					typeOfCell = "date"
				}
			}
			cells[col] = SourceCell{Raw: rawValue, Display: value, Formula: false, LiteralType: typeOfCell, CellType: typeOfCell, NumberFormat: numberFormat, Coordinate: addr}
		}
		rows = append(rows, cells)
	}
	if iter.Error() != nil || rawIter.Next() || rawIter.Error() != nil {
		return nil, ErrInvalidWorkbook
	}
	return rows, nil
}

func excelBuiltinNumberFormat(id int) string {
	switch id {
	case 0:
		return "General"
	case 1:
		return "0"
	case 2:
		return "0.00"
	case 3:
		return "#,##0"
	case 4:
		return "#,##0.00"
	case 9:
		return "0%"
	case 10:
		return "0.00%"
	case 11:
		return "0.00E+00"
	case 12:
		return "# ?/?"
	case 13:
		return "# ??/??"
	case 14:
		return "mm-dd-yy"
	case 15:
		return "d-mmm-yy"
	case 16:
		return "d-mmm"
	case 17:
		return "mmm-yy"
	case 18:
		return "h:mm AM/PM"
	case 19:
		return "h:mm:ss AM/PM"
	case 20:
		return "hh:mm"
	case 21:
		return "hh:mm:ss"
	case 22:
		return "m/d/yy hh:mm"
	case 45:
		return "mm:ss"
	case 46:
		return "[h]:mm:ss"
	case 47:
		return "mm:ss.0"
	case 48:
		return "##0.0E+0"
	case 49:
		return "@"
	default:
		return fmt.Sprintf("builtin:%d", id)
	}
}

func isExcelDateNumberFormat(code string) bool {
	format := strings.ToLower(code)
	return strings.Contains(format, "yy") || strings.Contains(format, "dd") || strings.Contains(format, "hh") || strings.Contains(format, "am/pm") || format == "d-mmm" || format == "mmm-yy"
}

func literalCellType(t, raw string) string {
	switch t {
	case "s", "inlineStr", "str":
		return "text"
	case "b":
		return "boolean"
	case "e":
		return "error"
	case "d":
		return "date"
	case "n", "":
		if raw == "" {
			return "blank"
		}
		return "number"
	default:
		return "unknown"
	}
}
