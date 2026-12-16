// Package admininfra contains the platform-level configuration and
// reference-data operations that are independent of order and inventory
// workflows.
package admininfra

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/cryptox"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

var ErrNotFound = errors.New("admin infrastructure record not found")

type Service struct {
	database *db.DB
	appKey   string
}

func New(database *db.DB, appKey string) *Service {
	return &Service{database: database, appKey: appKey}
}

type Setting struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (s *Service) settings(ctx context.Context, group string) (map[string]string, error) {
	rows, err := s.database.QueryContext(ctx, "SELECT `key`,value FROM settings WHERE `group`=?", group)
	if err != nil {
		if db.IsMissingSchema(err) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, rows.Err()
}

func (s *Service) Snapshot(ctx context.Context, integration string) (map[string]any, error) {
	group, prefix := "integration.smtp", "smtp."
	if integration == "whatsapp" {
		group, prefix = "integration.whatsapp", "wa."
	} else if integration != "smtp" {
		return nil, errors.New("unknown integration")
	}
	raw, err := s.settings(ctx, group)
	if err != nil {
		return nil, err
	}
	get := func(key, fallback string) string {
		if value, ok := raw[prefix+key]; ok && value != "" {
			return value
		}
		return fallback
	}
	flag := func(key string) bool { return get(key, "0") == "1" || strings.EqualFold(get(key, "0"), "true") }
	out := map[string]any{"enabled": flag("enabled")}
	secretNames := []string{"password"}
	if integration == "smtp" {
		out["host"] = blankNil(get("host", ""))
		out["port"] = intSetting(get("port", ""))
		out["encryption"] = get("encryption", "tls")
		out["username"] = blankNil(get("username", ""))
		out["has_password"] = raw[prefix+"password"] != ""
		out["from_address"] = blankNil(get("from_address", ""))
		out["from_name"] = blankNil(get("from_name", ""))
		out["timeout"] = intSetting(get("timeout", "10"))
		out["transactional_enabled"] = flag("transactional_enabled")
		port := get("port", "")
		out["complete"] = get("host", "") != "" && port != "" && get("from_address", "") != ""
		out["active_source"] = "environment"
		if out["enabled"] == true && out["complete"] == true {
			out["active_source"] = "dashboard"
		}
		return out, nil
	}
	_ = secretNames
	out["provider"] = "gowa"
	out["base_url"] = blankNil(get("base_url", ""))
	out["username"] = blankNil(get("username", ""))
	out["has_password"] = raw["wa.password"] != ""
	out["device_id"] = blankNil(get("device_id", ""))
	out["timeout"] = intSetting(get("timeout", "10"))
	out["max_attempts"] = intSetting(get("max_attempts", "3"))
	out["backoff_seconds"] = intSetting(get("backoff_seconds", "60"))
	passwordReady := false
	if cipher := raw["wa.password"]; cipher != "" {
		plain, err := cryptox.DecryptString(s.appKey, cipher)
		passwordReady = err == nil && plain != ""
	}
	out["configured"] = flag("enabled") && get("base_url", "") != "" && get("username", "") != "" && passwordReady
	var testNumbers []string
	_ = json.Unmarshal([]byte(get("test_numbers", "[]")), &testNumbers)
	out["test_numbers_count"] = len(testNumbers)
	masked := make([]map[string]string, 0, len(testNumbers))
	for _, number := range testNumbers {
		masked = append(masked, map[string]string{"masked": maskNumber(number)})
	}
	out["test_numbers"] = masked
	out["events"] = []any{}
	out["otp"] = map[string]any{
		"enabled":              rawBool(raw, "wa.otp.enabled", false),
		"ttl_minutes":          rawInt(raw, "wa.otp.ttl_minutes", 5),
		"max_attempts":         rawInt(raw, "wa.otp.max_attempts", 5),
		"cooldown_seconds":     rawInt(raw, "wa.otp.cooldown_seconds", 60),
		"limit":                rawInt(raw, "wa.otp.limit", 3),
		"limit_window_minutes": rawInt(raw, "wa.otp.limit_window_minutes", 10),
	}
	out["limits"] = map[string]int{"per_recipient_per_hour": intDefault(get("rate.recipient_hour", "6"), 6), "global_per_minute": intDefault(get("rate.global_minute", "20"), 20)}
	return out, nil
}

// WhatsAppStatus probes only the configured GOWA status and device-list endpoints; it never sends a message.
func (s *Service) WhatsAppStatus(ctx context.Context) (map[string]any, error) {
	base := map[string]any{"state": "not_configured", "reachable": false, "connected": false, "logged_in": false, "devices": 0, "device_id": nil, "detail": nil}
	settings, err := s.settings(ctx, "integration.whatsapp")
	if err != nil {
		return nil, err
	}
	url, user, cipher := settings["wa.base_url"], settings["wa.username"], settings["wa.password"]
	if url == "" || user == "" || cipher == "" {
		return base, nil
	}
	password, err := cryptox.DecryptString(s.appKey, cipher)
	if err != nil || password == "" {
		return base, nil
	}
	timeout := intDefault(settings["wa.timeout"], 10)
	if timeout < 2 {
		timeout = 2
	}
	if timeout > 30 {
		timeout = 30
	}
	client := &http.Client{Timeout: time.Duration(timeout) * time.Second}
	configuredDevice := strings.TrimSpace(settings["wa.device_id"])
	probe := func(path string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(url, "/")+path, nil)
		if err != nil {
			return nil, err
		}
		req.SetBasicAuth(user, password)
		req.Header.Set("Accept", "application/json")
		applyWhatsAppDevice(req, configuredDevice)
		return client.Do(req)
	}
	res, err := probe("/app/status")
	if err != nil {
		base["state"] = "unreachable"
		base["detail"] = "Connection to WhatsApp gateway failed."
		return base, nil
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		base["state"] = "unauthorized"
		base["reachable"] = true
		base["detail"] = fmt.Sprintf("HTTP %d", res.StatusCode)
		return base, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		base["state"] = "error"
		base["reachable"] = true
		base["detail"] = fmt.Sprintf("HTTP %d", res.StatusCode)
		return base, nil
	}
	var payload map[string]any
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		base["state"] = "error"
		base["reachable"] = true
		base["detail"] = "Invalid gateway response."
		return base, nil
	}
	results, _ := payload["results"].(map[string]any)
	connected, _ := results["is_connected"].(bool)
	logged, _ := results["is_logged_in"].(bool)
	state := "disconnected"
	if connected && logged {
		state = "connected"
	}
	var deviceID any
	if value, ok := results["device_id"]; ok && value != nil {
		deviceID = fmt.Sprint(value)
	}
	devices := 0
	if deviceRes, e := probe("/app/devices"); e == nil {
		if deviceRes.StatusCode >= 200 && deviceRes.StatusCode < 300 {
			var body map[string]any
			if json.NewDecoder(deviceRes.Body).Decode(&body) == nil {
				switch list := body["results"].(type) {
				case []any:
					devices = len(list)
				case map[string]any:
					if len(list) > 0 {
						devices = 1
					}
				}
			}
		}
		deviceRes.Body.Close()
	}
	base["state"], base["reachable"], base["connected"], base["logged_in"], base["devices"], base["device_id"], base["detail"] = state, true, connected, logged, devices, deviceID, nil
	return base, nil
}

