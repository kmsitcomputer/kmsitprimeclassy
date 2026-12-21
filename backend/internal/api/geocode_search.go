package api

// Address-search providers behind GET /checkout/address-search.
//
// The handler (glm_external_handlers.go) owns validation, caching and the response envelope; this file owns the
// provider chain. Pelias is the primary provider ONLY when GEOCODE_SEARCH_PROVIDER=pelias AND
// GEOCODE_PELIAS_BASE_URL is set (https). Photon remains the fallback (and the default when nothing is
// configured), so an unavailable, slow, rate-limited or empty Pelias never breaks address entry.
//
// Pelias requests follow its documented API: GET {base}/v1/autocomplete with `text`, `size`, `lang`,
// `boundary.country=ID`, and an optional `focus.point.lat/lon` bias; the response is GeoJSON whose feature
// properties include label, name, housenumber, street, neighbourhood, locality, localadmin, county, region,
// country and layer. The API key (GEOCODE_PELIAS_API_KEY) is server-side only and never logged or sent to the
// browser. Only the typed query and the coarse bias point are sent — no customer identity.

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var peliasHTTPClient = &http.Client{Timeout: 3 * time.Second}

// searchBias is an optional coarse point (user GPS, map centre or the chosen region's centroid).
type searchBias struct {
	Lat, Lon float64
	Set      bool
}

func parseSearchBias(lat, lon string) searchBias {
	la, err1 := strconv.ParseFloat(strings.TrimSpace(lat), 64)
	lo, err2 := strconv.ParseFloat(strings.TrimSpace(lon), 64)
	if err1 != nil || err2 != nil || la < -90 || la > 90 || lo < -180 || lo > 180 {
		return searchBias{}
	}
	return searchBias{Lat: la, Lon: lo, Set: true}
}

var addressAbbreviations = []struct {
	re   *regexp.Regexp
	full string
}{
	{regexp.MustCompile(`(?i)\bjl\.?(\s|$)`), "Jalan$1"},
	{regexp.MustCompile(`(?i)\bgg\.?(\s|$)`), "Gang$1"},
	{regexp.MustCompile(`(?i)\bkp\.?(\s|$)`), "Kampung$1"},
	{regexp.MustCompile(`(?i)\bkomp\.?(\s|$)`), "Komplek$1"},
	{regexp.MustCompile(`(?i)\bperum\.?(\s|$)`), "Perumahan$1"},
	{regexp.MustCompile(`(?i)\bkel\.?(\s|$)`), "Kelurahan$1"},
	{regexp.MustCompile(`(?i)\bkec\.?(\s|$)`), "Kecamatan$1"},
	{regexp.MustCompile(`(?i)\bkab\.?(\s|$)`), "Kabupaten$1"},
	{regexp.MustCompile(`(?i)\bno\.?\s*(\d)`), "Nomor $1"},
}

// expandAddressAbbreviations returns the query with common Indonesian abbreviations spelled out. It is used
// ONLY to build the provider query; the user's own text is never rewritten or stored.
func expandAddressAbbreviations(q string) string {
	out := strings.Join(strings.Fields(q), " ")
	for _, a := range addressAbbreviations {
		out = a.re.ReplaceAllString(out, a.full)
	}
	return out
}

// runAddressSearch tries the configured primary provider, then Photon; an empty Pelias answer also falls back.
func (s *Server) runAddressSearch(ctx context.Context, query string, bias searchBias) []addressSearchResult {
	if os.Getenv("GEOCODE_SEARCH_PROVIDER") == "pelias" {
		if base := strings.TrimRight(os.Getenv("GEOCODE_PELIAS_BASE_URL"), "/"); strings.HasPrefix(base, "https://") {
			if results, err := searchPelias(ctx, base, os.Getenv("GEOCODE_PELIAS_API_KEY"), expandAddressAbbreviations(query), bias); err == nil && len(results) > 0 {
				return results
			}
		}
		if os.Getenv("GEOCODE_SEARCH_FALLBACK") == "off" {
			return []addressSearchResult{}
		}
	}
	const publicPhoton = "https://photon.komoot.io"
	configured := strings.TrimRight(envOr("GEOCODE_SEARCH_BASE_URL", publicPhoton), "/")
	results := searchPhotonAt(ctx, configured, query, bias)
	// A self-hosted/private Photon that is down, or has nothing for the query, falls back to the public instance
	// (paced and cached like before) unless GEOCODE_SEARCH_FALLBACK=off.
	if len(results) == 0 && configured != publicPhoton && os.Getenv("GEOCODE_SEARCH_FALLBACK") != "off" {
		return searchPhotonAt(ctx, publicPhoton, query, bias)
	}
	return results
}

