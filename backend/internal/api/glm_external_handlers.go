package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/agentadmin"
	"github.com/kmsitcomputer/primeclassy-go/internal/checkout"
	"github.com/kmsitcomputer/primeclassy-go/internal/httpx"
	"github.com/kmsitcomputer/primeclassy-go/internal/i18n"
	"github.com/kmsitcomputer/primeclassy-go/internal/shipping"
)

var nominatimSearchMu sync.Mutex
var nominatimSearchLast time.Time
var addressGeocoderHTTPClient = &http.Client{Timeout: 5 * time.Second}
var reverseGeocoderHTTPClient = &http.Client{Timeout: 4 * time.Second}
var addressSearchCache = struct {
	sync.Mutex
	items map[string]cachedAddressSearch
}{items: map[string]cachedAddressSearch{}}

type cachedAddressSearch struct {
	expires time.Time
	results []addressSearchResult
}

func waitNominatim(ctx context.Context) bool {
	nominatimSearchMu.Lock()
	defer nominatimSearchMu.Unlock()
	if wait := time.Until(nominatimSearchLast.Add(time.Second)); wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
		}
	}
	nominatimSearchLast = time.Now()
	return true
}

type addressSearchResult struct {
	DisplayName string `json:"display_name"`
	Latitude    string `json:"lat"`
	Longitude   string `json:"lon"`
	Type        string `json:"type"`
}