// applyWhatsAppDevice names the GOWA device. The multi-device gateway returns
// HTTP 400 for /app/status when neither the header nor the query is present.
func applyWhatsAppDevice(req *http.Request, deviceID string) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" || req == nil || req.URL == nil {
		return
	}
	req.Header.Set("X-Device-Id", deviceID)
	query := req.URL.Query()
	query.Set("device_id", deviceID)
	req.URL.RawQuery = query.Encode()
}

func (s *Service) WhatsAppTestNumbers(ctx context.Context) ([]string, error) {
	settings, err := s.settings(ctx, "integration.whatsapp")
	if err != nil {
		return nil, err
	}
	var values []string
	if err := json.Unmarshal([]byte(settings["wa.test_numbers"]), &values); err != nil {
		return []string{}, nil
	}
	return values, nil
}

// SendWhatsAppText sends a single explicitly requested test/ops message and returns a duplicate-safety outcome.
func (s *Service) SendWhatsAppText(ctx context.Context, number, message string) (map[string]any, error) {
	return s.sendWhatsAppText(ctx, number, message, "")
}

// SendWhatsAppTextFromDevice sends from the explicitly owned Agent device slot.
// An empty device is rejected and never falls back to the platform default.
func (s *Service) SendWhatsAppTextFromDevice(ctx context.Context, number, message, deviceID string) (map[string]any, error) {
	if strings.TrimSpace(deviceID) == "" {
		return map[string]any{"outcome": "failed", "error_class": "device_not_ready", "error_message": "Agent WhatsApp device is not ready."}, nil
	}
	return s.sendWhatsAppText(ctx, number, message, deviceID)
}

