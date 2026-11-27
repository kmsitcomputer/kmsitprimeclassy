package transactionimport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/xuri/excelize/v2"
)

var (
	ErrGoogleSheetsDisabled    = errors.New("Google Sheets import is disabled")
	ErrGoogleSheetsInvalid     = errors.New("Google Sheets response is invalid")
	ErrGoogleSheetsAuth        = errors.New("Google Sheets read authorization unavailable")
	ErrGoogleSheetsNotFound    = errors.New("authorized spreadsheet unavailable")
	ErrGoogleSheetsRateLimit   = errors.New("Google Sheets import rate limited")
	ErrGoogleSheetsUnavailable = errors.New("Google Sheets import unavailable")
)

type GoogleSheetsReader struct {
	DB               *db.DB
	Actor            *auth.User
	BaseURL          string
	HTTPClient       *http.Client
	Timeout          time.Duration
	MaxRows          int
	MaxResponseBytes int64
	Enabled          bool
}

type GoogleSheetsCredentialSource interface {
	ReadOnlyAccessToken(context.Context) (string, error)
}

type GoogleSourceGrant struct {
	Namespace NamespaceConfig
	Grant     Grant
	Ranges    map[string]string
}

type GoogleSnapshotProvenance struct {
	SpreadsheetID       string    `json:"spreadsheet_id"`
	SpreadsheetTitle    string    `json:"spreadsheet_title"`
	SheetIDs            []int64   `json:"sheet_ids"`
	SheetTitles         []string  `json:"sheet_titles"`
	ResponseFingerprint string    `json:"response_fingerprint"`
	Locale              string    `json:"locale"`
	TimeZone            string    `json:"time_zone"`
	CapturedAt          time.Time `json:"captured_at"`
}

type GoogleCaptureRequest struct {
	NamespaceID string
	SourceID    string
}

func EncodeGoogleSnapshotProvenance(snapshotFingerprint string, grant GoogleSourceGrant, response googleResponse, capturedAt time.Time) ([]byte, error) {
	if snapshotFingerprint == "" || grant.Grant.SpreadsheetID == "" || response.Properties.Title == "" || len(response.Sheets) != 4 {
		return nil, ErrGoogleSheetsDisabled
	}
	provenance := GoogleSnapshotProvenance{SpreadsheetID: grant.Grant.SpreadsheetID, SpreadsheetTitle: response.Properties.Title, SheetIDs: append([]int64(nil), grant.Grant.SheetIDs...), SheetTitles: append([]string(nil), grant.Grant.SheetTitles...), ResponseFingerprint: snapshotFingerprint, Locale: response.Properties.Locale, TimeZone: response.Properties.TimeZone, CapturedAt: capturedAt.UTC()}
	encoded, err := json.Marshal(provenance)
	if err != nil {
		return nil, ErrGoogleSheetsUnavailable
	}
	return encoded, nil
}

type googleResponse struct {
	Properties struct {
		Title         string `json:"title"`
		Locale        string `json:"locale"`
		TimeZone      string `json:"timeZone"`
		DefaultFormat struct {
			NumberFormat struct {
				Type    string `json:"type"`
				Pattern string `json:"pattern"`
			} `json:"numberFormat"`
		} `json:"defaultFormat"`
	} `json:"properties"`
	Sheets []googleSheet `json:"sheets"`
}

var approvedFixedGoogleAPIBase = "https://sheets.googleapis.com"
var a1RangeRE = regexp.MustCompile(`^[A-Za-z0-9_ %!.'-]+![A-Z]{1,3}1:[A-Z]{1,3}[1-9][0-9]*$`)

const maxGoogleSheetColumns = 64
const maxGoogleCellTextBytes = 32767

type googleGrid struct {
	StartRow    int `json:"startRow"`
	StartColumn int `json:"startColumn"`
	RowData     []struct {
		Values []googleCell `json:"values"`
	} `json:"rowData"`
}
type googleSheet struct {
	Properties struct {
		SheetID int64  `json:"sheetId"`
		Title   string `json:"title"`
	} `json:"properties"`
	Data []googleGrid `json:"data"`
}

