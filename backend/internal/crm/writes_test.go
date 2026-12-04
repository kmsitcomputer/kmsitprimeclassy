package crm

import (
	"database/sql"
	"testing"
)

func TestCrmOwnerDoesNotInventMissingOwner(t *testing.T) {
	if owner := crmOwner(278, sql.NullString{}); owner != nil {
		t.Fatalf("missing owner = %#v, want nil", owner)
	}
	owner := crmOwner(278, sql.NullString{String: "Sales Utama", Valid: true})
	got, ok := owner.(map[string]any)
	if !ok || got["id"] != int64(278) || got["name"] != "Sales Utama" {
		t.Fatalf("owner = %#v, want id and current name", owner)
	}
}

func TestCanEditCustomerOwnerEnforcesRoleAndBranchScope(t *testing.T) {
	agentID := int64(10)
	tests := []struct {
		name          string
		actor         Actor
		ownerID       int64
		customerAgent int64
		isDownline    bool
		want          bool
	}{
		{name: "sales edits own customer", actor: Actor{ID: 14, Role: "sales", AgentID: &agentID}, ownerID: 14, customerAgent: 10, want: true},
		{name: "sales cannot edit another owner's customer", actor: Actor{ID: 14, Role: "sales", AgentID: &agentID}, ownerID: 15, customerAgent: 10, want: false},
		{name: "sks edits own customer", actor: Actor{ID: 16, Role: "sales-kurir-sub", AgentID: &agentID}, ownerID: 16, customerAgent: 10, want: true},
		{name: "korsal edits own customer", actor: Actor{ID: 13, Role: "korsal", AgentID: &agentID}, ownerID: 13, customerAgent: 10, want: true},
		{name: "korsal edits downline customer", actor: Actor{ID: 13, Role: "korsal", AgentID: &agentID}, ownerID: 14, customerAgent: 10, isDownline: true, want: true},
		{name: "korsal cannot edit outside branch", actor: Actor{ID: 13, Role: "korsal", AgentID: &agentID}, ownerID: 24, customerAgent: 20, isDownline: true, want: false},
		{name: "korsal cannot edit non-downline customer", actor: Actor{ID: 13, Role: "korsal", AgentID: &agentID}, ownerID: 15, customerAgent: 10, want: false},
		{name: "admin remains read-only", actor: Actor{ID: 11, Role: "admin", AgentID: &agentID}, ownerID: 14, customerAgent: 10, isDownline: true, want: false},
		{name: "unlinked actor denied", actor: Actor{ID: 14, Role: "sales"}, ownerID: 14, customerAgent: 10, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := canEditCustomerOwner(tt.actor, tt.ownerID, tt.customerAgent, tt.isDownline); got != tt.want {
				t.Fatalf("canEditCustomerOwner() = %v, want %v", got, tt.want)
			}
		})
	}
}
