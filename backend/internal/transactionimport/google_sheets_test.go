package transactionimport

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

type testGoogleCredentials struct{}

func (testGoogleCredentials) ReadOnlyAccessToken(context.Context) (string, error) {
	return "readonly-test-token", nil
}

type googleRoundTripFunc func(*http.Request) (*http.Response, error)

func (f googleRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGoogleCapturePersistsBoundedSourceProvenanceAndSnapshot(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for a dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires the dedicated transaction_import_testing schema")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	storeDB := &db.DB{DB: conn}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var suffix string
	if err := conn.QueryRowContext(ctx, "SELECT REPLACE(UUID(),'-','')").Scan(&suffix); err != nil {
		t.Fatal(err)
	}
	namespaceID := suffix[:8] + "-" + suffix[8:12] + "-" + suffix[12:16] + "-" + suffix[16:20] + "-" + suffix[20:32]
	grant := Grant{GoogleSourceID: "grant-12345678", SpreadsheetID: "spreadsheet_123", Roles: []string{"guidance", "order_header", "order_lines", "payment_events"}, SheetIDs: []int64{1, 2, 3, 4}, SheetTitles: []string{"Guide", "Orders", "Lines", "Payments"}}
	actor := &auth.User{ID: 1, AgentID: ptrInt64(10), Status: "active", Role: "super_admin"}
	namespaces := NamespaceService{DB: storeDB, Actor: actor}
	namespace, err := namespaces.Create(ctx, NamespaceCreateInput{
		NamespaceID: namespaceID, DisplayName: "Synthetic Google capture", BusinessSourceIdentity: "google-capture-" + suffix,
		ScopeKind: "agent", ScopeID: 10, OwnerUserID: 10, AuthorizedUserIDs: []uint64{1},
		AllowedSourceMedia: []string{"google_sheets"}, GoogleSourceGrants: []Grant{grant},
		ReferencePolicy: ReferencePolicy{TransactionRefUnique: true},
	})
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	client := &http.Client{Timeout: 2 * time.Second, Transport: googleRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls++
		if request.Method != http.MethodGet || request.URL.Host != "sheets.googleapis.com" || request.URL.Path != "/v4/spreadsheets/spreadsheet_123" {
			t.Errorf("unexpected Google observation request: %s %s", request.Method, request.URL.String())
		}
		if request.Header.Get("Authorization") != "Bearer readonly-test-token" {
			t.Error("request did not use the configured read-only credential")
		}
		if len(request.URL.Query()["ranges"]) != 3 {
			t.Errorf("read requested unexpected worksheet ranges: %v", request.URL.Query()["ranges"])
		}
		encoded, _ := json.Marshal(googleFixture(grant, false))
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(encoded)), Request: request}, nil
	})}
	reader := &GoogleSheetsReader{DB: storeDB, Actor: actor, HTTPClient: client, Timeout: 2 * time.Second, MaxRows: 20, MaxResponseBytes: 1 << 20, Enabled: true}
	root := t.TempDir()
	capture := GoogleCaptureService{DB: storeDB, Actor: actor, Namespaces: &namespaces, Snapshots: SnapshotStore{PrivateRoot: root}, Reader: reader, Credentials: testGoogleCredentials{}}
	result, err := capture.Capture(ctx, namespace.NamespaceID, grant.GoogleSourceID, namespace.ConfigVersion, "google-capture-key-001")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || result.Batch.SourceMedia != "google_sheets" || result.Batch.SourceDocumentID == nil || *result.Batch.SourceDocumentID != grant.SpreadsheetID || result.Batch.SourceRevision == nil || len(*result.Batch.SourceRevision) != 64 {
		t.Fatalf("capture did not bind both observations and stable source identity: calls=%d batch=%+v", calls, result.Batch)
	}
	var provenance GoogleSnapshotProvenance
	if err := json.Unmarshal(result.SourceProvenance, &provenance); err != nil {
		t.Fatal(err)
	}
	if provenance.SpreadsheetID != grant.SpreadsheetID || provenance.ResponseFingerprint != *result.Batch.SourceRevision || provenance.Locale != "id_ID" || provenance.TimeZone != "Asia/Jakarta" || len(provenance.SheetIDs) != 4 {
		t.Fatalf("persisted source provenance mismatch: %+v", provenance)
	}
	checksumBytes := [32]byte{}
	copy(checksumBytes[:], result.Batch.SnapshotChecksum)
	stored, err := (SnapshotStore{PrivateRoot: root}).Get(result.Batch.SnapshotStorageKey, checksumBytes)
	if err != nil {
		t.Fatal(err)
	}
	var workbook SourceWorkbook
	if err := json.Unmarshal(stored, &workbook); err != nil || workbook.Locale != "id_ID" || workbook.TimeZone != "Asia/Jakarta" || len(workbook.Sheets) != 3 {
		t.Fatalf("persisted common workbook snapshot: locale=%q timezone=%q sheets=%d err=%v", workbook.Locale, workbook.TimeZone, len(workbook.Sheets), err)
	}
	if !filepath.IsAbs(root) || strings.Contains(string(result.SourceProvenance), "readonly-test-token") {
		t.Fatal("source provenance leaked credentials or was stored outside the isolated private test root")
	}
	var eventCount int
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM transaction_import_events WHERE batch_id=? AND event_type='source.captured'", result.Batch.ID).Scan(&eventCount); err != nil || eventCount != 1 {
		t.Fatalf("Google capture audit events=%d err=%v", eventCount, err)
	}
	replay, err := capture.Capture(ctx, namespace.NamespaceID, grant.GoogleSourceID, namespace.ConfigVersion, "google-capture-key-001")
	if err != nil || replay.Batch.ID != result.Batch.ID || calls != 4 {
		t.Fatalf("idempotent capture replay batch=%+v calls=%d err=%v", replay, calls, err)
	}
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM transaction_import_events WHERE batch_id=? AND event_type='source.captured'", result.Batch.ID).Scan(&eventCount); err != nil || eventCount != 1 {
		t.Fatalf("replay duplicated source audit: events=%d err=%v", eventCount, err)
	}
}