type googleCell struct {
	UserEnteredValue struct {
		String  *string      `json:"stringValue"`
		Number  *json.Number `json:"numberValue"`
		Bool    *bool        `json:"boolValue"`
		Formula *string      `json:"formulaValue"`
	} `json:"userEnteredValue"`
	EffectiveValue struct {
		String *string      `json:"stringValue"`
		Number *json.Number `json:"numberValue"`
		Bool   *bool        `json:"boolValue"`
		Error  *struct {
			Type string `json:"type"`
		} `json:"errorValue"`
	} `json:"effectiveValue"`
	FormattedValue  string `json:"formattedValue"`
	EffectiveFormat struct {
		NumberFormat struct {
			Type    string `json:"type"`
			Pattern string `json:"pattern"`
		} `json:"numberFormat"`
	} `json:"effectiveFormat"`
	UserEnteredFormat struct {
		NumberFormat struct {
			Type    string `json:"type"`
			Pattern string `json:"pattern"`
		} `json:"numberFormat"`
	} `json:"userEnteredFormat"`
}

func (r *GoogleSheetsReader) Capture(ctx context.Context, credentials GoogleSheetsCredentialSource, request GoogleCaptureRequest) (SourceWorkbook, GoogleSourceGrant, string, error) {
	if r == nil || !r.Enabled {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", ErrGoogleSheetsDisabled
	}
	if r.DB == nil || credentials == nil || r.MaxRows <= 0 || r.MaxRows > 100000 || r.Timeout <= 0 {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", ErrGoogleSheetsDisabled
	}
	if r.MaxResponseBytes <= 0 || r.MaxResponseBytes > 16<<20 {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", ErrGoogleSheetsDisabled
	}
	if r.BaseURL != "" && strings.TrimRight(r.BaseURL, "/") != approvedFixedGoogleAPIBase {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", ErrGoogleSheetsDisabled
	}
	if !validSourceGrantID(request.SourceID) {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", ErrGoogleSheetsNotFound
	}
	grant, err := resolveGoogleGrant(ctx, r.DB, r.Actor, request.NamespaceID, request.SourceID)
	if err != nil {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", err
	}
	if len(grant.Ranges) != 4 || grant.Namespace.ConfigVersion == 0 || grant.Namespace.Status != "active" || !contains(grant.Namespace.AllowedSourceMedia, "google_sheets") {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", ErrGoogleSheetsDisabled
	}
	for _, role := range grant.Grant.Roles {
		a1, ok := grant.Ranges[role]
		if !ok || !a1RangeRE.MatchString(a1) {
			return SourceWorkbook{}, GoogleSourceGrant{}, "", ErrGoogleSheetsDisabled
		}
	}
	token, err := credentials.ReadOnlyAccessToken(ctx)
	if err != nil || strings.TrimSpace(token) == "" {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", ErrGoogleSheetsAuth
	}
	first, err := r.readObservation(ctx, token, grant)
	if err != nil {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", err
	}
	second, err := r.readObservation(ctx, token, grant)
	if err != nil {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", err
	}
	firstBytes, err := canonicalGoogleFingerprint(first)
	if err != nil {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", ErrGoogleSheetsUnavailable
	}
	secondBytes, err := canonicalGoogleFingerprint(second)
	if err != nil {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", ErrGoogleSheetsUnavailable
	}
	fingerprint := sha256.Sum256(firstBytes)
	if !bytes.Equal(firstBytes, secondBytes) {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", ErrGoogleSheetsChanged
	}
	workbook, err := sourceWorkbookFromGoogle(first, grant, r.MaxRows)
	if err != nil {
		return SourceWorkbook{}, GoogleSourceGrant{}, "", err
	}
	return workbook, grant, fmt.Sprintf("%x", fingerprint[:]), nil
}

