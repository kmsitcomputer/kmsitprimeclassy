package users

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

func TestKorsalToKKSConversionPreservesIdentityAndProvisionsEmptySub(t *testing.T) {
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
		default:
			return fileEnv(key)
		}
	})
	if err != nil {
		t.Fatalf("load isolated test database config: %v", err)
	}
	if cfg.Env != config.EnvTesting || cfg.DB.Database != "primeclassy_testing" {
		t.Fatal("requires primeclassy_testing")
	}
	database, err := db.Open(context.Background(), cfg.DB)
	if err != nil {
		t.Fatal("open isolated test database")
	}
	t.Cleanup(func() { _ = database.Close() })
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(nonce[:])
	var agenRole, korsalRole int64
	if err := database.QueryRowContext(context.Background(), `SELECT id FROM roles WHERE slug='agen'`).Scan(&agenRole); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRowContext(context.Background(), `SELECT id FROM roles WHERE slug='korsal'`).Scan(&korsalRole); err != nil {
		t.Fatal(err)
	}
	res, err := database.ExecContext(context.Background(), `INSERT INTO users(role_id,name,email,phone,password,status,created_at,updated_at)
		VALUES (?,? ,?,?, 'synthetic-test-hash','active',UTC_TIMESTAMP(),UTC_TIMESTAMP())`, agenRole, "KKS conversion fixture", "kks-agent-"+suffix+"@test.invalid", "08"+suffix)
	if err != nil {
		t.Fatal("insert synthetic Agent", err)
	}
	agentID, _ := res.LastInsertId()
	if _, err := database.ExecContext(context.Background(), `UPDATE users SET agent_id=? WHERE id=?`, agentID, agentID); err != nil {
		t.Fatal(err)
	}
	res, err = database.ExecContext(context.Background(), `INSERT INTO users(role_id,parent_id,agent_id,name,email,phone,password,status,created_at,updated_at)
		VALUES (?,?,?,?,?,?,'synthetic-test-hash','active',UTC_TIMESTAMP(),UTC_TIMESTAMP())`, korsalRole, agentID, agentID,
		"KKS conversion target", "kks-target-"+suffix+"@test.invalid", "09"+suffix)
	if err != nil {
		t.Fatal("insert synthetic Korsal", err)
	}
	targetID, _ := res.LastInsertId()
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = database.ExecContext(ctx, `DELETE FROM activity_logs WHERE causer_id=? OR subject_id=?`, agentID, targetID)
		_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_sub_locations WHERE owner_user_id=?`, targetID)
		_, _ = database.ExecContext(ctx, `DELETE FROM couriers WHERE user_id=?`, targetID)
		_, _ = database.ExecContext(ctx, `DELETE FROM user_closures WHERE ancestor_id=? OR descendant_id=?`, targetID, targetID)
		_, _ = database.ExecContext(ctx, `DELETE FROM users WHERE id IN (?,?)`, targetID, agentID)
	})
	actor, err := auth.FindUserByID(context.Background(), database, agentID)
	if err != nil {
		t.Fatal("load Agen", err)
	}
	target, err := auth.FindUserByID(context.Background(), database, targetID)
	if err != nil {
		t.Fatal("load Korsal", err)
	}
	converted, err := New(database).ConvertKorsalToKorsalKurirSub(context.Background(), actor, target)
	if err != nil {
		t.Fatal("convert Korsal", err)
	}
	if converted.ID != targetID || converted.Role != auth.RoleKorsalKurirSub || converted.AgentID == nil || *converted.AgentID != agentID || converted.ParentID == nil || *converted.ParentID != agentID {
		t.Fatalf("conversion changed identity/scope: %#v", converted)
	}
	var locations, couriers, stockRows, auditRows int
	if err := database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM warehouse_sub_locations WHERE owner_user_id=? AND agent_id=? AND is_active=1`, targetID, agentID).Scan(&locations); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM couriers WHERE user_id=? AND type='internal' AND is_active=1`, targetID).Scan(&couriers); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM warehouse_stocks WHERE sub_location_id IN (SELECT id FROM warehouse_sub_locations WHERE owner_user_id=?)`, targetID).Scan(&stockRows); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM activity_logs WHERE causer_id=? AND subject_id=? AND event='user.role_converted'`, agentID, targetID).Scan(&auditRows); err != nil {
		t.Fatal(err)
	}
	if locations != 1 || couriers != 1 || stockRows != 0 || auditRows != 1 {
		t.Fatalf("provision result locations=%d couriers=%d stockRows=%d audit=%d", locations, couriers, stockRows, auditRows)
	}
}