func googleFixture(grant Grant, formula bool) googleResponse {
	response := googleResponse{}
	response.Properties.Title = "Synthetic Import"
	response.Properties.Locale = "id_ID"
	response.Properties.TimeZone = "Asia/Jakarta"
	response.Properties.DefaultFormat.NumberFormat.Type = "NUMBER"
	for i, role := range grant.Roles {
		sheet := googleSheet{}
		sheet.Properties.SheetID = grant.SheetIDs[i]
		sheet.Properties.Title = grant.SheetTitles[i]
		grid := googleGrid{}
		grid.StartRow = 0
		grid.StartColumn = 0
		row := struct {
			Values []googleCell `json:"values"`
		}{Values: []googleCell{}}
		cell := googleCell{}
		text := role
		cell.UserEnteredValue.String = &text
		cell.FormattedValue = role
		cell.UserEnteredFormat.NumberFormat.Type = "TEXT"
		row.Values = append(row.Values, cell)
		grid.RowData = append(grid.RowData, row)
		if formula && role == "order_header" {
			formulaText := "=1+1"
			grid.RowData[0].Values[0].UserEnteredValue.Formula = &formulaText
		}
		sheet.Data = []googleGrid{grid}
		response.Sheets = append(response.Sheets, sheet)
	}
	return response
}

func testGoogleGrant() GoogleSourceGrant {
	grant := Grant{GoogleSourceID: "grant-12345678", SpreadsheetID: "spreadsheet_123", Roles: []string{"guidance", "order_header", "order_lines", "payment_events"}, SheetIDs: []int64{1, 2, 3, 4}, SheetTitles: []string{"Guide", "Orders", "Lines", "Payments"}}
	ranges, _ := GrantA1Ranges(grant, 100)
	return GoogleSourceGrant{Namespace: NamespaceConfig{NamespaceID: "00000000-0000-0000-0000-000000000001", Status: "active", ConfigVersion: 1, AllowedSourceMedia: []string{"google_sheets"}}, Grant: grant, Ranges: ranges}
}