var ErrGoogleSheetsChanged = errors.New("Google Sheets changed between capture observations")

func resolveGoogleGrant(ctx context.Context, database *db.DB, actor *auth.User, namespaceID, sourceID string) (GoogleSourceGrant, error) {
	if database == nil || actor == nil {
		return GoogleSourceGrant{}, ErrGoogleSheetsDisabled
	}
	service := NamespaceService{DB: database, Actor: actor}
	ns, grant, err := service.ResolveGoogleGrant(ctx, namespaceID, sourceID)
	if err != nil {
		return GoogleSourceGrant{}, ErrGoogleSheetsNotFound
	}
	ranges, err := GrantA1Ranges(grant, 100000)
	if err != nil {
		return GoogleSourceGrant{}, ErrGoogleSheetsDisabled
	}
	return GoogleSourceGrant{Namespace: *ns, Grant: grant, Ranges: ranges}, nil
}

func (r *GoogleSheetsReader) readObservation(ctx context.Context, token string, grant GoogleSourceGrant) (googleResponse, error) {
	if !validSpreadsheetID(grant.Grant.SpreadsheetID) {
		return googleResponse{}, ErrGoogleSheetsDisabled
	}
	base := approvedFixedGoogleAPIBase
	if r.HTTPClient != nil && r.BaseURL != "" {
		parsed, parseErr := url.Parse(r.BaseURL)
		if parseErr == nil && parsed.Scheme == "http" && parsed.Host != "" {
			base = strings.TrimRight(r.BaseURL, "/")
		}
	}
	endpoint := base + "/v4/spreadsheets/" + url.PathEscape(grant.Grant.SpreadsheetID) + "?includeGridData=true"
	query := url.Values{}
	for _, role := range grant.Grant.Roles {
		if a1, ok := grant.Ranges[role]; ok {
			query.Add("ranges", a1)
		}
	}
	query.Set("fields", "properties(title,locale,timeZone,defaultFormat(numberFormat)),sheets(properties(sheetId,title,gridProperties(rowCount,columnCount)),data(startRow,startColumn,rowData(values(userEnteredValue,effectiveValue,formattedValue,effectiveFormat(numberFormat),userEnteredFormat(numberFormat)))))")
	endpoint += "&" + query.Encode()
	client := r.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	reqCtx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return googleResponse{}, ErrGoogleSheetsDisabled
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return googleResponse{}, ErrGoogleSheetsUnavailable
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, r.MaxResponseBytes+1))
	if err != nil || int64(len(body)) > r.MaxResponseBytes {
		return googleResponse{}, ErrGoogleSheetsUnavailable
	}
	switch resp.StatusCode {
	case 404, 403:
		return googleResponse{}, ErrGoogleSheetsNotFound
	case 429:
		return googleResponse{}, ErrGoogleSheetsRateLimit
	case 401:
		return googleResponse{}, ErrGoogleSheetsAuth
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return googleResponse{}, ErrGoogleSheetsUnavailable
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.UseNumber()
	var result googleResponse
	if err := decoder.Decode(&result); err != nil {
		return googleResponse{}, ErrGoogleSheetsUnavailable
	}
	// Google Sheets currently reports Indonesia as in_ID (the legacy ISO 639
	// language code); existing snapshots may still carry id_ID. Both identify
	// the approved Indonesian locale.
	if !isIndonesianGoogleLocale(result.Properties.Locale) || result.Properties.TimeZone != "Asia/Jakarta" || result.Properties.Title == "" {
		return googleResponse{}, ErrGoogleSheetsDisabled
	}
	if len(result.Sheets) != 4 {
		return googleResponse{}, ErrGoogleSheetsDisabled
	}
	seen := map[int64]bool{}
	for _, sheet := range result.Sheets {
		index := -1
		for i, id := range grant.Grant.SheetIDs {
			if id == sheet.Properties.SheetID {
				index = i
				break
			}
		}
		if index < 0 || sheet.Properties.Title != grant.Grant.SheetTitles[index] || seen[sheet.Properties.SheetID] {
			return googleResponse{}, ErrGoogleSheetsChanged
		}
		seen[sheet.Properties.SheetID] = true
		var gridCellCount int
		for _, grid := range sheet.Data {
			for _, row := range grid.RowData {
				gridCellCount += len(row.Values)
				if len(row.Values) > maxGoogleSheetColumns {
					return googleResponse{}, ErrGoogleSheetsUnavailable
				}
				for _, cell := range row.Values {
					if len(cell.FormattedValue) > maxGoogleCellTextBytes {
						return googleResponse{}, ErrGoogleSheetsUnavailable
					}
					if cell.UserEnteredValue.Formula != nil {
						return googleResponse{}, ErrInvalidWorkbook
					}
					if cell.EffectiveValue.Error != nil {
						return googleResponse{}, ErrGoogleSheetsInvalid
					}
				}
			}
		}
		if gridCellCount > r.MaxRows*44 {
			return googleResponse{}, ErrGoogleSheetsUnavailable
		}
	}
	if len(seen) != len(grant.Grant.SheetIDs) {
		return googleResponse{}, ErrGoogleSheetsChanged
	}
	return result, nil
}