func (s *Service) sendWhatsAppText(ctx context.Context, number, message, requestedDevice string) (map[string]any, error) {
	settings, err := s.settings(ctx, "integration.whatsapp")
	if err != nil {
		return nil, err
	}
	base, user, cipher := settings["wa.base_url"], settings["wa.username"], settings["wa.password"]
	password, decErr := cryptox.DecryptString(s.appKey, cipher)
	if base == "" || user == "" || cipher == "" || decErr != nil || password == "" || settings["wa.enabled"] != "1" {
		return map[string]any{"outcome": "failed", "error_class": "not_configured", "error_message": "WhatsApp gateway is not configured."}, nil
	}
	device := requestedDevice
	if device == "" {
		device = settings["wa.device_id"]
	}
	timeout := intDefault(settings["wa.timeout"], 10)
	if timeout < 2 {
		timeout = 2
	}
	if timeout > 30 {
		timeout = 30
	}
	client := &http.Client{Timeout: time.Duration(timeout) * time.Second}
	body, _ := json.Marshal(map[string]string{"phone": number + "@s.whatsapp.net", "message": message})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/send/message", strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(user, password)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	if device != "" {
		req.Header.Set("X-Device-Id", device)
	}
	resp, err := client.Do(req)
	if err != nil {
		detail := sanitizeGatewayError(err.Error())
		outcome := "unknown"
		class := "timeout"
		lower := strings.ToLower(detail)
		if strings.Contains(lower, "connection refused") || strings.Contains(lower, "could not resolve") ||
			strings.Contains(lower, "failed to connect") || strings.Contains(lower, "tls: handshake failure") ||
			strings.Contains(lower, "remote error: tls") {
			outcome = "retry"
			class = "unreachable"
		}
		return map[string]any{"outcome": outcome, "error_class": class, "error_message": detail}, nil
	}
	defer resp.Body.Close()
	var payload map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&payload)
	return classifyWhatsAppResponse(resp.StatusCode, payload), nil
}

func classifyWhatsAppResponse(status int, payload map[string]any) map[string]any {
	if status >= 200 && status < 300 {
		code, _ := payload["code"].(string)
		if code == "" || strings.EqualFold(code, "SUCCESS") {
			results, _ := payload["results"].(map[string]any)
			return map[string]any{"outcome": "sent", "provider_message_id": results["message_id"]}
		}
		return map[string]any{"outcome": "unknown", "error_class": "unexpected_response", "error_message": "Unexpected provider response: " + code}
	}
	messageText, _ := payload["message"].(string)
	if messageText == "" {
		messageText = fmt.Sprintf("HTTP %d", status)
	} else {
		messageText = fmt.Sprintf("HTTP %d: %s", status, messageText)
	}
	messageText = sanitizeGatewayError(messageText)
	if status == 401 || status == 403 {
		return map[string]any{"outcome": "failed", "error_class": "auth", "error_message": "Gateway rejected the credentials."}
	}
	if status == 404 {
		return map[string]any{"outcome": "failed", "error_class": "device_not_found", "error_message": messageText}
	}
	if status >= 400 && status < 500 {
		return map[string]any{"outcome": "failed", "error_class": "rejected", "error_message": messageText}
	}
	if status >= 500 {
		lower := strings.ToLower(messageText)
		if strings.Contains(lower, "not connected") || strings.Contains(lower, "not logged in") ||
			strings.Contains(lower, "disconnected") || (strings.Contains(lower, "device") &&
			(strings.Contains(lower, "not found") || strings.Contains(lower, "not ready"))) ||
			strings.Contains(lower, "login") {
			return map[string]any{"outcome": "retry", "error_class": "device_disconnected", "error_message": messageText}
		}
	}
	return map[string]any{"outcome": "unknown", "error_class": "provider_error", "error_message": messageText}
}