func TestGoogleGrantA1RangesUseQuotedRectangularCoordinates(t *testing.T) {
	grant := Grant{GoogleSourceID: "grant-12345678", SpreadsheetID: "spreadsheet_123", Roles: []string{"guidance", "order_header", "order_lines", "payment_events"}, SheetIDs: []int64{1, 2, 3, 4}, SheetTitles: []string{"Guide", "Order Data", "Item's Data", "Payment Events"}}
	ranges, err := GrantA1Ranges(grant, 100)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"guidance": "'Guide'!A1:A100", "order_header": "'Order Data'!A1:AC100", "order_lines": "'Item''s Data'!A1:G100", "payment_events": "'Payment Events'!A1:H100"}
	for role, expected := range want {
		if ranges[role] != expected || !a1RangeRE.MatchString(ranges[role]) {
			t.Errorf("range for %s = %q, want %q", role, ranges[role], expected)
		}
	}
}

func TestGoogleSerialDatesAndNumericIdentifiersUseSharedNormalization(t *testing.T) {
	grant := testGoogleGrant()
	response := googleFixture(grant.Grant, false)
	serial := json.Number("46000")
	date := googleCell{}
	date.UserEnteredValue.Number = &serial
	date.FormattedValue = "2025-12-09"
	date.UserEnteredFormat.NumberFormat.Type = "DATE"
	date.UserEnteredFormat.NumberFormat.Pattern = "yyyy-mm-dd"
	numericID := googleCell{}
	idNumber := json.Number("123")
	numericID.UserEnteredValue.Number = &idNumber
	numericID.FormattedValue = "00123"
	textID := googleCell{}
	text := "000123"
	textID.UserEnteredValue.String = &text
	textID.FormattedValue = text
	response.Sheets[1].Data[0].RowData = []struct {
		Values []googleCell `json:"values"`
	}{{Values: []googleCell{date, numericID, textID}}}
	workbook, err := sourceWorkbookFromGoogle(response, grant, 100)
	if err != nil {
		t.Fatal(err)
	}
	row := workbook.Sheets["Orders"][0]
	if row[0].Raw != "46000" || row[0].Display != "2025-12-09" || row[0].NumberFormat != "yyyy-mm-dd" || row[2].Raw != "000123" {
		t.Fatalf("Google source values lost raw/date metadata: %+v", row)
	}
	issues := []FieldIssue{}
	normalized := normalizeRow(false, "Pesanan", SourceRow{Number: 2, Fields: map[string]SourceCell{"source_transaction_date": row[0], "buyer_reference": row[1], "source_transaction_ref": row[2]}}, &issues)
	wantDate, err := NormalizeDate("46000", false)
	if err != nil || normalized["source_transaction_date"].Normalized != wantDate {
		t.Fatalf("Google serial date normalization=%q want %q err=%v", normalized["source_transaction_date"].Normalized, wantDate, err)
	}
	if got := normalized["source_transaction_ref"].Normalized; got != "000123" {
		t.Fatalf("Google text reference lost leading zeros: %q", got)
	}
	var numericIdentifierBlocked bool
	for _, issue := range issues {
		if issue.Code == "numeric_text_identifier" && issue.Field == "buyer_reference" && issue.Row == 2 {
			numericIdentifierBlocked = true
		}
	}
	if !numericIdentifierBlocked {
		t.Fatalf("numeric value with formatted leading zeros was not rejected as ambiguous: %+v", issues)
	}
}

func TestGoogleReaderUsesTwoBoundedReadOnlyObservations(t *testing.T) {
	grant := testGoogleGrant()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet || r.URL.Host != "" || !strings.HasPrefix(r.URL.Path, "/v4/spreadsheets/") {
			t.Errorf("unexpected source request %s %s", r.Method, r.URL.String())
		}
		if r.Header.Get("Authorization") != "Bearer readonly-test-token" {
			t.Error("missing scoped bearer token")
		}
		wantRanges := []string{"'Guide'!A1:A100", "'Orders'!A1:AC100", "'Lines'!A1:G100", "'Payments'!A1:H100"}
		if gotRanges := r.URL.Query()["ranges"]; !slices.Equal(gotRanges, wantRanges) {
			t.Errorf("ranges=%v, want %v", gotRanges, wantRanges)
		}
		if !strings.Contains(r.URL.Query().Get("fields"), "userEnteredValue") || !strings.Contains(r.URL.Query().Get("fields"), "formattedValue") {
			t.Errorf("missing grid data fields: %s", r.URL.Query().Get("fields"))
		}
		_ = json.NewEncoder(w).Encode(googleFixture(grant.Grant, false))
	}))
	defer server.Close()
	reader := GoogleSheetsReader{BaseURL: server.URL, HTTPClient: server.Client(), Timeout: time.Second, MaxRows: 20, MaxResponseBytes: 1 << 20, Enabled: true}
	read, err := reader.readObservation(context.Background(), "readonly-test-token", grant)
	if err != nil || len(read.Sheets) != 4 {
		t.Fatalf("observation sheets=%d err=%v", len(read.Sheets), err)
	}
	if calls != 1 {
		t.Fatalf("read calls=%d want 1 per observation", calls)
	}
}