// handleCheckoutAddressSearch proxies user-entered address queries through the existing Nominatim provider.
// Keeping requests server-side avoids browser CORS and applies provider pacing and the application's throttle.
func (s *Server) handleCheckoutAddressSearch(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("GEOCODE_SEARCH_PROVIDER") != "" && os.Getenv("GEOCODE_SEARCH_PROVIDER") != "photon" {
		httpx.OK(w, []addressSearchResult{}, "OK", nil)
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(query)) < 3 || len([]rune(query)) > 200 {
		httpx.OK(w, []addressSearchResult{}, "OK", nil)
		return
	}
	cacheKey := strings.ToLower(strings.Join(strings.Fields(query), " "))
	addressSearchCache.Lock()
	if cached, ok := addressSearchCache.items[cacheKey]; ok && time.Now().Before(cached.expires) {
		results := append([]addressSearchResult(nil), cached.results...)
		addressSearchCache.Unlock()
		httpx.OK(w, results, "OK", nil)
		return
	}
	delete(addressSearchCache.items, cacheKey)
	addressSearchCache.Unlock()
	base := strings.TrimRight(envOr("GEOCODE_SEARCH_BASE_URL", "https://photon.komoot.io"), "/")
	if !strings.HasPrefix(base, "https://") {
		httpx.OK(w, []addressSearchResult{}, "OK", nil)
		return
	}
	// Nominatim's public service asks for at most one request per second per application.
	if !waitNominatim(r.Context()) {
		return
	}
	u, err := url.Parse(base + "/api")
	if err != nil {
		httpx.OK(w, []addressSearchResult{}, "OK", nil)
		return
	}
	params := u.Query()
	params.Set("q", query)
	params.Set("lang", "en")
	params.Set("limit", "5")
	params.Set("lat", "-2.5")
	params.Set("lon", "118")
	params.Set("zoom", "4")
	u.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
	if err != nil {
		httpx.OK(w, []addressSearchResult{}, "OK", nil)
		return
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", envOr("GEOCODE_USER_AGENT", "PrimeClassy/1.0"))
	resp, err := addressGeocoderHTTPClient.Do(req)
	if err != nil {
		httpx.OK(w, []addressSearchResult{}, "OK", nil)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		httpx.OK(w, []addressSearchResult{}, "OK", nil)
		return
	}
	var payload struct {
		Features []struct {
			Properties map[string]any `json:"properties"`
			Geometry   struct {
				Coordinates []float64 `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	results := []addressSearchResult{}
	if json.NewDecoder(http.MaxBytesReader(w, resp.Body, 1<<20)).Decode(&payload) == nil {
		for _, feature := range payload.Features {
			if len(feature.Geometry.Coordinates) < 2 {
				continue
			}
			props := feature.Properties
			part := func(key string) string { v, _ := props[key].(string); return strings.TrimSpace(v) }
			name := part("name")
			streetName := part("street")
			street := strings.TrimSpace(strings.Join([]string{streetName, part("housenumber")}, " "))
			if street != "" {
				if name == "" || strings.EqualFold(name, streetName) {
					name = street
				} else if !strings.Contains(strings.ToLower(name), strings.ToLower(street)) {
					name = strings.TrimSpace(strings.Join([]string{street, name}, " "))
				}
			}
			parts := []string{name, part("district"), part("city"), part("state"), part("country")}
			label := make([]string, 0, len(parts))
			for _, item := range parts {
				if item != "" && (len(label) == 0 || !strings.EqualFold(label[len(label)-1], item)) {
					label = append(label, item)
				}
			}
			displayName := strings.Join(label, ", ")
			if displayName == "" {
				continue
			}
			kind := part("type")
			if kind == "" {
				kind = part("osm_value")
			}
			results = append(results, addressSearchResult{DisplayName: displayName, Latitude: strconv.FormatFloat(feature.Geometry.Coordinates[1], 'f', 7, 64), Longitude: strconv.FormatFloat(feature.Geometry.Coordinates[0], 'f', 7, 64), Type: kind})
		}
	}
	if len(results) > 5 {
		results = results[:5]
	}
	addressSearchCache.Lock()
	if len(addressSearchCache.items) >= 256 {
		for key, item := range addressSearchCache.items {
			if time.Now().After(item.expires) {
				delete(addressSearchCache.items, key)
			}
		}
		if len(addressSearchCache.items) >= 256 {
			for key := range addressSearchCache.items {
				delete(addressSearchCache.items, key)
				break
			}
		}
	}
	addressSearchCache.items[cacheKey] = cachedAddressSearch{expires: time.Now().Add(10 * time.Minute), results: append([]addressSearchResult(nil), results...)}
	addressSearchCache.Unlock()
	httpx.OK(w, results, "OK", nil)
}

// handleCheckoutGeocode ports GeocodeController::locate (IMP-002 "Gunakan Lokasi
// Saya"). The provider (Nominatim) is resolved by GEOCODE_PROVIDER; a noop/failed
// provider returns matched:false so the frontend keeps the manual selectors.
func (s *Server) handleCheckoutGeocode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
	}
	_ = httpx.DecodeJSON(r, &body)
	fields := fieldErrors{}
	if body.Latitude == nil {
		fields.add("latitude", i18n.ValidationMessage(LocaleFrom(ctx), "required", "latitude"))
	} else if *body.Latitude < -90 || *body.Latitude > 90 {
		fields.add("latitude", "garis lintang harus di antara -90 sampai 90.")
	}
	if body.Longitude == nil {
		fields.add("longitude", i18n.ValidationMessage(LocaleFrom(ctx), "required", "longitude"))
	} else if *body.Longitude < -180 || *body.Longitude > 180 {
		fields.add("longitude", "garis bujur harus di antara -180 sampai 180.")
	}
	if len(fields) > 0 {
		writeError(w, r, httpx.Validation(map[string][]string(fields)))
		return
	}
	match := s.geocodeLocate(*body.Latitude, *body.Longitude)
	if match == nil {
		httpx.OK(w, map[string]any{"matched": false, "result": nil},
			"Lokasi tidak dapat ditemukan — silakan pilih manual.", nil)
		return
	}
	httpx.OK(w, map[string]any{"matched": true, "result": match}, "OK", nil)
}

// geocodeLocate ports GeocodeService::locate: provider labels → canonical
// regional-master match (exact chain, single match only).
func (s *Server) geocodeLocate(lat, lng float64) map[string]any {
	provider := os.Getenv("GEOCODE_PROVIDER")
	if provider == "" {
		provider = "nominatim"
	}
	if provider != "nominatim" {
		return nil // NoopReverseGeocoder
	}
	labels := s.nominatimReverse(lat, lng)
	// Reverse-geocoders often omit province inside major cities. In Jakarta,
	// for example, Nominatim returns city=Jakarta Pusat and no state/province.
	// The canonical chain can still be resolved safely from village + district
	// + regency, then the province is taken from the unique master row.
	if labels == nil || labels["regency"] == "" || labels["village"] == "" {
		return nil
	}
	regencyNames := geoRegencyCandidates(labels["regency"])
	rows, err := s.database.QueryContext(contextBG(), `SELECT v.id, v.name, d.id, d.name,
		re.id, re.name, p.id, p.name
		FROM villages v
		JOIN districts d ON d.id = v.district_id
		JOIN regencies re ON re.id = d.regency_id
		JOIN provinces p ON p.id = re.province_id
		WHERE LOWER(TRIM(v.name)) = ?
		AND (? = '' OR LOWER(TRIM(d.name)) = ?)
		AND LOWER(TRIM(re.name)) IN (?, ?, ?)
		AND (? = '' OR LOWER(TRIM(p.name)) = ?)
		LIMIT 2`,
		geoNormalize(labels["village"]), geoNormalize(labels["district"]), geoNormalize(labels["district"]),
		regencyNames[0], regencyNames[1], regencyNames[2], geoNormalize(labels["province"]), geoNormalize(labels["province"]))
	if err != nil {
		return nil
	}
	defer rows.Close()
	type chain struct{ vid, vname, did, dname, reid, rename, pid, pname string }
	var matches []chain
	for rows.Next() {
		var c chain
		if err := rows.Scan(&c.vid, &c.vname, &c.did, &c.dname, &c.reid, &c.rename, &c.pid, &c.pname); err != nil {
			return nil
		}
		matches = append(matches, c)
	}
	if len(matches) != 1 {
		return nil
	}
	c := matches[0]
	return map[string]any{
		"province_id": c.pid, "regency_id": c.reid, "district_id": c.did, "village_id": c.vid,
		"province_name": c.pname, "regency_name": c.rename, "district_name": c.dname,
		"village_name": c.vname, "postal_code": labels["postal_code"], "address_line": labels["address_line"],
	}
}

// Photon/Nominatim can call a regency "Jakarta Pusat" while the canonical
// Indonesian master names it "Kota Jakarta Pusat". Accept those standard
// administrative prefixes as equivalent; ambiguity is still rejected below.
func geoRegencyCandidates(value string) [3]string {
	name := geoNormalize(value)
	bare := name
	for _, prefix := range []string{"kota ", "kabupaten "} {
		bare = strings.TrimPrefix(bare, prefix)
	}
	return [3]string{name, "kota " + bare, "kabupaten " + bare}
}

var geoPrefixes = []string{"provinsi", "kecamatan", "kelurahan", "desa"}

func geoNormalize(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, p := range geoPrefixes {
		if strings.HasPrefix(v, p+" ") {
			return strings.TrimPrefix(v, p+" ")
		}
	}
	return v
}

// nominatimReverse ports NominatimReverseGeocoder::reverse (backend-only,
// user-triggered; no retries; any failure → nil).
func (s *Server) nominatimReverse(lat, lng float64) map[string]string {
	base := strings.TrimRight(envOr("GEOCODE_BASE_URL", "https://nominatim.openstreetmap.org"), "/")
	if !strings.HasPrefix(base, "https://") {
		return nil
	}
	if !waitNominatim(context.Background()) {
		return nil
	}
	q := "lat=" + strconv.FormatFloat(lat, 'f', -1, 64) +
		"&lon=" + strconv.FormatFloat(lng, 'f', -1, 64) +
		"&format=jsonv2&addressdetails=1&zoom=18&layer=address&accept-language=id"
	req, err := http.NewRequest("GET", base+"/reverse?"+q, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", envOr("GEOCODE_USER_AGENT", "PrimeClassy/1.0"))
	resp, err := reverseGeocoderHTTPClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var payload struct {
		Address map[string]any `json:"address"`
	}
	if json.NewDecoder(resp.Body).Decode(&payload) != nil {
		return nil
	}
	return nominatimAddressLabels(payload.Address)
}

// nominatimAddressLabels keeps the administrative levels distinct. Nominatim uses different address keys
// across Indonesian regions; treating suburb as both district and village made exact master-region matching
// impossible whenever those levels had different names.
func nominatimAddressLabels(address map[string]any) map[string]string {
	get := func(keys ...string) string {
		for _, key := range keys {
			if value, ok := address[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
		return ""
	}
	street := get("road", "pedestrian", "residential", "street", "path")
	house := get("house_number")
	line := strings.TrimSpace(strings.Join([]string{street, house}, " "))
	return map[string]string{
		"province":    get("state", "province"),
		"regency":     get("city", "municipality", "county", "town"),
		"district":    get("city_district", "district", "suburb"),
		"village":     get("village", "suburb", "neighbourhood", "hamlet"),
		"postal_code": get("postcode"), "address_line": line,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func contextBG() context.Context { return context.Background() }

// handleCheckoutCourierOptions returns current RajaOngkir services for the
// checkout picker. Prices are read-only previews and are recalculated by the
// normal checkout quote before an order can be created.
func (s *Server) handleCheckoutCourierOptions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor := UserFrom(ctx)
	if actor == nil {
		writeError(w, r, unauthorizedError(ctx))
		return
	}
	var payload quotePayload
	if err := httpx.DecodeJSON(r, &payload); err != nil {
		writeError(w, r, err)
		return
	}
	if fields := validateQuote(ctx, s.database, payload); len(fields) > 0 {
		writeError(w, r, &httpx.Error{Status: http.StatusUnprocessableEntity, Message: msg(ctx, "system.validation_failed"), Fields: fields})
		return
	}
	konsumen, err := resolveKonsumen(ctx, s, actor, payload.KonsumenID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !canCreateOrder(actor, konsumen) {
		writeError(w, r, &httpx.Error{Status: http.StatusForbidden, Message: "This action is unauthorized."})
		return
	}
	lines := make([]checkout.QuoteLine, 0, len(payload.Items))
	for _, item := range payload.Items {
		lines = append(lines, checkout.QuoteLine{ProductID: *item.ProductID, ProductVariationID: item.ProductVariationID, Quantity: int(*item.Quantity)})
	}
	quoter := &checkout.Quoter{Database: s.database, Messages: func(key string, params ...string) string { return message(ctx, key, params...) }, Shipping: &shipping.Service{DB: s.database, AppKey: s.cfg.AppKey, Config: s.cfg.Shipping}}
	options, err := quoter.CourierOptions(ctx, konsumen.ID, checkout.QuoteRequest{
		Lines: lines,
		Destination: checkout.Destination{AddressID: payload.AddressID, RecipientName: payload.RecipientName, RecipientPhone: payload.RecipientPhone,
			AddressLine: payload.AddressLine, VillageID: payload.VillageID, Latitude: payload.Latitude, Longitude: payload.Longitude,
			PostalCode: payload.PostalCode, ProvinceID: payload.ProvinceID, RegencyID: payload.RegencyID, DistrictID: payload.DistrictID},
	})
	if err != nil {
		var problem *checkout.Problem
		if errors.As(err, &problem) {
			writeError(w, r, &httpx.Error{Status: problem.Status, Message: problem.Message, FieldStrings: problem.Fields})
		} else {
			writeError(w, r, shippingProblemForOptions(ctx, err))
		}
		return
	}
	httpx.OK(w, options, "OK", nil)
}

func shippingProblemForOptions(ctx context.Context, err error) error {
	var providerErr *shipping.QuoteError
	if !errors.As(err, &providerErr) {
		return err
	}
	return &httpx.Error{Status: http.StatusUnprocessableEntity, Message: message(ctx, "shipping.method_not_available"),
		FieldStrings: map[string]string{"shipping_method": message(ctx, "system.field_invalid")}}
}

// handleAgentProviderDestinations ports AgentShippingProviderController::destinations.
func (s *Server) handleAgentProviderDestinations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := requireUser(w, r)
	if !ok {
		return
	}
	agentID, err := agentadmin.ResolveAgent(user, false)
	if err != nil {
		writeAgentAdminError(w, r, err)
		return
	}
	providerID, perr := strconv.ParseInt(r.PathValue("provider"), 10, 64)
	var code string
	if perr == nil {
		_ = s.database.QueryRowContext(ctx, `SELECT code FROM shipping_providers WHERE id = ?`, providerID).Scan(&code)
	}
	if code != "rajaongkir" {
		writeError(w, r, httpx.NewError(http.StatusNotFound, "Endpoint tidak ditemukan."))
		return
	}
	var body struct {
		Search *string `json:"search"`
		APIKey *string `json:"api_key"`
	}
	_ = httpx.DecodeJSON(r, &body)
	fields := fieldErrors{}
	if body.Search == nil || *body.Search == "" {
		fields.add("search", i18n.ValidationMessage(LocaleFrom(ctx), "required", "search"))
	} else if n := len([]rune(*body.Search)); n < 3 {
		fields.add("search", "search harus minimal 3 karakter.")
	} else if n > 100 {
		fields.add("search", "search tidak boleh lebih dari 100 karakter.")
	}
	if body.APIKey != nil && len([]rune(*body.APIKey)) > 255 {
		fields.add("api_key", "api key tidak boleh lebih dari 255 karakter.")
	}
	if len(fields) > 0 {
		writeError(w, r, httpx.Validation(map[string][]string(fields)))
		return
	}
	result, err := (&shipping.Service{DB: s.database, AppKey: s.cfg.AppKey, Config: s.cfg.Shipping}).SearchDestinations(ctx, agentID, providerID, *body.Search, valueOrEmpty(body.APIKey))
	if err != nil {
		writeError(w, r, &httpx.Error{Status: http.StatusUnprocessableEntity, Message: "Koneksi atau pencarian RajaOngkir gagal."})
		return
	}
	httpx.OK(w, result, "OK", nil)
}

// handleAgentProviderTest ports AgentShippingProviderController::testConnection.
func (s *Server) handleAgentProviderTest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := requireUser(w, r)
	if !ok {
		return
	}
	agentID, err := agentadmin.ResolveAgent(user, false)
	if err != nil {
		writeAgentAdminError(w, r, err)
		return
	}
	providerID, perr := strconv.ParseInt(r.PathValue("provider"), 10, 64)
	var code string
	if perr == nil {
		_ = s.database.QueryRowContext(ctx, `SELECT code FROM shipping_providers WHERE id = ?`, providerID).Scan(&code)
	}
	if code == "" {
		writeError(w, r, httpx.NewError(http.StatusNotFound, "Endpoint tidak ditemukan."))
		return
	}
	var body struct {
		DestinationLatitude  *float64 `json:"destination_latitude"`
		DestinationLongitude *float64 `json:"destination_longitude"`
	}
	if code != "rajaongkir" {
		if code != "openroute" && code != "kmsit" {
			writeError(w, r, httpx.NewError(http.StatusNotFound, "Endpoint tidak ditemukan."))
			return
		}
		_ = httpx.DecodeJSON(r, &body)
		fields := fieldErrors{}
		if body.DestinationLatitude == nil {
			fields.add("destination_latitude", i18n.ValidationMessage(LocaleFrom(ctx), "required", "destination latitude"))
		} else if *body.DestinationLatitude < -90 || *body.DestinationLatitude > 90 {
			fields.add("destination_latitude", "destination latitude harus di antara -90 sampai 90.")
		}
		if body.DestinationLongitude == nil {
			fields.add("destination_longitude", i18n.ValidationMessage(LocaleFrom(ctx), "required", "destination longitude"))
		} else if *body.DestinationLongitude < -180 || *body.DestinationLongitude > 180 {
			fields.add("destination_longitude", "destination longitude harus di antara -180 sampai 180.")
		}
		if len(fields) > 0 {
			writeError(w, r, httpx.Validation(map[string][]string(fields)))
			return
		}
	}
	result, err := (&shipping.Service{DB: s.database, AppKey: s.cfg.AppKey, Config: s.cfg.Shipping}).TestProviderConnection(ctx, agentID, providerID, body.DestinationLatitude, body.DestinationLongitude)
	if err != nil {
		writeError(w, r, httpx.NewError(http.StatusUnprocessableEntity,
			"Koneksi provider pengiriman gagal. Periksa konfigurasi dan koordinat."))
		return
	}
	httpx.OK(w, result, "Koneksi provider berhasil.", nil)
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
