package crm

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

func TestKorsalMayEditDownlineCustomerProfileOnlyOnTestingDatabase(t *testing.T) {
	path := os.Getenv("GO_ENV_FILE")
	if path == "" {
		t.Skip("GO_ENV_FILE required for isolated MariaDB integration")
	}
	fileEnv := config.FileGetter(path)
	cfg, err := config.Load(func(key string) string {
		switch key {
		case "APP_ENV":
			return "testing"
		case "DB_DATABASE":
			return "primeclassy_testing"
		case "SESSION_COOKIE":
			return "pc_sid"
		case "SESSION_SECURE_COOKIE":
			return "false"
		case "SESSION_SAME_SITE":
			return "lax"
		default:
			return fileEnv(key)
		}
	})
	if err != nil {
		t.Fatalf("cannot load isolated test database configuration: %v", err)
	}
	if cfg.Env != config.EnvTesting || cfg.DB.Database != "primeclassy_testing" {
		t.Fatal("requires primeclassy_testing in the testing environment")
	}

	ctx := context.Background()
	database, err := db.Open(ctx, cfg.DB)
	if err != nil {
		t.Fatal("cannot open testing database")
	}
	t.Cleanup(func() { _ = database.Close() })

	var agentID, korsalRoleID, salesRoleID int64
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='agen' AND u.status='active' AND u.deleted_at IS NULL ORDER BY u.id LIMIT 1`).Scan(&agentID); err != nil {
		t.Fatal("requires an active Agent fixture")
	}
	for slug, dst := range map[string]*int64{"korsal": &korsalRoleID, "sales": &salesRoleID} {
		if err := database.QueryRowContext(ctx, `SELECT id FROM roles WHERE slug=?`, slug).Scan(dst); err != nil {
			t.Fatalf("requires %s role fixture", slug)
		}
	}
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal("cannot generate synthetic CRM fixture key")
	}
	suffix := hex.EncodeToString(nonce[:])
	createdUsers := []int64{}
	var customerID int64
	t.Cleanup(func() {
		if customerID != 0 {
			if _, err := database.ExecContext(context.Background(), `DELETE FROM crm_customers WHERE id=?`, customerID); err != nil {
				t.Error("cannot clean synthetic CRM customer")
			}
		}
		for _, id := range createdUsers {
			if _, err := database.ExecContext(context.Background(), `DELETE FROM users WHERE id=?`, id); err != nil {
				t.Error("cannot clean synthetic CRM actor")
			}
		}
	})

	createUser := func(roleID, parentID int64, korsalID *int64, name, email string) int64 {
		t.Helper()
		result, err := database.ExecContext(ctx, `INSERT INTO users
			(role_id,parent_id,agent_id,korsal_id,name,email,status,password,created_at,updated_at)
			VALUES (?,?,?,?,?,?,'active','!crm-test',UTC_TIMESTAMP(),UTC_TIMESTAMP())`,
			roleID, parentID, agentID, korsalID, name, email)
		if err != nil {
			t.Fatal("cannot insert synthetic CRM user")
		}
		id, err := result.LastInsertId()
		if err != nil {
			t.Fatal("cannot read synthetic CRM user id")
		}
		createdUsers = append(createdUsers, id)
		return id
	}
	korsalID := createUser(korsalRoleID, agentID, nil, "CRM test Korsal", fmt.Sprintf("crm-korsal-%s@example.invalid", suffix))
	downlineID := createUser(salesRoleID, korsalID, &korsalID, "CRM test Sales", fmt.Sprintf("crm-sales-%s@example.invalid", suffix))
	result, err := database.ExecContext(ctx, `INSERT INTO crm_customers
		(agent_id,owner_user_id,name,created_at,updated_at)
		VALUES (?,?,?,UTC_TIMESTAMP(),UTC_TIMESTAMP())`, agentID, downlineID, "CRM test customer")
	if err != nil {
		t.Fatal("cannot insert synthetic CRM customer")
	}
	customerID, err = result.LastInsertId()
	if err != nil {
		t.Fatal("cannot read synthetic CRM customer id")
	}

	actor := Actor{ID: korsalID, Role: "korsal", AgentID: &agentID}
	service := New(database)
	row, changed, err := service.Update(ctx, actor, customerID, CustomerInput{Name: "Updated by Korsal"}, map[string]bool{"name": true})
	if err != nil {
		t.Fatalf("Korsal could not edit downline customer: %v", err)
	}
	if row["name"] != "Updated by Korsal" || changed["name"] != "CRM test customer" {
		t.Fatalf("unexpected update result: row=%v old=%v", row["name"], changed["name"])
	}
	if _, _, err := service.Archive(ctx, actor, customerID, false); !errors.Is(err, ErrCannotWrite) {
		t.Fatalf("Korsal archive of downline customer error = %v; want ErrCannotWrite", err)
	}
}
