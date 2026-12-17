package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckoutAddressSearchSkipsQueriesBelowMinimumLength(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/v1/checkout/address-search?q=ab", nil)
	res := httptest.NewRecorder()
	(&Server{}).handleCheckoutAddressSearch(res, req)
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"data":[]`) {
		t.Fatalf("short search response status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestNominatimAddressLabelsKeepAdministrativeLevelsDistinct(t *testing.T) {
	got := nominatimAddressLabels(map[string]any{
		"state": "Jawa Barat", "county": "Kabupaten Bandung", "city_district": "Kecamatan Cimenyan",
		"suburb": "Desa Mekarjaya", "postcode": "40100",
	})
	want := map[string]string{
		"province": "Jawa Barat", "regency": "Kabupaten Bandung", "district": "Kecamatan Cimenyan",
		"village": "Desa Mekarjaya", "postal_code": "40100",
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("%s = %q, want %q", key, got[key], value)
		}
	}
}

func TestNominatimAddressLabelsUseProviderKeyVariants(t *testing.T) {
	got := nominatimAddressLabels(map[string]any{
		"province": "Jawa Barat", "city": "Kota Bandung", "district": "Coblong", "village": "Dago",
	})
	if got["province"] != "Jawa Barat" || got["regency"] != "Kota Bandung" || got["district"] != "Coblong" || got["village"] != "Dago" {
		t.Fatalf("unexpected normalized labels: %#v", got)
	}
}

func TestNominatimAddressLabelsBuildEditableStreetAddress(t *testing.T) {
	got := nominatimAddressLabels(map[string]any{"road": "Jalan Melati", "house_number": "12A"})
	if got["address_line"] != "Jalan Melati 12A" {
		t.Fatalf("address_line = %q", got["address_line"])
	}
}

func TestSelfOrderSettingKeyUsesRoleAndRelationship(t *testing.T) {
	cases := []struct {
		ownerIndex int
		role, want string
	}{
		{0, "sales", selfOrderSales}, {0, "sales-kurir-sub", selfOrderSKS},
		{1, "korsal", selfOrderKorsal}, {1, "korsal-kurir-sub", selfOrderKKS},
		{0, "korsal", ""}, {1, "sales", ""},
	}
	for _, tc := range cases {
		if got := selfOrderSettingKey(tc.ownerIndex, tc.role); got != tc.want {
			t.Errorf("selfOrderSettingKey(%d,%q)=%q want %q", tc.ownerIndex, tc.role, got, tc.want)
		}
	}
}
