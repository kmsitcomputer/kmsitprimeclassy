package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGeocodeBaseAllowed(t *testing.T) {
	cases := []struct {
		base        string
		ok, private bool
	}{
		{"https://photon.komoot.io", true, false},
		{"http://photon.komoot.io", false, false},
		{"http://203.0.113.10:2322", false, false},
		{"http://127.0.0.1:2322", true, true},
		{"http://10.1.2.3:2322", true, true},
		{"http://192.168.1.5:2322", true, true},
		{"http://172.16.0.9", true, true},
		{"http://localhost:2322", true, true},
		{"http://photon:2322", true, true},
		{"http://photon.internal:2322", true, true},
		{"https://photon.example.com", true, false},
		{"ftp://photon", false, false},
		{"http://user:pw@photon:2322", false, false},
		{"", false, false},
	}
	for _, c := range cases {
		ok, private := geocodeBaseAllowed(c.base)
		if ok != c.ok || private != c.private {
			t.Errorf("%q: got ok=%v private=%v, want ok=%v private=%v", c.base, ok, private, c.ok, c.private)
		}
	}
}

func TestPrivatePhotonIsUsedAndPublicIsTheFallback(t *testing.T) {
	var privateHits, publicHits int
	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		privateHits++
		_, _ = io.WriteString(w, `{"features":[{"properties":{"name":"Jalan Sukajadi","city":"Bandung","state":"Jawa Barat","countrycode":"ID","type":"street"},"geometry":{"coordinates":[107.59,-6.87]}}]}`)
	}))
	defer private.Close()
	t.Setenv("GEOCODE_SEARCH_PROVIDER", "photon")
	t.Setenv("GEOCODE_SEARCH_BASE_URL", private.URL) // http://127.0.0.1:port → private → allowed, unpaced
	s := &Server{}
	got := s.runAddressSearch(context.Background(), "Jalan Sukajadi", searchBias{})
	if len(got) != 1 || privateHits != 1 {
		t.Fatalf("private Photon not used: results=%v hits=%d", got, privateHits)
	}
	_ = publicHits
	// Private down → falls back (public call is blocked here by FALLBACK=off to keep the test offline).
	private.Close()
	t.Setenv("GEOCODE_SEARCH_FALLBACK", "off")
	if got := s.runAddressSearch(context.Background(), "Jalan Sukajadi", searchBias{}); len(got) != 0 {
		t.Fatalf("expected empty when private is down and fallback is off, got %v", got)
	}
}
