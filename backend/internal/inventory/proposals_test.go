package inventory

import (
	"strings"
	"testing"
)

func TestProposalSettlementMutationArgumentsMatchProductAndVariationQueries(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target Target
		id     int64
	}{
		{name: "product", target: ProductTarget(11), id: 11},
		{name: "variation", target: VariationTarget(22), id: 22},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := targetMutationArgs(3, 10, tc.target)
			if len(args) != 3 {
				t.Fatalf("mutation args: got %d want 3", len(args))
			}
			if got, ok := args[2].(int64); !ok || got != tc.id {
				t.Fatalf("target ID arg = %#v, want %d", args[2], tc.id)
			}
			for _, query := range []string{
				`UPDATE warehouse_stocks SET quantity = quantity - ? WHERE agent_id = ? AND ` + targetClauseRaw(tc.target),
				`UPDATE warehouse_stocks SET quantity = quantity + ? WHERE agent_id = ? AND ` + targetClauseRaw(tc.target),
				decrementReservation(tc.target),
			} {
				if got := strings.Count(query, "?"); got != len(args) {
					t.Errorf("query placeholder count %d != mutation arg count %d: %s", got, len(args), query)
				}
			}
		})
	}
}
