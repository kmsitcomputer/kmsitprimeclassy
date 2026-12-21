package api

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
)

func serialOf(t *testing.T, field string, value any) float64 {
	t.Helper()
	cell, ok := sheetsDateValue(field, value)
	if !ok {
		t.Fatalf("%s %v: not recognised as a date", field, value)
	}
	c, isCell := cell.(sheetsDateCell)
	if !isCell {
		t.Fatalf("%s %v: got %T, want a native date cell", field, value, cell)
	}
	return c.Serial
}

func TestSheetsDateValueIsNativeSerialInWIB(t *testing.T) {
	// 2026-12-21 17:30:00 UTC is 22/12/2026 00:30 in WIB: the order date must follow the Jakarta calendar day.
	if got, want := serialOf(t, "order_date", "2026-12-21 17:30:00"), 46378.0; got != want {
		t.Fatalf("order_date serial = %v, want %v (22/12/2026)", got, want)
	}
	// Same instant as a Go time (what a parseTime driver returns).
	if got := serialOf(t, "order_date", time.Date(2026, 12, 21, 17, 30, 0, 0, time.UTC)); got != 46378 {
		t.Fatalf("time.Time order_date serial = %v, want 46378", got)
	}
	// An early-morning UTC instant stays on the same WIB day.
	if got := serialOf(t, "order_date", "2026-12-21 03:00:00"); got != 46377 {
		t.Fatalf("serial = %v, want 46377 (21/12/2026)", got)
	}
	// delivered_at / earned_at are also date-only (no time of day): 17:30 UTC is 22/12 in WIB.
	if got := serialOf(t, "delivered_at", "2026-12-21 17:30:00"); got != 46378 {
		t.Fatalf("delivered_at serial = %v, want 46378", got)
	}
	if got := serialOf(t, "earned_at", "2026-12-21 03:00:00"); got != 46377 {
		t.Fatalf("earned_at serial = %v, want 46377", got)
	}
	// delivery_date is a calendar date and is never shifted by the time zone.
	if got := serialOf(t, "delivery_date", "2026-12-21"); got != 46377 {
		t.Fatalf("delivery_date serial = %v, want 46377", got)
	}
	if got := serialOf(t, "delivery_date", time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)); got != 46377 {
		t.Fatalf("delivery_date (time) serial = %v, want 46377", got)
	}
}

func TestSheetsDateValueKeepsEmptyEmptyAndBadValuesUntouched(t *testing.T) {
	for _, empty := range []any{nil, "", "   ", "0000-00-00 00:00:00", []byte(nil)} {
		if got := sheetsCellValue("transaction_worksheet", "settlement_date", empty); got != nil && got != "" {
			t.Fatalf("empty %#v became %#v", empty, got)
		}
	}
	if got := sheetsCellValue("transaction_worksheet", "order_date", "bukan tanggal"); got != "bukan tanggal" {
		t.Fatalf("unparseable value must be kept as is, got %#v", got)
	}
	if got := sheetsCellValue("transaction_worksheet", "order_date", []byte("2026-12-21 03:00:00")); got != (sheetsDateCell{Serial: 46377}) {
		t.Fatalf("[]byte datetime = %#v", got)
	}
}

func TestEncodeSheetRowsSendsNumberValueNotString(t *testing.T) {
	rows := encodeSheetRows([][]any{{sheetsDateCell{Serial: 46378}, "x", nil}})
	cells := rows[0]["values"].([]map[string]any)
	entered := cells[0]["userEnteredValue"].(map[string]any)
	if _, isString := entered["stringValue"]; isString || entered["numberValue"] != float64(46378) {
		t.Fatalf("date cell = %#v, want numberValue only", entered)
	}
}

// Every sync (initial, manual, automatic, full, incremental) goes through googleSheetsReplaceAt: the date number
// format must be part of that batch so a later sync can never fall back to TEXT.
func TestGoogleSheetsReplaceAppliesDateNumberFormat(t *testing.T) {
	var requests []map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"stub-token"}`))
		case "/v4/spreadsheets/sheet-id":
			_, _ = w.Write([]byte(`{"properties":{"title":"T"},"sheets":[{"properties":{"sheetId":7,"title":"Laporan C","gridProperties":{"columnCount":4}}}]}`))
		case "/v4/spreadsheets/sheet-id:batchUpdate":
			var payload struct {
				Requests []map[string]any `json:"requests"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			requests = payload.Requests
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	path := writeSheetsTestCredential(t, api.URL, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})))
	server := &Server{cfg: config.Config{GoogleSheets: config.GoogleSheetsConfig{Enabled: true, CredentialsPath: path, Timeout: 2 * time.Second}}}
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(nil))
	rows := [][]any{{"No", "Tanggal Order", "Tanggal Terima"}, {int64(1), sheetsDateCell{Serial: 46378}, sheetsDateCell{Serial: 46377}}}
	if apiErr := server.googleSheetsReplaceAt(req, "sheet-id", "Laporan C", rows, api.URL+"/v4",
		sheetsProtectedConfig{DateColumns: map[int]string{1: "DATE", 2: "DATE"}}); apiErr != nil {
		t.Fatalf("replace failed: %s %s", apiErr.Code, apiErr.Message)
	}
	formats := map[int]map[string]any{}
	for _, request := range requests {
		repeat, ok := request["repeatCell"].(map[string]any)
		if !ok {
			continue
		}
		cell, _ := repeat["cell"].(map[string]any)
		format, _ := cell["userEnteredFormat"].(map[string]any)
		if format == nil {
			continue
		}
		column := int(repeat["range"].(map[string]any)["startColumnIndex"].(float64))
		formats[column] = format["numberFormat"].(map[string]any)
		if repeat["fields"] != "userEnteredFormat.numberFormat" {
			t.Fatalf("format request must touch only the number format, got fields %v", repeat["fields"])
		}
	}
	if formats[1]["type"] != "DATE" || formats[1]["pattern"] != "dd/MM/yyyy" {
		t.Fatalf("column 1 format = %#v", formats[1])
	}
	if formats[2]["type"] != "DATE" || formats[2]["pattern"] != "dd/MM/yyyy" {
		t.Fatalf("column 2 format = %#v", formats[2])
	}
}