func sanitizeGatewayError(value string) string {
	value = regexp.MustCompile(`(?i)(Authorization|Basic|Bearer)\s*[:=]?\s*[A-Za-z0-9+/=._-]{6,}`).ReplaceAllString(value, "$1 [redacted]")
	value = regexp.MustCompile(`(?i)(https?://)[^/\s@]+:[^/\s@]+@`).ReplaceAllString(value, "$1[redacted]@")
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) > 200 {
		value = string(runes[:200])
	}
	return value
}

func rawBool(values map[string]string, key string, fallback bool) bool {
	v, ok := values[key]
	if !ok {
		return fallback
	}
	return v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes") || strings.EqualFold(v, "on")
}

func rawInt(values map[string]string, key string, fallback int) int {
	if n, err := strconv.Atoi(values[key]); err == nil {
		return n
	}
	return fallback
}

func blankNil(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func intSetting(v string) any {
	if v == "" {
		return nil
	}
	return intDefault(v, 0)
}

func intDefault(v string, fallback int) int {
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func maskNumber(v string) string {
	if len(v) <= 5 {
		return v
	}
	return v[:2] + "••••" + v[len(v)-3:]
}

func (s *Service) snapshotSettings(ctx context.Context, group string, secretKeys map[string]bool) (map[string]any, error) {
	raw, err := s.settings(ctx, group)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for key, value := range raw {
		name := strings.TrimPrefix(key, map[string]string{
			"integration.smtp": "smtp.", "integration.whatsapp": "wa.",
		}[group])
		if secretKeys[name] {
			out["has_"+name] = value != ""
			continue
		}
		out[name] = settingValue(value)
	}
	return out, nil
}

func settingValue(value string) any {
	switch value {
	case "0":
		return false
	case "1":
		return true
	}
	if n, err := strconv.Atoi(value); err == nil {
		return n
	}
	return value
}

// SaveSettings writes only the recognized fields for the selected integration.
// Secrets are Laravel-encrypted at rest and omitted from returned snapshots.
func (s *Service) SaveSettings(ctx context.Context, group string, values map[string]any) (map[string]any, error) {
	prefix := map[string]string{"smtp": "smtp.", "whatsapp": "wa."}[group]
	if prefix == "" {
		return nil, fmt.Errorf("unknown integration")
	}
	dbGroup := "integration." + group
	secrets := map[string]bool{"password": true}
	var old map[string]string
	var err error
	if err = s.database.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		old = map[string]string{}
		rows, err := tx.QueryContext(ctx, "SELECT `key`,value FROM settings WHERE `group`=? FOR UPDATE", dbGroup)
		if err != nil && !db.IsMissingSchema(err) {
			return err
		}
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var k, v string
				if err := rows.Scan(&k, &v); err != nil {
					return err
				}
				old[k] = v
			}
			if err := rows.Err(); err != nil {
				return err
			}
		}
		writes := map[string]string{}
		clearPassword := group == "smtp" && values["clear_password"] == true
		for key, value := range values {
			if group == "smtp" && key == "clear_password" {
				continue
			}
			if group == "whatsapp" {
				if key == "limits" {
					limits, _ := value.(map[string]any)
					for name, limit := range limits {
						dbKey := map[string]string{"per_recipient_per_hour": "rate.recipient_hour", "global_per_minute": "rate.global_minute"}[name]
						if dbKey != "" {
							text, err := encodeSetting(limit)
							if err != nil {
								return err
							}
							writes[prefix+dbKey] = text
						}
					}
					continue
				}
				if key == "otp" {
					otp, _ := value.(map[string]any)
					for name, item := range otp {
						if containsWhatsAppOTPField(name) {
							text, err := encodeSetting(item)
							if err != nil {
								return err
							}
							writes[prefix+"otp."+name] = text
						}
					}
					continue
				}
				if key == "events" {
					events, _ := value.(map[string]any)
					for name, enabled := range events {
						if isWhatsAppEvent(name) {
							text, err := encodeSetting(enabled)
							if err != nil {
								return err
							}
							writes[prefix+"event."+name] = text
						}
					}
					continue
				}
			}
			if !allowedSetting(group, key) {
				continue
			}
			text, err := encodeSetting(value)
			if err != nil {
				return err
			}
			if secrets[key] {
				if text == "" { // Blank means keep the existing value.
					if clearPassword && key == "password" {
						writes[prefix+key] = ""
					}
					continue
				}
				text, err = cryptox.EncryptString(s.appKey, text)
				if err != nil {
					return err
				}
			}
			writes[prefix+key] = text
		}
		if clearPassword {
			writes[prefix+"password"] = ""
		}
		if enabled, ok := writes[prefix+"enabled"]; ok && enabled == "1" {
			host, port, from := choose(writes, old, prefix+"host"), choose(writes, old, prefix+"port"), choose(writes, old, prefix+"from_address")
			if group == "whatsapp" {
				host, port, from = choose(writes, old, "wa.base_url"), choose(writes, old, "wa.username"), choose(writes, old, "wa.password")
			}
			if host == "" || port == "" || from == "" {
				return errors.New("integration configuration is incomplete")
			}
		}
		for key, value := range writes {
			if _, err := tx.ExecContext(ctx, "INSERT INTO settings (`key`,value,`group`,is_public,created_at,updated_at) "+
				"VALUES (?,?,?,0,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)) "+
				"ON DUPLICATE KEY UPDATE value=VALUES(value),`group`=VALUES(`group`),is_public=0,updated_at=UTC_TIMESTAMP(6)",
				key, value, dbGroup); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.snapshotSettings(ctx, dbGroup, secrets)
}

func containsWhatsAppOTPField(name string) bool {
	switch name {
	case "enabled", "ttl_minutes", "max_attempts", "cooldown_seconds", "limit", "limit_window_minutes":
		return true
	}
	return false
}

func isWhatsAppEvent(name string) bool {
	switch name {
	case "order_created", "payment_paid", "payment_partial", "order_processed", "order_shipped", "order_delivered", "order_cancelled", "return_requested", "return_approved", "refund_completed", "payment_proof_uploaded", "payment_failed", "return_rejected", "refund_requested", "refund_approved", "refund_rejected":
		return true
	}
	return false
}

func allowedSetting(group, key string) bool {
	smtp := map[string]bool{
		"enabled": true, "transactional_enabled": true, "host": true, "port": true, "encryption": true,
		"username": true, "password": true, "clear_password": true, "from_address": true, "from_name": true, "timeout": true,
	}
	wa := map[string]bool{
		"enabled": true, "base_url": true, "username": true, "password": true, "device_id": true,
		"timeout": true, "max_attempts": true, "backoff_seconds": true, "test_numbers": true, "limits": true, "otp": true, "events": true,
	}
	if group == "smtp" {
		return smtp[key]
	}
	return wa[key]
}

func encodeSetting(value any) (string, error) {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v), nil
	case bool:
		if v {
			return "1", nil
		}
		return "0", nil
	case float64:
		return strconv.FormatInt(int64(v), 10), nil
	case int:
		return strconv.Itoa(v), nil
	case nil:
		return "", nil
	default:
		b, err := json.Marshal(v)
		return string(b), err
	}
}

