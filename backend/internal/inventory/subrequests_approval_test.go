package inventory

import (
	"database/sql"
	"testing"
)

func TestValidateSubRequestApprovals(t *testing.T) {
	items := []subRequestApprovalTarget{{ID: 11, Quantity: 5}, {ID: 12, Quantity: 3}}
	tests := []struct {
		name      string
		approvals []SubRequestItemApproval
		wantError bool
	}{
		{name: "per-item partial quantities and zero rejection", approvals: []SubRequestItemApproval{{ItemID: 11, Quantity: 2}, {ItemID: 12, Quantity: 0}}},
		{name: "approve requested quantities", approvals: []SubRequestItemApproval{{ItemID: 11, Quantity: 5}, {ItemID: 12, Quantity: 3}}},
		{name: "all items set to zero", approvals: []SubRequestItemApproval{{ItemID: 11, Quantity: 0}, {ItemID: 12, Quantity: 0}}},
		{name: "missing line", approvals: []SubRequestItemApproval{{ItemID: 11, Quantity: 5}}, wantError: true},
		{name: "duplicate line", approvals: []SubRequestItemApproval{{ItemID: 11, Quantity: 2}, {ItemID: 11, Quantity: 3}}, wantError: true},
		{name: "foreign line", approvals: []SubRequestItemApproval{{ItemID: 11, Quantity: 2}, {ItemID: 99, Quantity: 1}}, wantError: true},
		{name: "negative quantity", approvals: []SubRequestItemApproval{{ItemID: 11, Quantity: -1}, {ItemID: 12, Quantity: 1}}, wantError: true},
		{name: "over requested quantity", approvals: []SubRequestItemApproval{{ItemID: 11, Quantity: 6}, {ItemID: 12, Quantity: 1}}, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSubRequestApprovals(items, tt.approvals)
			if (err != nil) != tt.wantError {
				t.Fatalf("validateSubRequestApprovals() error = %v, wantError %v", err, tt.wantError)
			}
		})
	}
}

func TestValidateSubRequestApprovalsRejectsNoLines(t *testing.T) {
	if err := validateSubRequestApprovals(nil, nil); err == nil {
		t.Fatal("expected empty request approvals to be rejected")
	}
}

func TestSubRequestApprovalAdjustmentDetection(t *testing.T) {
	items := []subRequestApprovalTarget{
		{ID: 11, Quantity: 5, ApprovedQuantity: sql.NullInt64{Int64: 2, Valid: true}},
		{ID: 12, Quantity: 3, ApprovedQuantity: sql.NullInt64{Int64: 0, Valid: true}},
	}
	if err := validateSubRequestApprovals(items, []SubRequestItemApproval{{ItemID: 11, Quantity: 4}, {ItemID: 12, Quantity: 0}}); err != nil {
		t.Fatalf("valid adjusted approval rejected: %v", err)
	}
	if got := approvalsForItem([]SubRequestItemApproval{{ItemID: 11, Quantity: 4}}, 11); got != 4 {
		t.Fatalf("approval quantity = %d, want 4", got)
	}
}
