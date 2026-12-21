package dispatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

func TestMayManageCourierAssignmentGate(t *testing.T) {
	for _, tc := range []struct {
		name  string
		actor Actor
		agent int64
		want  bool
	}{
		{"koordinator same branch", Actor{Role: "koordinator-kurir", AgentID: 7}, 7, true},
		{"admin same branch", Actor{Role: "admin", AgentID: 7}, 7, true},
		{"admin other branch", Actor{Role: "admin", AgentID: 8}, 7, false},
		{"koordinator other branch", Actor{Role: "koordinator-kurir", AgentID: 8}, 7, false},
		{"kurir is never a manager", Actor{Role: "kurir", AgentID: 7}, 7, false},
		{"sales is never a manager", Actor{Role: "sales", AgentID: 7}, 7, false},
	} {
		if got := mayManageCourierAssignment(tc.actor, tc.agent); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestAdminListsCouriersOnlyForOwnBranch exercises the real EligibleCouriers path: an Admin of the shipment's
// branch is served, an Admin of another branch gets the same not-found a stranger would.
func TestAdminListsCouriersOnlyForOwnBranch(t *testing.T) {
	envPath := os.Getenv("GO_ENV_FILE")
	if envPath == "" {
		envPath = filepath.Join("..", "..", ".env")
	}
	if _, err := os.Stat(envPath); err != nil {
		t.Skipf("no %s; isolated test database unavailable", envPath)
	}
	cfg, err := config.Load(config.FileGetter(envPath))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Env != config.EnvTesting || !config.IsTestingDatabase(cfg.DB.Database) {
		t.Fatalf("refusing non-testing database %q", cfg.DB.Database)
	}
	database, err := db.Open(context.Background(), cfg.DB)
	if err != nil {
		t.Skipf("isolated test database unavailable: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()

	var agentID int64
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='agen' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&agentID); err != nil {
		t.Skipf("no active test agent: %v", err)
	}
	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM shipments WHERE order_id IN (SELECT id FROM orders WHERE order_no='ADM-COURIER-1')`)
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE order_no='ADM-COURIER-1'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	res, err := database.ExecContext(ctx, `INSERT INTO orders (order_no, agent_id, status, payment_status, subtotal_amount, total_amount,
		recipient_name_snapshot, recipient_phone_snapshot, address_snapshot, created_at, updated_at)
		VALUES ('ADM-COURIER-1', ?, 'diproses', 'unpaid', 0, 0, 'R', '0800', 'Jl', NOW(), NOW())`, agentID)
	if err != nil {
		t.Fatal(err)
	}
	orderID, _ := res.LastInsertId()
	res, err = database.ExecContext(ctx, `INSERT INTO shipments (order_id, status, created_at, updated_at) VALUES (?, 'pending', NOW(), NOW())`, orderID)
	if err != nil {
		t.Fatal(err)
	}
	shipmentID, _ := res.LastInsertId()

	svc := New(database)
	if _, err := svc.EligibleCouriers(ctx, Actor{ID: 1, Role: "admin", AgentID: agentID, Status: "active"}, shipmentID); err != nil {
		t.Fatalf("Admin of the shipment's branch must be served: %v", err)
	}
	_, err = svc.EligibleCouriers(ctx, Actor{ID: 1, Role: "admin", AgentID: agentID + 100000, Status: "active"}, shipmentID)
	var de *DomainError
	if !errors.As(err, &de) || de.Status != 404 {
		t.Fatalf("Admin of another branch: err = %v; want 404", err)
	}
}
