package orders

import "testing"

func TestRenderExposesPerItemRescheduleCapability(t *testing.T) {
	order := &Order{
		ID: 1, OrderNo: "ORD-1", Status: "diproses", PaymentStatus: "unpaid",
		Items: []Item{
			{ID: 11, Status: "diproses", OriginalQuantity: 1, RescheduleAllowed: false},
			{ID: 12, Status: "diproses", OriginalQuantity: 1, RescheduleAllowed: true},
		},
	}
	items := renderItems(order.Items, Viewer{Roles: []string{"admin"}}, true)
	if len(items) != 2 {
		t.Fatalf("rendered items = %#v", items)
	}
	for i, want := range []bool{false, true} {
		item, ok := items[i].(map[string]any)
		if !ok {
			t.Fatalf("item %d has type %T", i, items[i])
		}
		if got := item["reschedule_allowed"]; got != want {
			t.Errorf("item %d reschedule_allowed = %#v, want %v", i, got, want)
		}
	}
}
