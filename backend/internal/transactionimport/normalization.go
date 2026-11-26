package transactionimport

import (
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

type ContractError struct {
	Code  string
	Field string
}

func (e *ContractError) Error() string { return "import data contract violation: " + e.Code }

func ValidateOrderContract(order NormalizedOrder, invoiceFallbackAllowed bool) error {
	fields := order.Fields
	if strings.TrimSpace(fields["source_transaction_ref"].Normalized) == "" {
		if !invoiceFallbackAllowed || strings.TrimSpace(fields["source_invoice_ref"].Normalized) == "" {
			return &ContractError{Code: "identity_reference_missing", Field: "source_transaction_ref"}
		}
	}
	if len(order.Details) == 0 {
		return &ContractError{Code: "order_detail_missing", Field: "items"}
	}
	if !invoiceFallbackAllowed && strings.TrimSpace(fields["source_invoice_ref"].Normalized) == "" && strings.TrimSpace(fields["source_transaction_ref"].Normalized) == "" {
		return &ContractError{Code: "identity_reference_missing", Field: "source_transaction_ref"}
	}
	for _, line := range order.Details {
		quantity, err := strconv.ParseUint(line["quantity"].Normalized, 10, 32)
		if err != nil || quantity == 0 {
			return &ContractError{Code: "quantity_invalid", Field: "quantity"}
		}
	}
	return ValidateDeclaredPayments(order)
}

func ValidateDeclaredPayments(order NormalizedOrder) error {
	if len(order.Payments) == 0 {
		return nil
	}
	for _, payment := range order.Payments {
		typ := NormalizeEventType(payment["event_type"].Normalized)
		amount, ok := new(big.Rat).SetString(payment["amount"].Normalized)
		if !ok || amount.Sign() <= 0 {
			return &ContractError{Code: "payment_amount_invalid", Field: "amount"}
		}
		if typ != "initial_payment" && typ != "down_payment" && typ != "installment" && typ != "settlement" && typ != "additional_payment" && typ != "cod_collection" {
			return &ContractError{Code: "payment_event_type_invalid", Field: "event_type"}
		}
		_ = amount // Declarations are preserved; canonical payment truth is verified separately.
	}
	return nil
}

// NormalizeEventType applies only the approved template's explicit display aliases;
// arbitrary/fuzzy source labels remain invalid.
func NormalizeEventType(value string) string {
	switch strings.TrimSpace(value) {
	case "Pembayaran Awal":
		return "initial_payment"
	case "Uang Muka (DP)":
		return "down_payment"
	case "Cicilan":
		return "installment"
	case "Pelunasan":
		return "settlement"
	case "Pembayaran Tambahan":
		return "additional_payment"
	case "Penagihan COD":
		return "cod_collection"
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

// NormalizeBuyerType accepts only the exact display labels and technical
// aliases defined by the approved canonical field contract.
func NormalizeBuyerType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "konsumen", "consumer", "konsumen (primeclassy)":
		return "consumer"
	case "pelanggan crm", "crm", "crm_customer":
		return "crm"
	default:
		return "unsupported"
	}
}

func NormalizeTargetState(field, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	lookup := map[string]map[string]string{
		"target_order_status":    {"diterima": "diterima", "diproses": "diproses", "dikirim": "dikirim", "terkirim": "terkirim", "dibatalkan": "dibatalkan", "pengembalian": "pengembalian", "dana kembali": "kembali"},
		"target_payment_status":  {"belum dibayar": "unpaid", "unpaid": "unpaid", "menunggu verifikasi": "pending_verification", "pending_verification": "pending_verification", "dibayar sebagian": "partially_paid", "partially_paid": "partially_paid", "lunas": "paid", "paid": "paid", "rejected": "rejected", "ditolak": "rejected"},
		"target_shipment_status": {"menunggu proses": "pending", "pending": "pending", "dikirim": "in_transit", "in_transit": "in_transit", "terkirim": "delivered", "delivered": "delivered"},
	}
	if canonical := lookup[field][strings.ToLower(value)]; canonical != "" {
		return canonical
	}
	return "unsupported"
}

func EncodePaymentDeclarations(order NormalizedOrder) ([]byte, error) {
	if err := ValidateDeclaredPayments(order); err != nil {
		return nil, err
	}
	declarations := make([]map[string]string, 0, len(order.Payments))
	for _, event := range order.Payments {
		declarations = append(declarations, map[string]string{
			"source_payment_ref":  event["source_payment_ref"].Normalized,
			"event_type":          event["event_type"].Normalized,
			"payment_method":      event["payment_method"].Normalized,
			"declared_amount":     event["amount"].Normalized,
			"declared_event_date": event["declared_event_date"].Normalized,
			"evidence_ref":        event["evidence_ref"].Normalized,
			"source_event_status": event["source_event_status"].Normalized,
		})
	}
	return json.Marshal(declarations)
}

var (
	ErrInvalidDate    = errors.New("invalid import date value")
	ErrInvalidAmount  = errors.New("invalid import amount value")
	ErrInvalidInteger = errors.New("invalid import integer value")
)

var (
	importWIB      = time.FixedZone("WIB", 7*3600)
	serialDecimal  = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)
	moneyDecimal   = regexp.MustCompile(`^-?[0-9]+(?:\.[0-9]+)?$`)
	localizedMoney = regexp.MustCompile(`^-?(?:[0-9]+|[0-9]{1,3}(?:\.[0-9]{3})+),[0-9]+$`)
)

