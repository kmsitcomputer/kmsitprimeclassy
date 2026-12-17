package api

import (
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestWarehouseOrderFilterSQLOnlyNarrowsWithOperationalFilters(t *testing.T) {
	r := httptest.NewRequest("GET", "/?search=ORD-1&status=dikirim&delivery_date=2026-12-18&province_id=31&regency_id=3171&district_id=317102&village_id=31710201", nil)
	where, args := warehouseOrderFilterSQL(r)
	for _, predicate := range []string{
		"o.order_no LIKE ? OR o.recipient_name_snapshot LIKE ?",
		"EXISTS (SELECT 1 FROM order_items i WHERE i.order_id=o.id AND i.requested_delivery_date=?)",
		"o.province_id=?", "o.regency_id=?", "o.district_id=?", "o.village_id=?", "o.status=?",
	} {
		if !strings.Contains(where, predicate) {
			t.Errorf("filter SQL missing %q: %s", predicate, where)
		}
	}
	if got, want := args, []any{"%ORD-1%", "%ORD-1%", "2026-12-18", "31", "3171", "317102", "31710201", "dikirim"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("filter args = %#v, want %#v", got, want)
	}
}

func TestWarehouseOrderFilterSQLBoundsAndEscapesSearchAndIgnoresInvalidStatus(t *testing.T) {
	longSearch := strings.Repeat("a", 98) + "%_" + strings.Repeat("z", 10)
	r := httptest.NewRequest("GET", "/?search="+url.QueryEscape(longSearch)+"&status=terkirim", nil)
	where, args := warehouseOrderFilterSQL(r)
	if strings.Contains(where, "o.status=?") {
		t.Fatalf("invalid status must not become a warehouse queue filter: %s", where)
	}
	if len(args) != 2 {
		t.Fatalf("search args length = %d, want 2", len(args))
	}
	for _, value := range args {
		search, ok := value.(string)
		if !ok || len(search) != 104 { // 98 ASCII characters, escaped wildcards and LIKE delimiters.
			t.Fatalf("bounded escaped search = %#v, want 104 bytes", value)
		}
		if !strings.Contains(search, `\%\_`) {
			t.Fatalf("wildcards were not escaped: %q", search)
		}
	}
}
