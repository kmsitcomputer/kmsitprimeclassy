package dispatch

import (
	"net/url"
	"strings"
	"testing"
)

func TestDispatchEligibleOrdersCustomerNameUsesBoundedScopedSearch(t *testing.T) {
	name := strings.Repeat("A", 120)
	where, args := dispatchEligibleOrders(url.Values{"customer_name": []string{name}}, 42)
	if !strings.Contains(where, "o.buyer_name_snapshot LIKE ?") ||
		!strings.Contains(where, "ku.agent_id = o.agent_id") ||
		!strings.Contains(where, "cc.agent_id = o.agent_id") {
		t.Fatalf("customer filter is missing snapshot or branch-scoped customer sources: %s", where)
	}
	if len(args) != 4 {
		t.Fatalf("filter args = %#v, want branch ID and three LIKE patterns", args)
	}
	want := "%" + strings.Repeat("A", 100) + "%"
	for i, arg := range args[1:] {
		if arg != want {
			t.Errorf("LIKE arg %d = %#v, want bounded %q", i, arg, want)
		}
	}
}
