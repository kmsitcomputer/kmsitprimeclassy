package api

import (
	"database/sql"
	"testing"
)

func TestReturnStockTargetUsesExclusiveVariationTarget(t *testing.T) {
	productID := sql.NullInt64{Int64: 22, Valid: true}
	variationID := sql.NullInt64{Int64: 5, Valid: true}

	gotProduct, gotVariation := returnStockTarget(productID, variationID)
	if gotProduct != nil || gotVariation != int64(5) {
		t.Fatalf("variation target = (%#v, %#v), want (nil, int64(5))", gotProduct, gotVariation)
	}
}

func TestReturnStockTargetUsesProductWhenNoVariation(t *testing.T) {
	gotProduct, gotVariation := returnStockTarget(sql.NullInt64{Int64: 22, Valid: true}, sql.NullInt64{})
	if gotProduct != int64(22) || gotVariation != nil {
		t.Fatalf("product target = (%#v, %#v), want (int64(22), nil)", gotProduct, gotVariation)
	}
}
