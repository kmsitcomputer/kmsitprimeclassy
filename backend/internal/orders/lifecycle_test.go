package orders

import "testing"

func TestPaymentReadyForProcessing(t *testing.T) {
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
