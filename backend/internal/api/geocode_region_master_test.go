package api

// Reverse-geocode → canonical region master matching, with same-name regencies/districts/villages across the
// official master (Kota vs Kabupaten Bandung, villages shared by several districts). The provider is a local TLS
// stub; the verdict is the id chain the endpoint returns.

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

func TestGeocodeLocateAgainstFullRegionMaster(t *testing.T) {
	envPath := os.Getenv("GO_ENV_FILE")
	if envPath == "" {
		envPath = "../../.env"
	}
	cfg, err := config.Load(config.FileGetter(envPath))
	if err != nil || !config.IsTestingDatabase(cfg.DB.Database) {
		t.Skip("isolated test database unavailable")
	}
	database, err := db.Open(context.Background(), cfg.DB)
	if err != nil {
		t.Skipf("test database unavailable: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	// Seed the exact official-master rows these cases need (real ids/names from the 2026 master), so the test
	// never depends on which regional data the shared test database happens to hold. Only rows that were not
	// already present are removed afterwards.
	type row struct{ table, id, cols, vals string }
	seed := []row{
		{"provinces", "35", "id, name", "'35','Jawa Timur'"},
		{"regencies", "3204", "id, province_id, name", "'3204','32','Kabupaten Bandung'"},
		{"regencies", "3273", "id, province_id, name", "'3273','32','Kota Bandung'"},
		{"districts", "320429", "id, regency_id, name", "'320429','3204','Ciparay'"},
		{"districts", "320435", "id, regency_id, name", "'320435','3204','Paseh'"},
		{"districts", "327307", "id, regency_id, name", "'327307','3273','Sukajadi'"},
		{"villages", "3204292012", "id, district_id, name", "'3204292012','320429','Babakan'"},
		{"villages", "3204352002", "id, district_id, name", "'3204352002','320435','Cipedes'"},
		{"villages", "3273071001", "id, district_id, name", "'3273071001','327307','Pasteur'"},
		{"regencies", "3217", "id, province_id, name", "'3217','32','Kabupaten Bandung Barat'"},
		{"districts", "321701", "id, regency_id, name", "'321701','3217','Lembang'"},
		{"villages", "3273071002", "id, district_id, name", "'3273071002','327307','Cipedes'"},
	}
	var added []row
	for _, r := range seed {
		var exists int
		_ = database.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+r.table+" WHERE id=?", r.id).Scan(&exists)
		if exists == 0 {
			if _, err := database.ExecContext(context.Background(), "INSERT INTO "+r.table+" ("+r.cols+") VALUES ("+r.vals+")"); err != nil {
				t.Fatalf("seed %s %s: %v", r.table, r.id, err)
			}
			added = append(added, r)
		}
	}
	t.Cleanup(func() {
		for i := len(added) - 1; i >= 0; i-- {
			_, _ = database.ExecContext(context.Background(), "DELETE FROM "+added[i].table+" WHERE id=?", added[i].id)
		}
	})

	cases := []struct {
		name, payload string
		matched       bool
		wantVillage   string
	}{
		// Kota Bandung: provider calls the regency "Bandung"; district + village make it unique.
		{"kota bandung via bare city name", `{"address":{"village":"Pasteur","suburb":"Sukajadi","city":"Bandung","postcode":"40161"}}`, true, "3273071001"},
		// Same bare name, but the district exists only in Kabupaten Bandung → that regency, not Kota.
		{"kabupaten bandung via district", `{"address":{"village":"Babakan","city_district":"Ciparay","county":"Bandung","state":"Jawa Barat"}}`, true, ""},
		// "Cipedes" exists under Paseh (Kabupaten) AND Sukajadi (Kota); with no district the chain is ambiguous.
		{"ambiguous kota/kabupaten is NOT guessed", `{"address":{"village":"Cipedes","county":"Bandung"}}`, false, ""},
		// Province given but wrong for that regency → no match, never a fabricated id.
		{"province contradicts regency", `{"address":{"village":"Pasteur","suburb":"Sukajadi","city":"Bandung","state":"Jawa Timur"}}`, false, ""},
		// OSM often lacks the kelurahan (suburb "DUSUN 1"): district-level match only, village_id stays null.
		{"village unknown, district exact", `{"address":{"suburb":"DUSUN 1","town":"Lembang","county":"Bandung Barat","state":"Jawa Barat"}}`, true, "-"},
		// Nothing exact at any level: no match.
		{"nothing matches", `{"address":{"suburb":"DUSUN 1","town":"Tidak Ada","county":"Bandung Barat","state":"Jawa Barat"}}`, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.payload)
			}))
			defer provider.Close()
			old := reverseGeocoderHTTPClient
			reverseGeocoderHTTPClient = provider.Client()
			t.Cleanup(func() { reverseGeocoderHTTPClient = old })
			t.Setenv("GEOCODE_PROVIDER", "nominatim")
			t.Setenv("GEOCODE_BASE_URL", provider.URL)
			server := &Server{database: database}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/checkout/geocode", strings.NewReader(`{"latitude":-6.9,"longitude":107.6}`))
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			server.handleCheckoutGeocode(res, req)
			var env struct {
				Data struct {
					Matched bool           `json:"matched"`
					Result  map[string]any `json:"result"`
				} `json:"data"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &env); err != nil {
				t.Fatal(err)
			}
			if env.Data.Matched != tc.matched {
				t.Fatalf("matched=%v want %v body=%s", env.Data.Matched, tc.matched, res.Body.String())
			}
			if tc.matched {
				r := env.Data.Result
				if tc.wantVillage == "-" {
					if r["village_id"] != nil || r["district_id"] != "321701" || r["regency_id"] != "3217" || r["province_id"] != "32" {
						t.Fatalf("expected district-level result for Lembang, got %v", r)
					}
					return
				}
				if tc.wantVillage != "" && r["village_id"] != tc.wantVillage {
					t.Fatalf("village_id=%v want %s", r["village_id"], tc.wantVillage)
				}
				// Chain integrity: every id belongs to its parent in the master.
				var ok int
				_ = database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM villages v
					JOIN districts d ON d.id=v.district_id JOIN regencies re ON re.id=d.regency_id
					WHERE v.id=? AND d.id=? AND re.id=? AND re.province_id=?`,
					r["village_id"], r["district_id"], r["regency_id"], r["province_id"]).Scan(&ok)
				if ok != 1 {
					t.Fatalf("returned ids are not one canonical chain: %v", r)
				}
			}
		})
	}
}
