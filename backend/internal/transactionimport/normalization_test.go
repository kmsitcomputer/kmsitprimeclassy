package transactionimport

import (
	"sort"
	"strings"
	"testing"
)

func TestNormalizeExcelDates(t *testing.T) {
	for _, tc := range []struct {
		serial, timestamp, date string
		date1904                bool
	}{
		{"1", "1900-01-01T00:00:00+07:00", "1900-01-01", false},
		{"59.99999", "1900-02-28T23:59:59.136+07:00", "1900-02-28", false},
		{"61", "1900-03-01T00:00:00+07:00", "1900-03-01", false},
		{"25569.875", "1970-01-01T21:00:00+07:00", "1970-01-01", false},
		{"24107.875", "1970-01-01T21:00:00+07:00", "1970-01-01", true},
		{"0.125", "1904-01-01T03:00:00+07:00", "1904-01-01", true},
	} {
		if got, err := NormalizeDate(tc.serial, tc.date1904); err != nil || got != tc.timestamp {
			t.Errorf("timestamp %s (1904=%v): got %q, %v; want %q", tc.serial, tc.date1904, got, err, tc.timestamp)
		}
		if got, err := NormalizeDateOnly(tc.serial, tc.date1904); err != nil || got != tc.date {
			t.Errorf("date %s (1904=%v): got %q, %v; want %q", tc.serial, tc.date1904, got, err, tc.date)
		}
	}
	for _, raw := range []string{"60", "60.5", "NaN", "Inf", "-1", "2958466"} {
		if _, err := NormalizeDate(raw, false); err != ErrInvalidDate {
			t.Errorf("expected invalid date for %q, got %v", raw, err)
		}
	}
}

func TestNormalizeAmountDecimal(t *testing.T) {
	for raw, want := range map[string]string{
		"1000.50": "1000.50", "1.234,56": "1234.56", "1.005": "1.01", "-1.005": "-1.01",
		"9007199254740993.01": "9007199254740993.01", "-0.001": "0.00", "": "",
	} {
		if got, err := NormalizeAmount(raw); err != nil || got != want {
			t.Errorf("amount %q: got %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"NaN", "Inf", "1.2.3", "1234.00,1", "12,34,5"} {
		if _, err := NormalizeAmount(raw); err != ErrInvalidAmount {
			t.Errorf("expected invalid amount for %q, got %v", raw, err)
		}
	}
}

func TestNormalizeBuyerTypeUsesApprovedExactLabels(t *testing.T) {
	for input, want := range map[string]string{
		"Konsumen": "consumer", "consumer": "consumer", " PELANGGAN CRM ": "crm", "crm_customer": "crm",
	} {
		if got := NormalizeBuyerType(input); got != want {
			t.Errorf("NormalizeBuyerType(%q)=%q want %q", input, got, want)
		}
	}
	for _, input := range []string{"Pelanggan", "CRM account", ""} {
		if got := NormalizeBuyerType(input); got != "unsupported" {
			t.Errorf("NormalizeBuyerType(%q)=%q want unsupported", input, got)
		}
	}
}

func TestNormalizeCoordinateDecimalAndBounds(t *testing.T) {
	for raw, want := range map[string]string{"-6.2": "-6.200000", "106.8166664": "106.816666"} {
		got, err := NormalizeCoordinate(raw, raw[0] == '-')
		if err != nil || got != want {
			t.Fatalf("coordinate %q=%q err=%v want=%q", raw, got, err, want)
		}
	}
	if got, err := NormalizeCoordinate("180", false); err != nil || got != "180.000000" {
		t.Fatalf("longitude edge: %q %v", got, err)
	}
	for _, raw := range []string{"91", "-181", "NaN", "1,2"} {
		if _, err := NormalizeCoordinate(raw, true); err == nil {
			t.Fatalf("accepted invalid latitude %q", raw)
		}
	}
}

func TestNormalizeInvalidValueCatalog(t *testing.T) {
	invalidUTF8 := string([]byte{0xff})
	tests := []struct {
		name string
		call func() error
		want error
	}{
		{"amount exponent", func() error { _, err := NormalizeAmount("1e3"); return err }, ErrInvalidAmount},
		{"amount NaN", func() error { _, err := NormalizeAmount("NaN"); return err }, ErrInvalidAmount},
		{"amount overlong", func() error { _, err := NormalizeAmount(strings.Repeat("1", 65)); return err }, ErrInvalidAmount},
		{"date malformed", func() error { _, err := NormalizeDate("31/02/2025", false); return err }, ErrInvalidDate},
		{"date infinity", func() error { _, err := NormalizeDate("Inf", false); return err }, ErrInvalidDate},
		{"date beyond Excel limit", func() error { _, err := NormalizeDate("2958466", false); return err }, ErrInvalidDate},
		{"date only malformed", func() error { _, err := NormalizeDateOnly("2025-13-01", false); return err }, ErrInvalidDate},
		{"integer decimal", func() error { _, err := NormalizeInteger("1.0"); return err }, ErrInvalidInteger},
		{"integer localized", func() error { _, err := NormalizeInteger("١"); return err }, ErrInvalidInteger},
		{"integer invalid UTF-8", func() error { _, err := NormalizeInteger(invalidUTF8); return err }, ErrInvalidInteger},
		{"reference empty", func() error { _, err := NormalizeReference(""); return err }, ErrInvalidReference},
		{"reference padded", func() error { _, err := NormalizeReference(" ref "); return err }, ErrInvalidReference},
		{"reference newline", func() error { _, err := NormalizeReference("ref\n2"); return err }, ErrInvalidReference},
		{"reference invalid UTF-8", func() error { _, err := NormalizeReference(invalidUTF8); return err }, ErrInvalidReference},
		{"reference too long", func() error { _, err := NormalizeReference(strings.Repeat("x", 192)); return err }, ErrInvalidReference},
		{"latitude out of range", func() error { _, err := NormalizeCoordinate("90.000001", true); return err }, ErrInvalidAmount},
		{"longitude out of range", func() error { _, err := NormalizeCoordinate("-180.000001", false); return err }, ErrInvalidAmount},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); err != tc.want {
				t.Fatalf("got error %v, want %v", err, tc.want)
			}
		})
	}
}

