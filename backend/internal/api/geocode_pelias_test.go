package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestExpandAddressAbbreviationsKeepsMeaning(t *testing.T) {
	for in, want := range map[string]string{
		"Jl. Asia Afrika No. 8":       "Jalan Asia Afrika Nomor 8",
		"gg  mawar kp. cibeureum":     "Gang mawar Kampung cibeureum",
		"Perum. Griya Komp. Permata":  "Perumahan Griya Komplek Permata",
		"Kel. Dago Kec. Coblong Kab.": "Kelurahan Dago Kecamatan Coblong Kabupaten",
		"Jalan Kebon Jeruk":           "Jalan Kebon Jeruk",
		"jalan jelambar":              "jalan jelambar", // "jl" inside a word is untouched
	} {
		if got := expandAddressAbbreviations(in); got != want {
			t.Errorf("expand(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseSearchBiasRejectsGarbage(t *testing.T) {
	if b := parseSearchBias("-6.9", "107.6"); !b.Set || b.Lat != -6.9 {
		t.Fatalf("valid bias rejected: %+v", b)
	}
	for _, c := range [][2]string{{"", ""}, {"x", "107"}, {"95", "107"}, {"-6", "181"}} {
		if parseSearchBias(c[0], c[1]).Set {
			t.Errorf("bias %v must be rejected", c)
		}
	}
}

func peliasFixture(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	oldP, oldG := peliasHTTPClient, addressGeocoderHTTPClient
	peliasHTTPClient, addressGeocoderHTTPClient = srv.Client(), srv.Client()
	t.Cleanup(func() { peliasHTTPClient, addressGeocoderHTTPClient = oldP, oldG })
	t.Setenv("GEOCODE_SEARCH_PROVIDER", "pelias")
	t.Setenv("GEOCODE_PELIAS_BASE_URL", srv.URL)
	t.Setenv("GEOCODE_PELIAS_API_KEY", "secret-key-123")
	t.Setenv("GEOCODE_SEARCH_BASE_URL", srv.URL+"/photon")
}

func TestPeliasIsPrimaryWithDocumentedParametersAndBias(t *testing.T) {
	var sawPhoton int32
	peliasFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/photon") {
			atomic.AddInt32(&sawPhoton, 1)
			return
		}
		q := r.URL.Query()
		if r.URL.Path != "/v1/autocomplete" || q.Get("text") != "Jalan Asia Afrika Nomor 8" ||
			q.Get("boundary.country") != "ID" || q.Get("focus.point.lat") != "-6.92100" || q.Get("focus.point.lon") != "107.60700" ||
			q.Get("api_key") != "secret-key-123" || q.Get("size") != "5" {
			t.Errorf("unexpected Pelias request: %s", r.URL.String())
		}
		_, _ = io.WriteString(w, `{"features":[{"properties":{"label":"Jalan Asia Afrika 8, Braga, Bandung, Jawa Barat, Indonesia","layer":"address"},"geometry":{"coordinates":[107.6098,-6.9218]}}]}`)
	})
	req := httptest.NewRequest("GET", "/api/v1/checkout/address-search?q=Jl.%20Asia%20Afrika%20No.%208&lat=-6.921&lon=107.607", nil)
	res := httptest.NewRecorder()
	(&Server{}).handleCheckoutAddressSearch(res, req)
	body := res.Body.String()
	if res.Code != 200 || !strings.Contains(body, "Jalan Asia Afrika 8, Braga, Bandung") || !strings.Contains(body, `"lat":"-6.9218000"`) || !strings.Contains(body, `"type":"address"`) {
		t.Fatalf("Pelias mapping status=%d body=%s", res.Code, body)
	}
	if strings.Contains(body, "secret-key-123") || atomic.LoadInt32(&sawPhoton) != 0 {
		t.Fatalf("key leaked or Photon called although Pelias answered (photon=%d)", sawPhoton)
	}
}

func TestPeliasFailuresFallBackToPhoton(t *testing.T) {
	for name, pelias := range map[string]http.HandlerFunc{
		"503":     func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", 503) },
		"empty":   func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"features":[]}`) },
		"garbage": func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `not json`) },
		"timeout": func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) },
	} {
		t.Run(name, func(t *testing.T) {
			peliasFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/photon") {
					_, _ = io.WriteString(w, `{"features":[{"properties":{"name":"Jalan Fallback `+name+`","city":"Bandung","country":"Indonesia"},"geometry":{"coordinates":[107.6,-6.9]}}]}`)
					return
				}
				pelias(w, r)
			})
			if name == "timeout" {
				peliasHTTPClient = &http.Client{Timeout: 50 * time.Millisecond, Transport: peliasHTTPClient.Transport}
			}
			req := httptest.NewRequest("GET", "/api/v1/checkout/address-search?q=fallback%20"+name+"%20query", nil)
			res := httptest.NewRecorder()
			(&Server{}).handleCheckoutAddressSearch(res, req)
			if res.Code != 200 || !strings.Contains(res.Body.String(), "Jalan Fallback "+name) {
				t.Fatalf("%s: expected Photon fallback result, got %d %s", name, res.Code, res.Body.String())
			}
		})
	}
}

func TestFallbackCanBeDisabled(t *testing.T) {
	peliasFixture(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", 503) })
	t.Setenv("GEOCODE_SEARCH_FALLBACK", "off")
	req := httptest.NewRequest("GET", "/api/v1/checkout/address-search?q=no%20fallback%20please", nil)
	res := httptest.NewRecorder()
	(&Server{}).handleCheckoutAddressSearch(res, req)
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"data":[]`) {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
}
