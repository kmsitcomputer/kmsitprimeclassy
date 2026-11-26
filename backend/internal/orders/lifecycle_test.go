package orders

import (
	"reflect"
	"testing"
)

func TestOpenDeliveryRefusalStatusMatrixMatchesCanonicalLifecycle(t *testing.T) {
	placeholders, args := openDeliveryRefusalStatusArgs()
	if placeholders != "?,?,?" || !reflect.DeepEqual(args, []any{"with_courier", "handed_back", "received"}) {
		t.Fatalf("open refusal predicate=%q args=%v", placeholders, args)
	}
}

func TestCanonicalOrderLifecycleTransitionMatrix(t *testing.T) {
	allowed := map[string]map[string]bool{
		"diterima":     {"diproses": true, "dibatalkan": true},
		"diproses":     {"dikirim": true, "dibatalkan": true},
		"dikirim":      {"terkirim": true},
		"terkirim":     {"pengembalian": true},
		"pengembalian": {"kembali": true},
		"dibatalkan":   {},
		"kembali":      {},
	}
	for from, destinations := range allowed {
		for to := range allowed {
			if got, want := canTransition(from, to), destinations[to]; got != want {
				t.Errorf("canTransition(%q, %q)=%v, want %v", from, to, got, want)
			}
		}
		for to := range destinations {
			if !canTransition(from, to) {
				t.Errorf("approved transition %q -> %q is unavailable", from, to)
			}
		}
	}
}

func TestCanonicalProcessingPaymentGate(t *testing.T) {
	tests := []struct {
		name        string
		paymentType string
		status      string
		want        bool
	}{
		{name: "verified DP with manual transfer method", paymentType: "manual_transfer", status: "partially_paid", want: true},
		{name: "verified DP with other non-COD method", paymentType: "bank_transfer", status: "partially_paid", want: true},
		{name: "fully paid transfer", paymentType: "manual_transfer", status: "paid", want: true},
		{name: "COD unpaid", paymentType: "cod", status: "unpaid", want: true},
		{name: "unverified transfer", paymentType: "manual_transfer", status: "pending_verification", want: false},
		{name: "unpaid transfer", paymentType: "manual_transfer", status: "unpaid", want: false},
		{name: "failed transfer", paymentType: "manual_transfer", status: "failed", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := paymentReadyForProcessing(tt.paymentType, tt.status); got != tt.want {
				t.Fatalf("paymentReadyForProcessing(%q, %q) = %v, want %v", tt.paymentType, tt.status, got, tt.want)
			}
		})
	}
}