func TestNormalizeRowAppliesCoordinateBoundsAndPrecision(t *testing.T) {
	row := SourceRow{Number: 19, Fields: map[string]SourceCell{
		"latitude":  {Raw: "-6.2087639", Display: "-6.2087639"},
		"longitude": {Raw: "106.8166664", Display: "106.8166664"},
	}}
	issues := []FieldIssue{}
	got := normalizeRow(false, "Pesanan", row, &issues)
	if got["latitude"].Normalized != "-6.208764" || got["longitude"].Normalized != "106.816666" {
		t.Fatalf("coordinates did not use canonical precision: latitude=%q longitude=%q", got["latitude"].Normalized, got["longitude"].Normalized)
	}
	for _, issue := range issues {
		if issue.Field == "latitude" || issue.Field == "longitude" {
			t.Fatalf("valid coordinates generated issue: %+v", issue)
		}
	}

	row.Fields["latitude"] = SourceCell{Raw: "90.000001", Display: "90.000001"}
	row.Fields["longitude"] = SourceCell{Raw: "-180.000001", Display: "-180.000001"}
	issues = nil
	got = normalizeRow(false, "Pesanan", row, &issues)
	if got["latitude"].Normalized != "90.000001" || got["longitude"].Normalized != "-180.000001" {
		t.Fatalf("invalid coordinates were unexpectedly rewritten: latitude=%q longitude=%q", got["latitude"].Normalized, got["longitude"].Normalized)
	}
	coordinateIssues := make(map[string]FieldIssue)
	for _, issue := range issues {
		if issue.Field == "latitude" || issue.Field == "longitude" {
			coordinateIssues[issue.Field] = issue
		}
	}
	if len(coordinateIssues) != 2 || coordinateIssues["latitude"].Code != "invalid_coordinate" || coordinateIssues["longitude"].Code != "invalid_coordinate" || coordinateIssues["latitude"].Row != 19 || coordinateIssues["longitude"].Row != 19 {
		t.Fatalf("invalid coordinate issues lost source row/field validation: %+v", issues)
	}
}

func TestContractFieldNormalizationCoverageAndIssueLocations(t *testing.T) {
	fields := make([]string, 0, len(allContractFields))
	for field := range allContractFields {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	targetFields := map[string]bool{"target_order_status": true, "target_payment_status": true, "target_shipment_status": true}
	for _, field := range fields {
		field := field
		t.Run(field, func(t *testing.T) {
			categoryCount := 0
			for _, category := range []bool{
				field == "buyer_type" || field == "event_type" || targetFields[field],
				dateFields[field], amountFields[field], integerFields[field], referenceFields[field],
				textFields[field] && field != "buyer_type" && field != "event_type" && !targetFields[field], field == "latitude" || field == "longitude",
				!dateFields[field] && !amountFields[field] && !integerFields[field] && !referenceFields[field] && !textFields[field] && field != "buyer_type" && field != "event_type" && !targetFields[field] && field != "latitude" && field != "longitude",
			} {
				if category {
					categoryCount++
				}
			}
			if categoryCount != 1 {
				t.Fatalf("contract field belongs to %d normalization classes", categoryCount)
			}
			if field == "event_type" {
				err := ValidateDeclaredPayments(NormalizedOrder{Payments: []map[string]FieldValue{{"event_type": {Normalized: "malformed"}, "amount": {Normalized: "1"}}}})
				if contractErr, ok := err.(*ContractError); !ok || contractErr.Code != "payment_event_type_invalid" {
					t.Fatalf("invalid event type was not rejected by payment contract: %v", err)
				}
				return
			}

			value, code := "\x01", "control_character"
			switch {
			case field == "buyer_type":
				value, code = "buyer unknown", "buyer_type_unsupported"
			case targetFields[field]:
				value, code = "unknown state", "target_state_unreachable"
			case dateFields[field]:
				value, code = "not-a-date", "invalid_date"
			case amountFields[field]:
				value, code = "NaN", "invalid_amount"
			case integerFields[field]:
				value, code = "1.5", "invalid_integer"
			case referenceFields[field]:
				value, code = "bad\nreference", "invalid_reference"
			case field == "latitude":
				value, code = "91", "invalid_coordinate"
			case field == "longitude":
				value, code = "181", "invalid_coordinate"
			}
			rowNumber := 37
			issues := []FieldIssue{}
			normalizeRow(false, "Pesanan", SourceRow{Number: rowNumber, Fields: map[string]SourceCell{field: {Raw: value, Display: value}}}, &issues)
			for _, issue := range issues {
				if issue.Field == field && issue.Code == code && issue.Row == rowNumber {
					return
				}
			}
			t.Fatalf("expected field issue %s at source row %d; got %+v", code, rowNumber, issues)
		})
	}
}
