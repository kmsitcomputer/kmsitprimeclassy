package orders

import (
	"strings"
	"testing"
)

func TestApplyFiltersSalesNameIsAvailableOnlyToAdminAndKorsal(t *testing.T) {
	branchID := int64(42)
	tests := []struct {
		name       string
		role       string
		wantFilter bool
		wantScope  string
	}{
		{name: "admin retains branch scope", role: "admin", wantFilter: true, wantScope: "o.agent_id = ?"},
		{name: "korsal retains network scope", role: "korsal", wantFilter: true, wantScope: "o.korsal_id = ?"},
		{name: "other roles ignore filter", role: "sales", wantFilter: false, wantScope: "o.sales_id = ?"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			where, args := applyFilters(RoleScopes{Role: tt.role, UserID: 9, AgentID: &branchID}, OrderFilter{SalesName: `Rina_100%`})
			if !strings.Contains(where, tt.wantScope) {
				t.Fatalf("scope %q missing from WHERE: %s", tt.wantScope, where)
			}
			gotSalesFilter := strings.Contains(where, "order_sales.name LIKE ?")
			if gotSalesFilter != tt.wantFilter {
				t.Fatalf("sales filter present = %t, want %t; WHERE: %s", gotSalesFilter, tt.wantFilter, where)
			}
			if !tt.wantFilter {
				return
			}
			want := `%Rina\_100\%%`
			if got := args[len(args)-1]; got != want {
				t.Fatalf("sales-name argument = %#v, want %#v", got, want)
			}
		})
	}
}
