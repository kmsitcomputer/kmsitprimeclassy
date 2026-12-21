package inventory_test

import (
	"context"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/inventory"
)

// A legacy-only product (no warehouse row) must show the same sellable figure on the warehouse card as the
// canonical projection used by the catalog/checkout/stock list; a warehouse-authoritative product is unchanged.
func TestStockCardsAgreeWithCanonicalSellableForLegacyOnlyTargets(t *testing.T) {
	d := openTestDB(t)
	resetReservations(t, d)
	ctx := context.Background()

	res, err := inventory.StockCards(ctx, d, 10, "", 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	byProduct := map[int64]inventory.StockCard{}
	for _, c := range res.Cards {
		if id, ok := c.ProductID.(int64); ok {
			byProduct[id] = c
		}
	}
	// product 3: legacy-only — 25 on hand, 3 reserved.
	legacy, ok := byProduct[3]
	if !ok {
		t.Fatal("product 3 card missing")
	}
	canon, err := inventory.ForProduct(ctx, d, 10, 3)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Sellable != canon.Available || legacy.Sellable != 22 || legacy.Transit != 25 || legacy.Reserved != 3 {
		t.Fatalf("legacy card = transit %d reserved %d sellable %d; canonical available %d; want 25/3/22",
			legacy.Transit, legacy.Reserved, legacy.Sellable, canon.Available)
	}
	// variation 2: warehouse-authoritative (transit 9) — untouched by the legacy projection.
	var v2 *inventory.StockCard
	for i := range res.Cards {
		if id, ok := res.Cards[i].ProductVariationID.(int64); ok && id == 2 {
			v2 = &res.Cards[i]
		}
	}
	if v2 == nil {
		t.Fatal("variation 2 card missing")
	}
	canonV, _ := inventory.ForVariation(ctx, d, 10, 2)
	if v2.Sellable != canonV.Available || v2.Transit != 9 {
		t.Fatalf("warehouse variation card = %+v; canonical %+v", *v2, canonV)
	}
}
