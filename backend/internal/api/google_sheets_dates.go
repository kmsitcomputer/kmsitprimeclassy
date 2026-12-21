package api

import (
	"strings"
	"time"
)

// Google Sheets dates. Date columns are sent as native serial numbers (numberValue) with an explicit
// userEnteredFormat.numberFormat so ISNUMBER/YEAR/SUMIFS/pivot grouping work and sorting is chronological.
// A string such as "21/12/2026" is TEXT to Sheets whatever the column looks like, so it must never be sent.
const (
	sheetsDateFormat = "dd/MM/yyyy" // Owner decision: day-month-year only, no time of day, on every date column
)

// sheetsDateKinds maps a dataset field to the Sheets number-format type of its column.
// Instants (created_at / paid_at / delivered_at / earned_at) are stored in UTC and the WIB calendar day is sent;
// delivery_date is a calendar date (requested_delivery_date) and is never shifted.
var sheetsDateKinds = map[string]string{
	"order_date": "DATE", "installment_1_date": "DATE", "settlement_date": "DATE", "delivery_date": "DATE",
	"delivered_at": "DATE", "earned_at": "DATE",
}

// sheetsDateOnlyFields are calendar dates without a time zone.
var sheetsDateOnlyFields = map[string]bool{"delivery_date": true}

// sheetsDateCell is a Google Sheets serial date (days since 1899-12-30 in sheet wall-clock time).
type sheetsDateCell struct{ Serial float64 }

func sheetsDateKind(field string) string { return sheetsDateKinds[field] }

func sheetsDatePattern(string) string { return sheetsDateFormat }

func sheetsWIB() *time.Location {
	if loc, err := time.LoadLocation("Asia/Jakarta"); err == nil {
		return loc
	}
	return time.FixedZone("WIB", 7*60*60)
}

// sheetsDateValue converts a database value to a native date cell. Empty/NULL stays empty (nil).
// ok=false means the value is not a recognisable date; the caller then keeps the original value.
func sheetsDateValue(field string, value any) (cell any, ok bool) {
	if value == nil {
		return nil, true
	}
	var wall time.Time
	switch v := value.(type) {
	case time.Time:
		if v.IsZero() {
			return nil, true
		}
		if sheetsDateOnlyFields[field] {
			wall = time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, time.UTC)
		} else {
			local := v.In(sheetsWIB())
			wall = time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), 0, time.UTC)
		}
	case string:
		text := strings.TrimSpace(v)
		if text == "" || strings.HasPrefix(text, "0000-00-00") {
			return nil, true
		}
		parsed := false
		for _, layout := range []string{"2006-01-02 15:04:05.999999", "2006-01-02 15:04:05", "2006-01-02T15:04:05Z07:00", "2006-01-02"} {
			t, err := time.Parse(layout, text)
			if err != nil {
				continue
			}
			parsed = true
			if layout == "2006-01-02" || sheetsDateOnlyFields[field] {
				wall = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
			} else {
				local := t.In(sheetsWIB()) // database instants are UTC (layouts without zone parse as UTC)
				wall = time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), 0, time.UTC)
			}
			break
		}
		if !parsed {
			return nil, false
		}
	default:
		return nil, false
	}
	epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	seconds := wall.Unix() - epoch.Unix()
	if sheetsDateKind(field) == "DATE" {
		return sheetsDateCell{Serial: float64(seconds / 86400)}, true
	}
	return sheetsDateCell{Serial: float64(seconds) / 86400}, true
}
