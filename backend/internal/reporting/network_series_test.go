package reporting

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTransactionSeriesBoundsUseJakartaAndDefaultToFourteenDays(t *testing.T) {
	from, to, err := transactionSeriesBounds(url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	if got := int(to.Sub(from).Hours() / 24); got != 13 {
		t.Fatalf("range = %d days, want 13 day difference", got)
	}
	if from.Location().String() != "Asia/Jakarta" {
		t.Fatalf("location = %s", from.Location())
	}
}

func TestTransactionSeriesBoundsRejectInvalidOrExcessiveRanges(t *testing.T) {
	for _, q := range []url.Values{
		{"from": {"not-a-date"}},
		{"from": {"2026-12-10"}, "to": {"2026-12-01"}},
		{"from": {"2020-01-01"}, "to": {"2026-01-01"}},
	} {
		if _, _, err := transactionSeriesBounds(q); err == nil {
			t.Fatalf("expected validation error for %v", q)
		}
	}
}

func TestNetworkTransactionOrderQueryKeepsExistingRoleScopesAndFilters(t *testing.T) {
	agentID := int64(17)
	actor := Actor{ID: 42, Role: "korsal", AgentID: &agentID}
	query, args, err := networkTransactionOrderQuery(actor, url.Values{"from": {"2026-12-01"}, "to": {"2026-12-04"}, "status": {"dikirim"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"o.agent_id = ?", "END = ?", "o.created_at >= ?", "o.created_at < ?", "o.status = ?"} {
		if !strings.Contains(query, want) {
			t.Errorf("query missing %q", want)
		}
	}
	wantArgs := []any{agentID, actor.ID, "2026-11-30 17:00:00", "2026-12-04 17:00:00", "dikirim"}
	if len(args) != len(wantArgs) {
		t.Fatalf("args = %#v, want %#v", args, wantArgs)
	}
	for i := range args {
		if args[i] != wantArgs[i] {
			t.Errorf("args[%d] = %#v, want %#v", i, args[i], wantArgs[i])
		}
	}
}

func TestTransactionSeriesBoundsLeapDate(t *testing.T) {
	from, to, err := transactionSeriesBounds(url.Values{"from": {"2024-02-29"}, "to": {"2024-02-29"}})
	if err != nil {
		t.Fatal(err)
	}
	if from.Format(time.DateOnly) != "2024-02-29" || to.Format(time.DateOnly) != "2024-02-29" {
		t.Fatalf("bounds = %s..%s", from, to)
	}
}

func TestNetworkTransactionSeriesOrderQueryKeepsOperationalScopesCountOnly(t *testing.T) {
	agentID := int64(19)
	for _, role := range []string{"gudang", "koordinator-kurir"} {
		query, _, financial, err := networkTransactionSeriesOrderQuery(Actor{ID: 7, Role: role, AgentID: &agentID}, url.Values{})
		if err != nil || financial {
			t.Fatalf("%s query: financial=%v err=%v", role, financial, err)
		}
		if !strings.Contains(query, "o.agent_id=?") {
			t.Errorf("%s query is missing branch scope", role)
		}
	}
	query, _, financial, err := networkTransactionSeriesOrderQuery(Actor{ID: 7, Role: "konsumen"}, url.Values{})
	if err != nil || financial || !strings.Contains(query, "o.konsumen_id=?") {
		t.Fatalf("consumer query=%q financial=%v err=%v", query, financial, err)
	}
	query, _, financial, err = networkTransactionSeriesOrderQuery(Actor{ID: 7, Role: "kurir", AgentID: &agentID}, url.Values{})
	if err != nil || financial || !strings.Contains(query, "c.user_id=?") {
		t.Fatalf("courier query=%q financial=%v err=%v", query, financial, err)
	}
}

func TestNetworkTransactionLifetimeOrderQueryIgnoresChartFiltersAndKeepsCourierAssignmentScope(t *testing.T) {
	agentID := int64(19)
	query, args, err := networkTransactionLifetimeOrderQuery(Actor{ID: 7, Role: "kurir", AgentID: &agentID}, url.Values{
		"from": {"2026-12-01"}, "to": {"2026-12-10"}, "status": {"dikirim"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"o.agent_id=?", "sh.delivery_mode='standard'", "c.user_id=?"} {
		if !strings.Contains(query, want) {
			t.Errorf("lifetime query missing %q: %s", want, query)
		}
	}
	for _, excluded := range []string{"o.created_at", "i.status=?", "i.status IN"} {
		if strings.Contains(query, excluded) {
			t.Errorf("lifetime query unexpectedly filters on %q: %s", excluded, query)
		}
	}
	if len(args) != 2 || args[0] != agentID || args[1] != int64(7) {
		t.Fatalf("lifetime args = %#v", args)
	}
}

func TestFinanceSummarySeparatesFullOrderValueFromPaidTransactions(t *testing.T) {
	query := financeSummaryOrderAggregateSQL()
	for _, want := range []string{
		"COALESCE(SUM(total_amount), 0)",
		"SUM(CASE WHEN payment_status = 'paid' THEN total_amount ELSE 0 END)",
		"SUM(paid_amount)",
		"SUM(CASE WHEN payment_status = 'partially_paid' THEN",
	} {
		if !strings.Contains(query, want) {
			t.Errorf("Finance summary query missing %q", want)
		}
	}
}
