package reporting

import (
	"reflect"
	"testing"
)

// TestCommissionRolesForNewRole pins ODL-KKS-009: Korsal Kurir Sub sees the sales ledger like a Korsal and
// the courier ledger like a Sales Kurir Sub, and nothing more. A "korsal" ledger role does not exist in the
// commissions table, so returning anything beyond sales/courier would fabricate an entitlement.
func TestCommissionRolesForNewRole(t *testing.T) {
	if got := CommissionRoles("korsal-kurir-sub"); !reflect.DeepEqual(got, []string{"sales", "courier"}) {
		t.Errorf("CommissionRoles(korsal-kurir-sub) = %v, want [sales courier]", got)
	}
	// Existing roles must not drift.
	if got := CommissionRoles("korsal"); !reflect.DeepEqual(got, []string{"sales"}) {
		t.Errorf("CommissionRoles(korsal) = %v, want [sales]", got)
	}
	if got := CommissionRoles("sales-kurir-sub"); !reflect.DeepEqual(got, []string{"sales", "courier"}) {
		t.Errorf("CommissionRoles(sales-kurir-sub) = %v, want [sales courier]", got)
	}
	if got := CommissionRoles("konsumen"); got != nil {
		t.Errorf("CommissionRoles(konsumen) = %v, want nil", got)
	}
}
