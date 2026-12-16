package orders

import (
	"strings"
	"testing"
)

func TestKorsalOrderScopeAlwaysIncludesAgentBoundary(t *testing.T) {
	for _, role := range []string{"korsal", "korsal-kurir-sub"} {
		agentID := int64(7)
		where, args := scopedWhere(RoleScopes{Role: role, UserID: 42, AgentID: &agentID})
		if !strings.Contains(where, "o.agent_id = ? AND (") {
			t.Fatalf("%s scope lacks order Agent boundary: %s", role, where)
		}
		if len(args) != 6 || args[0] != int64(7) || args[1] != int64(42) {
			t.Fatalf("%s scope args = %#v", role, args)
		}
	}
}