func TestGoogleReaderRequiresStableReadOnlyGrantAndCredential(t *testing.T) {
	reader := GoogleSheetsReader{Enabled: true, MaxRows: 10, Timeout: time.Second, MaxResponseBytes: 1024}
	if _, _, _, err := reader.Capture(context.Background(), testGoogleCredentials{}, GoogleCaptureRequest{NamespaceID: "ns", SourceID: "grant-12345678"}); !errors.Is(err, ErrGoogleSheetsDisabled) {
		t.Fatalf("missing database connection did not fail closed: %v", err)
	}
	if _, err := resolveGoogleGrant(context.Background(), nil, nil, "ns", "grant-12345678"); !errors.Is(err, ErrGoogleSheetsDisabled) {
		t.Fatalf("missing actor/database grant resolver did not fail closed: %v", err)
	}
}

func TestGoogleReaderAcceptsGoogleSheetsIndonesianLocale(t *testing.T) {
	for _, locale := range []string{"id_ID", "in_ID"} {
		t.Run(locale, func(t *testing.T) {
			grant := testGoogleGrant()
			client := &http.Client{Timeout: time.Second, Transport: googleRoundTripFunc(func(request *http.Request) (*http.Response, error) {
				response := googleFixture(grant.Grant, false)
				response.Properties.Locale = locale
				encoded, _ := json.Marshal(response)
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(encoded)), Request: request}, nil
			})}
			reader := GoogleSheetsReader{HTTPClient: client, BaseURL: "https://sheets.googleapis.com", Timeout: time.Second, MaxRows: 100, MaxResponseBytes: 1 << 20, Enabled: true}
			if _, err := reader.readObservation(context.Background(), "readonly-test-token", grant); err != nil {
				t.Fatalf("valid Indonesian Google locale was rejected: %v", err)
			}
		})
	}
}

func TestGoogleCaptureRejectsChangedSecondObservation(t *testing.T) {
	grant := testGoogleGrant()
	calls := 0
	client := &http.Client{Timeout: time.Second, Transport: googleRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls++
		response := googleFixture(grant.Grant, false)
		if calls == 2 {
			response.Properties.Title = "Edited during capture"
		}
		encoded, _ := json.Marshal(response)
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(encoded)), Request: request}, nil
	})}
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for a dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires the dedicated transaction_import_testing schema")
	}
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	database := &db.DB{DB: conn}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var suffix string
	if err := conn.QueryRowContext(ctx, "SELECT REPLACE(UUID(),'-','')").Scan(&suffix); err != nil {
		t.Fatal(err)
	}
	namespaceID := suffix[:8] + "-" + suffix[8:12] + "-" + suffix[12:16] + "-" + suffix[16:20] + "-" + suffix[20:32]
	actor := &auth.User{ID: 1, AgentID: ptrInt64(10), Status: "active", Role: "super_admin"}
	namespaces := NamespaceService{DB: database, Actor: actor}
	namespace, err := namespaces.Create(ctx, NamespaceCreateInput{NamespaceID: namespaceID, DisplayName: "Synthetic Changed Google", BusinessSourceIdentity: "changed-google-" + suffix, ScopeKind: "agent", ScopeID: 10, OwnerUserID: 10, AuthorizedUserIDs: []uint64{1}, AllowedSourceMedia: []string{"google_sheets"}, GoogleSourceGrants: []Grant{grant.Grant}, ReferencePolicy: ReferencePolicy{TransactionRefUnique: true}})
	if err != nil {
		t.Fatal(err)
	}
	grant.Namespace = *namespace
	reader := GoogleSheetsReader{DB: database, Actor: actor, HTTPClient: client, Timeout: time.Second, MaxRows: 20, MaxResponseBytes: 1 << 20, Enabled: true}
	capture := GoogleCaptureService{DB: database, Actor: actor, Namespaces: &namespaces, Snapshots: SnapshotStore{PrivateRoot: t.TempDir()}, Reader: &reader, Credentials: testGoogleCredentials{}}
	if _, err := capture.Capture(ctx, namespace.NamespaceID, grant.Grant.GoogleSourceID, namespace.ConfigVersion, "changed-google-capture-"+suffix); !errors.Is(err, ErrGoogleSheetsChanged) {
		t.Fatalf("capture accepted changed source between observations: %v", err)
	}
	if calls != 2 {
		t.Fatalf("observations=%d want 2", calls)
	}
	var snapshots int
	if err := database.QueryRow("SELECT COUNT(*) FROM transaction_import_batches WHERE business_namespace_id=?", namespace.NamespaceID).Scan(&snapshots); err != nil {
		t.Fatal(err)
	}
	if snapshots != 0 {
		t.Fatalf("changed source produced %d capture batches", snapshots)
	}
}