func choose(writes, existing map[string]string, key string) string {
	if v, ok := writes[key]; ok {
		return v
	}
	return existing[key]
}

func (s *Service) GoogleAuth(ctx context.Context, agentID *int64) (map[string]any, error) {
	table, scope := "google_auth_settings", int64(1)
	if agentID != nil {
		table, scope = "agent_google_auth_configs", *agentID
	}
	query := `SELECT is_enabled,client_id,client_secret,redirect_uri,frontend_url FROM ` + table + ` WHERE `
	args := []any{scope}
	if agentID == nil {
		query += `id=?`
	} else {
		query += `agent_id=?`
	}
	var enabled bool
	var clientID, cipher, redirect, frontend sql.NullString
	err := s.database.QueryRowContext(ctx, query, args...).Scan(&enabled, &clientID, &cipher, &redirect, &frontend)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]any{"is_enabled": false, "client_id": nil, "redirect_uri": nil, "frontend_url": nil, "has_secret": false}, nil
	}
	if err != nil && !db.IsMissingSchema(err) {
		return nil, err
	}
	var secret string
	if cipher.Valid && cipher.String != "" {
		secret, err = cryptox.DecryptString(s.appKey, cipher.String)
		if err != nil {
			secret = ""
		}
	}
	_ = secret // Decrypted only to validate the Laravel cast; never returned.
	return map[string]any{"is_enabled": enabled, "client_id": nullable(clientID), "redirect_uri": nullable(redirect),
		"frontend_url": nullable(frontend), "has_secret": secret != ""}, nil
}