func searchPelias(ctx context.Context, base, apiKey, query string, bias searchBias) ([]addressSearchResult, error) {
	u, err := url.Parse(base + "/v1/autocomplete")
	if err != nil {
		return nil, err
	}
	params := u.Query()
	params.Set("text", query)
	params.Set("size", "5")
	params.Set("lang", "id")
	params.Set("boundary.country", "ID")
	if bias.Set {
		params.Set("focus.point.lat", strconv.FormatFloat(bias.Lat, 'f', 5, 64))
		params.Set("focus.point.lon", strconv.FormatFloat(bias.Lon, 'f', 5, 64))
	}
	if apiKey != "" {
		params.Set("api_key", apiKey)
	}
	u.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", envOr("GEOCODE_USER_AGENT", "PrimeClassy/1.0"))
	resp, err := peliasHTTPClient.Do(req)
	if err != nil {
		return nil, err // the error text can embed the URL (and key): never logged by callers
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, io.ErrUnexpectedEOF
	}
	var payload struct {
		Features []struct {
			Properties map[string]any `json:"properties"`
			Geometry   struct {
				Coordinates []float64 `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	results := make([]addressSearchResult, 0, len(payload.Features))
	for _, f := range payload.Features {
		if len(f.Geometry.Coordinates) < 2 {
			continue
		}
		label, _ := f.Properties["label"].(string)
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		kind, _ := f.Properties["layer"].(string)
		results = append(results, addressSearchResult{
			DisplayName: label,
			Latitude:    strconv.FormatFloat(f.Geometry.Coordinates[1], 'f', 7, 64),
			Longitude:   strconv.FormatFloat(f.Geometry.Coordinates[0], 'f', 7, 64),
			Type:        kind,
		})
	}
	return results, nil
}

// geocodeBaseAllowed validates an OPERATOR-configured provider base URL (environment only, never user input).
// https is always accepted. Plain http is accepted only for private/internal hosts — loopback, RFC1918/ULA/link-local
// addresses, "localhost", dot-less service names (Docker/Kubernetes) and *.internal/*.local/*.lan — so a self-hosted
// Photon on a private network works without a TLS front, while a public http:// endpoint stays refused.
func geocodeBaseAllowed(base string) (ok bool, private bool) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil {
		return false, false
	}
	host := strings.ToLower(u.Hostname())
	isPrivate := false
	if ip := net.ParseIP(host); ip != nil {
		isPrivate = ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	} else {
		isPrivate = host == "localhost" || !strings.Contains(host, ".") ||
			strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".lan")
	}
	switch u.Scheme {
	case "https":
		return true, isPrivate
	case "http":
		return isPrivate, isPrivate
	}
	return false, false
}

// searchPhoton is the pre-existing provider, unchanged in behaviour (plus the optional location bias).
func searchPhoton(ctx context.Context, query string, bias searchBias) []addressSearchResult {
	return searchPhotonAt(ctx, strings.TrimRight(envOr("GEOCODE_SEARCH_BASE_URL", "https://photon.komoot.io"), "/"), query, bias)
}

func searchPhotonAt(ctx context.Context, base, query string, bias searchBias) []addressSearchResult {
	empty := []addressSearchResult{}
	ok, private := geocodeBaseAllowed(base)
	if !ok {
		return empty
	}
	// Nominatim's public service asks for at most one request per second per application. A private,
	// operator-run Photon is not that service and is not paced.
	if !private && !waitNominatim(ctx) {
		return empty
	}
	u, err := url.Parse(base + "/api")
	if err != nil {
		return empty
	}
	params := u.Query()
	params.Set("q", query)
	params.Set("lang", "en")
	params.Set("limit", "5")
	if bias.Set {
		params.Set("lat", strconv.FormatFloat(bias.Lat, 'f', 5, 64))
		params.Set("lon", strconv.FormatFloat(bias.Lon, 'f', 5, 64))
		params.Set("zoom", "12")
	} else {
		params.Set("lat", "-2.5")
		params.Set("lon", "118")
		params.Set("zoom", "4")
	}
	u.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return empty
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", envOr("GEOCODE_USER_AGENT", "PrimeClassy/1.0"))
	resp, err := addressGeocoderHTTPClient.Do(req)
	if err != nil {
		return empty
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return empty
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
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload) != nil {
		return results
	}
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
		results = append(results, addressSearchResult{DisplayName: displayName,
			Latitude:  strconv.FormatFloat(feature.Geometry.Coordinates[1], 'f', 7, 64),
			Longitude: strconv.FormatFloat(feature.Geometry.Coordinates[0], 'f', 7, 64), Type: kind})
	}
	return results
}