// NormalizeDate interprets an Excel native date serial or a date string as Asia/Jakarta (WIB).
// Returns RFC3339 with +07:00 offset.
func NormalizeDate(raw string, date1904 bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	// Try Excel serial number first.
	if serialDecimal.MatchString(raw) {
		t, err := excelSerialToWIB(raw, date1904, false)
		if err != nil {
			return "", err
		}
		return t.Format(time.RFC3339Nano), nil
	}
	// Try RFC3339 / ISO date time.
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.In(importWIB).Format(time.RFC3339Nano), nil
	}
	// Try date-only YYYY-MM-DD.
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t.Format("2006-01-02"), nil
	}
	// Try dd/mm/yyyy (template display format).
	if t, err := time.Parse("02/01/2006", raw); err == nil {
		return t.Format("2006-01-02"), nil
	}
	return "", ErrInvalidDate
}

// Excel serials describe a local calendar and time, not a UTC instant.
func excelSerialToWIB(raw string, date1904, dateOnly bool) (time.Time, error) {
	if len(raw) > 64 {
		return time.Time{}, ErrInvalidDate
	}
	serial, ok := new(big.Rat).SetString(raw)
	if !ok {
		return time.Time{}, ErrInvalidDate
	}
	fraction := new(big.Int)
	days, _ := new(big.Int).QuoRem(serial.Num(), serial.Denom(), fraction)
	if !days.IsInt64() || days.Int64() > 2958465 {
		return time.Time{}, ErrInvalidDate
	}
	day := int(days.Int64())
	epoch := time.Date(1899, 12, 31, 0, 0, 0, 0, importWIB)
	if date1904 {
		epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, importWIB)
	} else if day == 0 || day == 60 {
		return time.Time{}, ErrInvalidDate // no Gregorian date for these Excel 1900 serials
	} else if day > 60 {
		day-- // skip Excel's fictitious February 29, 1900
	}
	t := epoch.AddDate(0, 0, day)
	if !dateOnly {
		fraction.Mul(fraction, big.NewInt(int64(24*time.Hour)))
		fraction.Add(fraction, new(big.Int).Rsh(serial.Denom(), 1))
		fraction.Quo(fraction, serial.Denom())
		t = t.Add(time.Duration(fraction.Int64()))
	}
	if t.Year() > 9999 {
		return time.Time{}, ErrInvalidDate
	}
	return t, nil
}

// NormalizeAmount parses a decimal IDR amount and returns a 2-decimal string.
func NormalizeAmount(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	// A comma explicitly selects Indonesian formatting. Otherwise a dot
	// is a decimal separator, never a grouping mark in a raw numeric cell.
	if len(raw) <= 64 && localizedMoney.MatchString(raw) {
		raw = strings.ReplaceAll(strings.ReplaceAll(raw, ".", ""), ",", ".")
	}
	return NormalizeMoneyDecimal(raw)
}

func NormalizeCoordinate(raw string, latitude bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	value, ok := new(big.Rat).SetString(raw)
	if !ok || len(raw) > 64 {
		return "", ErrInvalidAmount
	}
	limit := int64(180)
	if latitude {
		limit = 90
	}
	if value.Cmp(new(big.Rat).SetInt64(-limit)) < 0 || value.Cmp(new(big.Rat).SetInt64(limit)) > 0 {
		return "", ErrInvalidAmount
	}
	return value.FloatString(6), nil
}

// NormalizeInteger parses a positive integer preserving leading zeros as a string.
func NormalizeInteger(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !utf8.ValidString(raw) {
		return "", ErrInvalidInteger
	}
	// Validate it's digits only (leading zeros preserved as string).
	for _, r := range raw {
		if r < '0' || r > '9' {
			return "", ErrInvalidInteger
		}
	}
	return raw, nil
}

// NormalizeReference preserves case and leading zeros, applies NFC, rejects whitespace/control chars.
func NormalizeReference(raw string) (string, error) {
	if raw == "" {
		return "", ErrInvalidReference
	}
	if !utf8.ValidString(raw) {
		return "", ErrInvalidReference
	}
	if strings.TrimSpace(raw) != raw {
		return "", ErrInvalidReference
	}
	if strings.ContainsFunc(raw, func(r rune) bool { return r < 32 || r == 127 }) {
		return "", ErrInvalidReference
	}
	ref := norm.NFC.String(raw)
	if len(ref) > 191 {
		return "", ErrInvalidReference
	}
	return ref, nil
}

// NormalizeMoneyDecimal returns a decimal string with exactly 2 fractional digits.
func NormalizeMoneyDecimal(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 64 || !moneyDecimal.MatchString(raw) {
		return "", ErrInvalidAmount
	}
	value, ok := new(big.Rat).SetString(raw)
	if !ok {
		return "", ErrInvalidAmount
	}
	formatted := value.FloatString(2) // decimal rounding, ties away from zero
	if formatted == "-0.00" {
		return "0.00", nil
	}
	return formatted, nil
}

// NormalizeDateOnly normalizes a date-only value to YYYY-MM-DD without timezone conversion.
func NormalizeDateOnly(raw string, date1904 bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if serialDecimal.MatchString(raw) {
		t, err := excelSerialToWIB(raw, date1904, true)
		if err != nil {
			return "", err
		}
		return t.Format("2006-01-02"), nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t.Format("2006-01-02"), nil
	}
	if t, err := time.Parse("02/01/2006", raw); err == nil {
		return t.Format("2006-01-02"), nil
	}
	return "", ErrInvalidDate
}