func isIndonesianGoogleLocale(locale string) bool {
	return locale == "id_ID" || locale == "in_ID"
}

func (r *GoogleSheetsReader) CaptureWithProvenance(ctx context.Context, credentials GoogleSheetsCredentialSource, request GoogleCaptureRequest) (SourceWorkbook, GoogleSourceGrant, []byte, error) {
	workbook, grant, fingerprint, err := r.Capture(ctx, credentials, request)
	if err != nil {
		return SourceWorkbook{}, GoogleSourceGrant{}, nil, err
	}
	encoded, err := json.Marshal(workbook)
	if err != nil {
		return SourceWorkbook{}, GoogleSourceGrant{}, nil, ErrGoogleSheetsUnavailable
	}
	provenance, err := json.Marshal(map[string]any{"spreadsheet_id": grant.Grant.SpreadsheetID, "sheet_ids": grant.Grant.SheetIDs, "sheet_titles": grant.Grant.SheetTitles, "response_fingerprint": fingerprint, "locale": workbook.Locale, "time_zone": workbook.TimeZone, "captured_at": workbook.CapturedAt.UTC()})
	if err != nil || len(encoded) > MaxSnapshotBytes {
		return SourceWorkbook{}, GoogleSourceGrant{}, nil, ErrGoogleSheetsUnavailable
	}
	return workbook, grant, provenance, nil
}

func canonicalGoogleFingerprint(response googleResponse) ([]byte, error) {
	canonical, err := json.Marshal(response)
	if err != nil {
		return nil, ErrGoogleSheetsUnavailable
	}
	return canonical, nil
}

