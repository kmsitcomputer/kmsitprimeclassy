package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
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

func TestNominatimAddressLabelsAllowMissingProvince(t *testing.T) {
	got := nominatimAddressLabels(map[string]any{
		"village": "Menteng", "suburb": "Menteng", "city": "Jakarta Pusat", "postcode": "10310",
	})
	if got["province"] != "" || got["regency"] != "Jakarta Pusat" || got["district"] != "Menteng" || got["village"] != "Menteng" {
		t.Fatalf("unexpected labels for provider response without province: %#v", got)
	}
	if got := geoRegencyCandidates("Jakarta Pusat"); got != [3]string{"jakarta pusat", "kota jakarta pusat", "kabupaten jakarta pusat"} {
		t.Fatalf("unexpected canonical regency candidates: %#v", got)
	}
}

func TestGeocodeLocateResolvesProvinceFromUniqueMasterChain(t *testing.T) {
	envPath := os.Getenv("GO_ENV_FILE")
	if envPath == "" {
		envPath = "../../.env"
	}
	if _, err := os.Stat(envPath); err != nil {
		t.Skip("test database config unavailable")
	}
	cfg, err := config.Load(config.FileGetter(envPath))
	if err != nil {
		t.Fatal(err)
	}
	if !config.IsTestingDatabase(cfg.DB.Database) {
		t.Fatalf("refusing non-test database %q", cfg.DB.Database)
	}
	database, err := db.Open(context.Background(), cfg.DB)
	if err != nil {
		t.Skipf("test database unavailable: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	// The shared test fixture has one canonical Bandung chain. Nominatim returns
	// city=Bandung and omits state/province at some coordinates, while the master
	// stores the regency as "Kota Bandung".
	var count int
	if err := database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM villages WHERE id='32730101' AND name='Sukawarna'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Skip("canonical geocode fixture is not seeded")
	}
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reverse" {
			t.Errorf("unexpected reverse-geocode path: %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"address":{"village":"Sukawarna","suburb":"Sukajadi","city":"Bandung","postcode":"40162"}}`)
	}))
	defer provider.Close()
	oldClient := reverseGeocoderHTTPClient
	reverseGeocoderHTTPClient = provider.Client()
	t.Cleanup(func() { reverseGeocoderHTTPClient = oldClient })
	t.Setenv("GEOCODE_PROVIDER", "nominatim")
	t.Setenv("GEOCODE_BASE_URL", provider.URL)
	server := &Server{database: database}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/checkout/geocode", strings.NewReader(`{"latitude":-6.9,"longitude":107.6}`))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	server.handleCheckoutGeocode(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("geocode endpoint status=%d body=%s", res.Code, res.Body.String())
	}
	var envelope struct {
		Data struct {
			Matched bool           `json:"matched"`
			Result  map[string]any `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if !envelope.Data.Matched || envelope.Data.Result == nil {
		t.Fatalf("expected canonical region match without provider province, got %s", res.Body.String())
	}
	for key, want := range map[string]string{"province_id": "32", "regency_id": "3273", "district_id": "327301", "village_id": "32730101", "postal_code": "40162"} {
		if envelope.Data.Result[key] != want {
			t.Errorf("%s=%v want %s; result=%s", key, envelope.Data.Result[key], want, res.Body.String())
		}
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