// SaveGoogleAuth retains a previous secret when the caller sends a blank one,
// permits explicit clearing, and never returns plaintext or ciphertext.
func (s *Service) SaveGoogleAuth(ctx context.Context, agentID *int64, input map[string]any) (map[string]any, error) {
	table, keyCol, scope := "google_auth_settings", "id", int64(1)
	if agentID != nil {
		table, keyCol, scope = "agent_google_auth_configs", "agent_id", *agentID
	}
	secret, _ := input["client_secret"].(string)
	clear, _ := input["clear_secret"].(bool)
	var ciphertext any
	if clear {
		ciphertext = nil
	} else if strings.TrimSpace(secret) != "" {
		enc, err := cryptox.EncryptString(s.appKey, secret)
		if err != nil {
			return nil, err
		}
		ciphertext = enc
	}
	enabled, _ := input["is_enabled"].(bool)
	getText := func(k string) any {
		v, _ := input[k].(string)
		v = strings.TrimSpace(v)
		if v == "" {
			return nil
		}
		return v
	}
	err := s.database.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		var exists bool
		if agentID == nil {
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM google_auth_settings WHERE id=?)`, scope).Scan(&exists); err != nil {
				return err
			}
		} else if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM agent_google_auth_configs WHERE agent_id=?)`, scope).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if agentID == nil {
				if clear || ciphertext != nil {
					_, err = tx.ExecContext(ctx, `INSERT INTO google_auth_settings (id,is_enabled,client_id,redirect_uri,frontend_url,client_secret,created_at,updated_at) VALUES (?,?,?,?,?,?,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, scope, enabled, getText("client_id"), getText("redirect_uri"), getText("frontend_url"), ciphertext)
				} else {
					_, err = tx.ExecContext(ctx, `INSERT INTO google_auth_settings (id,is_enabled,client_id,redirect_uri,frontend_url,created_at,updated_at) VALUES (?,?,?,?,?,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, scope, enabled, getText("client_id"), getText("redirect_uri"), getText("frontend_url"))
				}
			} else if clear || ciphertext != nil {
				_, err = tx.ExecContext(ctx, `INSERT INTO agent_google_auth_configs (agent_id,is_enabled,client_id,redirect_uri,frontend_url,client_secret,created_at,updated_at) VALUES (?,?,?,?,?,?,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, scope, enabled, getText("client_id"), getText("redirect_uri"), getText("frontend_url"), ciphertext)
			} else {
				_, err = tx.ExecContext(ctx, `INSERT INTO agent_google_auth_configs (agent_id,is_enabled,client_id,redirect_uri,frontend_url,created_at,updated_at) VALUES (?,?,?,?,?,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, scope, enabled, getText("client_id"), getText("redirect_uri"), getText("frontend_url"))
			}
			return err
		}
		if clear || ciphertext != nil {
			_, err = tx.ExecContext(ctx, `UPDATE `+table+` SET is_enabled=?,client_id=?,redirect_uri=?,frontend_url=?,client_secret=?,updated_at=UTC_TIMESTAMP(6) WHERE `+keyCol+`=?`, enabled, getText("client_id"), getText("redirect_uri"), getText("frontend_url"), ciphertext, scope)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE `+table+` SET is_enabled=?,client_id=?,redirect_uri=?,frontend_url=?,updated_at=UTC_TIMESTAMP(6) WHERE `+keyCol+`=?`, enabled, getText("client_id"), getText("redirect_uri"), getText("frontend_url"), scope)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	updated, err := s.GoogleAuth(ctx, agentID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"has_secret": updated["has_secret"]}, nil
}

func (s *Service) ShippingProviders(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT id,code,name,is_active FROM shipping_providers WHERE code IN ('rajaongkir','openroute','kmsit') ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var code, name string
		var active bool
		if err := rows.Scan(&id, &code, &name, &active); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "code": code, "name": name, "is_active": active})
	}
	return out, rows.Err()
}

func (s *Service) ToggleShippingProvider(ctx context.Context, id int64) (map[string]any, error) {
	var out map[string]any
	err := s.database.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var code, name string
		var active bool
		err := tx.QueryRowContext(ctx, `SELECT code,name,is_active FROM shipping_providers WHERE id=? FOR UPDATE`, id).Scan(&code, &name, &active)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if code != "rajaongkir" && code != "openroute" && code != "kmsit" {
			return ErrNotFound
		}
		active = !active
		_, err = tx.ExecContext(ctx, `UPDATE shipping_providers SET is_active=?,updated_at=UTC_TIMESTAMP(6) WHERE id=?`, active, id)
		out = map[string]any{"id": id, "code": code, "name": name, "is_active": active}
		return err
	})
	return out, err
}

func (s *Service) Couriers(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT id,code,name,is_active FROM shipping_couriers ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var code, name string
		var active bool
		if err := rows.Scan(&id, &code, &name, &active); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "code": code, "name": name, "is_active": active})
	}
	return out, rows.Err()
}

func (s *Service) CreateCourier(ctx context.Context, code, name string) (map[string]any, error) {
	code, name = strings.ToLower(strings.TrimSpace(code)), strings.TrimSpace(name)
	if !validCourierCode(code) || name == "" || len(code) > 30 || len(name) > 100 {
		return nil, errors.New("invalid courier")
	}
	res, err := s.database.ExecContext(ctx, `INSERT INTO shipping_couriers (code,name,is_active,created_at,updated_at) VALUES (?,?,1,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, code, name)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "code": code, "name": name, "is_active": true}, nil
}

