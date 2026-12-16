package agentadmin

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/cryptox"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

func TestShippingConfigKeepsWriteOnlyCredentialsOnEdit(t *testing.T) {
	envPath := os.Getenv("GO_ENV_FILE")
	if envPath == "" {
		envPath = "../../.env"
	}
	cfg, err := config.Load(config.FileGetter(envPath))
	if err != nil {
		t.Fatalf("load testing config: %v", err)
	}
	if !config.IsTestingDatabase(cfg.DB.Database) || cfg.Env != config.EnvTesting {
		t.Fatalf("refusing database %q outside APP_ENV=testing", cfg.DB.Database)
	}
	database, err := db.Open(context.Background(), cfg.DB)
	if err != nil {
		t.Skipf("testing database unavailable: %v", err)
	}
	defer database.Close()

	agentID := int64(9_100_000_000_000_000 + time.Now().UnixNano()%1_000_000)
	var exists int
	if err := database.QueryRow(`SELECT EXISTS(SELECT 1 FROM users WHERE id=?)`, agentID).Scan(&exists); err != nil {
		t.Fatal("check test agent id")
	}
	if exists != 0 {
		t.Fatal("generated test agent id already exists")
	}
	if _, err := database.Exec(`INSERT INTO users (id,role_id,name,status,password,created_at,updated_at)
		SELECT ?,r.id,'Shipping Credential Regression Agent','active','x',NOW(),NOW() FROM roles r WHERE r.slug='agen'`, agentID); err != nil {
		t.Fatal("create isolated regression agent")
	}
	defer func() {
		_, _ = database.Exec(`DELETE FROM agent_shipping_provider_configs WHERE agent_id=?`, agentID)
		_, _ = database.Exec(`DELETE FROM users WHERE id=?`, agentID)
	}()

	service := New(database, cfg.AppKey)
	for _, code := range []string{"rajaongkir", "openroute"} {
		t.Run(code, func(t *testing.T) {
			var providerID int64
			if err := database.QueryRow(`SELECT id FROM shipping_providers WHERE code=?`, code).Scan(&providerID); err != nil {
				t.Skipf("provider %s is not seeded", code)
			}
			const originalSecret = "credential-preserve-regression"
			initial := map[string]any{"api_key": originalSecret}
			update := map[string]any{}
			if code == "rajaongkir" {
				rows, err := database.Query(`SELECT LOWER(code) FROM shipping_couriers WHERE is_active=1 ORDER BY code`)
				if err != nil {
					t.Fatal("load enabled courier fixture")
				}
				var couriers []any
				for rows.Next() {
					var courier string
					if err := rows.Scan(&courier); err != nil {
						rows.Close()
						t.Fatal("read courier fixture")
					}
					couriers = append(couriers, courier)
				}
				if err := rows.Err(); err != nil {
					rows.Close()
					t.Fatal("iterate courier fixture")
				}
				rows.Close()
				if len(couriers) == 0 {
					t.Skip("no active RajaOngkir courier fixture")
				}
				initial["api_version"] = "komerce_v2"
				initial["origin_destination_id"] = "4816"
				initial["origin_label"] = "Bandung"
				initial["origin_search"] = "Bandung"
				initial["couriers"] = couriers
				update = map[string]any{"api_version": "komerce_v2", "origin_destination_id": "4816", "origin_label": "Bandung Updated", "origin_search": "Bandung", "couriers": couriers}
			} else {
				initial["profile"] = "driving-car"
				update = map[string]any{"profile": "driving-hgv"}
			}
			if err := service.SaveShippingConfig(context.Background(), agentID, providerID, update); err == nil {
				t.Fatal("first-time save without a credential unexpectedly succeeded")
			}
			ciphertext, err := cryptox.EncryptArray(cfg.AppKey, initial)
			if err != nil {
				t.Fatal("encrypt test credential")
			}
			if _, err := database.Exec(`INSERT INTO agent_shipping_provider_configs (agent_id,shipping_provider_id,config,created_at,updated_at)
				VALUES (?,?,?,NOW(),NOW()) ON DUPLICATE KEY UPDATE config=VALUES(config)`, agentID, providerID, ciphertext); err != nil {
				t.Fatal("seed encrypted credential")
			}

			if err := service.SaveShippingConfig(context.Background(), agentID, providerID, update); err != nil {
				t.Fatalf("save edit with blank key: %v", err)
			}
			var saved string
			if err := database.QueryRow(`SELECT config FROM agent_shipping_provider_configs WHERE agent_id=? AND shipping_provider_id=?`, agentID, providerID).Scan(&saved); err != nil {
				t.Fatal("read encrypted saved config")
			}
			if strings.Contains(saved, originalSecret) {
				t.Fatal("credential was stored as plaintext")
			}
			decoded, err := cryptox.DecryptArray(cfg.AppKey, saved)
			if err != nil {
				t.Fatal("decrypt saved config")
			}
			if valueString(decoded, "api_key", "") != originalSecret {
				t.Fatal("blank edit did not preserve the saved API key")
			}
			if code == "rajaongkir" && valueString(decoded, "origin_label", "") != "Bandung Updated" {
				t.Fatal("non-secret RajaOngkir edit was not persisted")
			}
			if code == "rajaongkir" {
				providers, err := service.ShippingProviders(context.Background(), agentID)
				if err != nil {
					t.Fatal("read provider presentation")
				}
				found := false
				for _, provider := range providers {
					if provider.Code == code {
						found = provider.OriginDestinationID != nil && *provider.OriginDestinationID == "4816"
					}
				}
				if !found {
					t.Fatal("provider presentation omitted the saved origin destination ID")
				}
			}
			if code == "openroute" && valueString(decoded, "profile", "") != "driving-hgv" {
				t.Fatal("non-secret OpenRoute edit was not persisted")
			}

			// An unreadable prior envelope must fail closed and remain byte-for-byte untouched.
			const unreadable = "invalid-ciphertext-regression"
			if _, err := database.Exec(`UPDATE agent_shipping_provider_configs SET config=? WHERE agent_id=? AND shipping_provider_id=?`, unreadable, agentID, providerID); err != nil {
				t.Fatal("seed unreadable envelope")
			}
			blankKeyUpdate := make(map[string]any, len(update))
			for key, value := range update {
				if key != "api_key" {
					blankKeyUpdate[key] = value
				}
			}
			if err := service.SaveShippingConfig(context.Background(), agentID, providerID, blankKeyUpdate); err == nil {
				t.Fatal("unreadable stored credential was silently replaced")
			} else {
				var serviceErr *Error
				if !errors.As(err, &serviceErr) || serviceErr.Status != 422 {
					t.Fatal("unreadable config did not fail with a safe validation error")
				}
			}
			var unchanged string
			if err := database.QueryRow(`SELECT config FROM agent_shipping_provider_configs WHERE agent_id=? AND shipping_provider_id=?`, agentID, providerID).Scan(&unchanged); err != nil || unchanged != unreadable {
				t.Fatal("unreadable ciphertext was mutated")
			}
		})
	}
}