func ReadGoogleSourceWorkbook(data []byte, grant GoogleSourceGrant, maxRows, maxCells int, capturedAt time.Time) (SourceWorkbook, error) {
	if len(data) == 0 || len(data) > 16<<20 || maxRows <= 0 || maxRows > 100000 || maxCells <= 0 || maxCells > 1_000_000 {
		return SourceWorkbook{}, ErrGoogleSheetsDisabled
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	var response googleResponse
	if err := decoder.Decode(&response); err != nil {
		return SourceWorkbook{}, ErrGoogleSheetsUnavailable
	}
	result, err := sourceWorkbookFromGoogle(response, grant, maxRows)
	if err != nil {
		return SourceWorkbook{}, err
	}
	total := 0
	for _, rows := range result.Sheets {
		for _, row := range rows {
			total += len(row)
			if total > maxCells {
				return SourceWorkbook{}, ErrGoogleSheetsUnavailable
			}
			for _, cell := range row {
				if len(cell.Raw) > maxGoogleCellTextBytes || len(cell.Display) > maxGoogleCellTextBytes {
					return SourceWorkbook{}, ErrGoogleSheetsUnavailable
				}
			}
		}
	}
	if !capturedAt.IsZero() {
		result.CapturedAt = capturedAt.UTC()
	}
	return result, nil
}

func sourceWorkbookFromGoogle(response googleResponse, grant GoogleSourceGrant, maxRows int) (SourceWorkbook, error) {
	result := SourceWorkbook{CapturedAt: time.Now().UTC(), Locale: response.Properties.Locale, TimeZone: response.Properties.TimeZone, Sheets: map[string][][]SourceCell{}}
	for i, role := range grant.Grant.Roles {
		title := grant.Grant.SheetTitles[i]
		if role == "guidance" || title == "" {
			continue
		}
		var found *googleSheet
		for j := range response.Sheets {
			if response.Sheets[j].Properties.SheetID == grant.Grant.SheetIDs[i] {
				found = &response.Sheets[j]
				break
			}
		}
		if found == nil {
			return SourceWorkbook{}, ErrGoogleSheetsChanged
		}
		rowsByNumber := map[int][]SourceCell{}
		maxRow, maxColumn := 0, 0
		for _, grid := range found.Data {
			for ri, row := range grid.RowData {
				rowNum := grid.StartRow + ri + 1
				if rowNum > maxRows+1 {
					return SourceWorkbook{}, ErrGoogleSheetsUnavailable
				}
				cells := rowsByNumber[rowNum]
				required := grid.StartColumn + len(row.Values)
				if required > 100 {
					return SourceWorkbook{}, ErrGoogleSheetsUnavailable
				}
				if len(cells) < required {
					cells = append(cells, make([]SourceCell, required-len(cells))...)
				}
				for ci, cell := range row.Values {
					column := grid.StartColumn + ci + 1
					addr, err := excelize.CoordinatesToCellName(column, rowNum)
					if err != nil {
						return SourceWorkbook{}, ErrGoogleSheetsUnavailable
					}
					raw, cellType := "", "blank"
					if cell.UserEnteredValue.String != nil {
						raw = *cell.UserEnteredValue.String
						cellType = "text"
					} else if cell.UserEnteredValue.Number != nil {
						raw = cell.UserEnteredValue.Number.String()
						cellType = "number"
					} else if cell.UserEnteredValue.Bool != nil {
						raw = strconv.FormatBool(*cell.UserEnteredValue.Bool)
						cellType = "boolean"
					}
					pattern := cell.UserEnteredFormat.NumberFormat.Pattern
					if pattern == "" {
						pattern = cell.EffectiveFormat.NumberFormat.Pattern
					}
					cells[grid.StartColumn+ci] = SourceCell{Raw: raw, Display: cell.FormattedValue, CellType: cellType, LiteralType: cellType, Coordinate: addr, NumberFormat: pattern}
					if rowNum > maxRow {
						maxRow = rowNum
					}
					if column > maxColumn {
						maxColumn = column
					}
				}
				rowsByNumber[rowNum] = cells
			}
		}
		rows := make([][]SourceCell, maxRow)
		for rowNo := 1; rowNo <= maxRow; rowNo++ {
			cells := rowsByNumber[rowNo]
			if len(cells) < maxColumn {
				cells = append(cells, make([]SourceCell, maxColumn-len(cells))...)
			}
			for col := range cells {
				if cells[col].Coordinate == "" {
					addr, _ := excelize.CoordinatesToCellName(col+1, rowNo)
					cells[col] = SourceCell{Coordinate: addr, CellType: "blank", LiteralType: "blank"}
				}
			}
			rows[rowNo-1] = cells
		}
		// Keep the approved grant title in the immutable snapshot. Mapping binds
		// that exact source title to its explicit canonical worksheet role.
		result.Sheets[title] = rows
	}
	return result, nil
}
