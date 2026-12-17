package api

import (
	"io"
	"net/http"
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

func TestCheckoutAddressSearchUsesPhotonAndMapsResults(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api" || r.URL.Query().Get("q") != "Jalan Melati, Menteng, Indonesia" || r.URL.Query().Get("lang") != "en" {
			t.Errorf("unexpected Photon request: %s", r.URL.String())
		}
		_, _ = io.WriteString(w, `{"features":[{"properties":{"name":"Jalan Melati","street":"Jalan Melati","housenumber":"12A","district":"Menteng","city":"Jakarta Pusat","state":"Jakarta","country":"Indonesia","type":"street"},"geometry":{"coordinates":[106.8,-6.2]}}]}`)
	}))
	defer server.Close()
	oldClient := addressGeocoderHTTPClient
	addressGeocoderHTTPClient = server.Client()
	defer func() { addressGeocoderHTTPClient = oldClient }()
	t.Setenv("GEOCODE_SEARCH_PROVIDER", "photon")
	t.Setenv("GEOCODE_SEARCH_BASE_URL", server.URL)
	req := httptest.NewRequest("GET", "/api/v1/checkout/address-search?q=Jalan%20Melati%2C%20Menteng%2C%20Indonesia", nil)
	res := httptest.NewRecorder()
	(&Server{}).handleCheckoutAddressSearch(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"display_name":"Jalan Melati 12A, Menteng, Jakarta Pusat, Jakarta, Indonesia"`) || !strings.Contains(res.Body.String(), `"lat":"-6.2000000"`) || !strings.Contains(res.Body.String(), `"lon":"106.8000000"`) {
		t.Fatalf("Photon response mapping status=%d body=%s", res.Code, res.Body.String())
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