func validCourierCode(code string) bool {
	if code == "" {
		return false
	}
	for _, c := range code {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func (s *Service) ToggleCourier(ctx context.Context, id int64) (map[string]any, error) {
	var code, name string
	var active bool
	err := s.database.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT code,name,is_active FROM shipping_couriers WHERE id=? FOR UPDATE`, id).Scan(&code, &name, &active)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		active = !active
		_, err = tx.ExecContext(ctx, `UPDATE shipping_couriers SET is_active=?,updated_at=UTC_TIMESTAMP(6) WHERE id=?`, active, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "code": code, "name": name, "is_active": active}, nil
}

func ValidateWhatsAppBaseURL(raw string, trustedHosts []string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return "", errors.New("invalid base URL")
	}
	host := strings.ToLower(u.Hostname())
	if host == "metadata.google.internal" {
		return "", errors.New("invalid base URL")
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLinkLocalUnicast() {
		return "", errors.New("invalid base URL")
	}
	for _, allow := range trustedHosts {
		if strings.EqualFold(host, allow) {
			return raw, nil
		}
	}
	return raw, nil
}

func nullable(v sql.NullString) any {
	if !v.Valid {
		return nil
	}
	return v.String
}

func StringValue(m map[string]any, key string) string {
	value, _ := m[key].(string)
	return value
}

func ParseDate(value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