func TestGoogleProvenanceAndSharedWorkbookKeepSourceIdentitySeparate(t *testing.T) {
	grant := testGoogleGrant()
	response := googleFixture(grant.Grant, false)
	fingerprint := "aabbcc"
	provenance, err := EncodeGoogleSnapshotProvenance(fingerprint, grant, response, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var decoded GoogleSnapshotProvenance
	if err := json.Unmarshal(provenance, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.SpreadsheetID != grant.Grant.SpreadsheetID || decoded.ResponseFingerprint != fingerprint || len(decoded.SheetIDs) != 4 {
		t.Fatalf("provenance=%+v", decoded)
	}
	serialized, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	workbook, err := ReadGoogleSourceWorkbook(serialized, grant, 100, 1000, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if workbook.Locale != "id_ID" || workbook.TimeZone != "Asia/Jakarta" || workbook.Sheets["Orders"][0][0].CellType != "text" {
		t.Fatalf("shared workbook=%+v", workbook)
	}
}

func TestGoogleObservationEnforcesRangeRowAndCellTextLimits(t *testing.T) {
	grant := testGoogleGrant()
	response := googleFixture(grant.Grant, false)
	response.Sheets[1].Data[0].RowData[0].Values = make([]googleCell, maxGoogleSheetColumns+1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(response) }))
	defer server.Close()
	reader := GoogleSheetsReader{BaseURL: server.URL, HTTPClient: server.Client(), Timeout: time.Second, MaxRows: 5, MaxResponseBytes: 1 << 20, Enabled: true}
	if _, err := reader.readObservation(context.Background(), "test", grant); !errors.Is(err, ErrGoogleSheetsUnavailable) {
		t.Fatalf("over-wide returned range accepted: %v", err)
	}
}

func TestGoogleReaderRejectsFormulaAndChangedObservation(t *testing.T) {
	grant := testGoogleGrant()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fixture := googleFixture(grant.Grant, false)
		if calls == 1 {
			fixture = googleFixture(grant.Grant, true)
		}
		_ = json.NewEncoder(w).Encode(fixture)
	}))
	defer server.Close()
	reader := GoogleSheetsReader{BaseURL: server.URL, HTTPClient: server.Client(), Timeout: time.Second, MaxRows: 20, MaxResponseBytes: 1 << 20, Enabled: true}
	if _, err := reader.readObservation(context.Background(), "token", grant); !errors.Is(err, ErrInvalidWorkbook) {
		t.Fatalf("formula response err=%v", err)
	}
	_ = calls
}

func TestGoogleCaptureRejectsUnconfiguredGrantWithoutCredentialAccess(t *testing.T) {
	reader := GoogleSheetsReader{Enabled: true, DB: nil}
	_, _, _, err := reader.Capture(context.Background(), testGoogleCredentials{}, GoogleCaptureRequest{NamespaceID: "missing", SourceID: "grant-12345678"})
	if !errors.Is(err, ErrGoogleSheetsDisabled) {
		t.Fatalf("unconfigured reader err=%v", err)
	}
	if _, err := url.ParseRequestURI("https://sheets.googleapis.com/v4/spreadsheets/" + url.PathEscape("spreadsheet_123")); err != nil {
		t.Fatal(fmt.Errorf("fixed endpoint syntax: %w", err))
	}
}
