package orders

import (
	"context"
	"testing"
)

// TestPayOnBehalfCRMOrderAttribution pins the proof-upload policy for CRM (account-less) orders: Sales/SKS AND
// Korsal/KKS may act for the transaction they are attributed to inside their own Agent, and nobody else may —
// not an unrelated Korsal of the same Agent, not an attributed user of ANOTHER Agent.
func TestPayOnBehalfCRMOrderAttribution(t *testing.T) {
	database := openDisposableOrdersDB(t)
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()

	const (
		agentA   = int64(960)
		agentB   = int64(961)
		korsalID = int64(962)
		salesID  = int64(963)
		otherK   = int64(964)
	)
	ids := []int64{agentA, agentB, korsalID, salesID, otherK}
	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM orders WHERE order_no='POB-CRM-960'`)
		_, _ = database.ExecContext(ctx, `DELETE FROM crm_customers WHERE agent_id=?`, agentA)
		for _, id := range ids {
			_, _ = database.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id)
		}
	}
	cleanup()
	t.Cleanup(cleanup)

	mkUser := func(id int64, slug string, agent *int64) {
		if _, err := database.ExecContext(ctx, `INSERT INTO users (id, role_id, agent_id, name, status, password, created_at, updated_at)
			SELECT ?, r.id, ?, 'POB Test', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug=?`, id, agent, slug); err != nil {
			t.Fatalf("user %d: %v", id, err)
		}
	}
	a, b := agentA, agentB
	mkUser(agentA, "agen", nil)
	mkUser(agentB, "agen", nil)
	mkUser(korsalID, "korsal", &a)
	mkUser(salesID, "sales", &a)
	mkUser(otherK, "korsal", &a)

	res, err := database.ExecContext(ctx, `INSERT INTO crm_customers (agent_id, owner_user_id, name, phone, created_at, updated_at)
		VALUES (?, ?, 'POB CRM', '08111', NOW(), NOW())`, agentA, salesID)
	if err != nil {
		t.Fatalf("crm customer: %v", err)
	}
	crmID, _ := res.LastInsertId()
	res, err = database.ExecContext(ctx, `INSERT INTO orders (order_no, agent_id, crm_customer_id, sales_id, korsal_id, placed_by_user_id,
		status, payment_status, subtotal_amount, total_amount, recipient_name_snapshot, recipient_phone_snapshot,
		address_snapshot, created_at, updated_at)
		VALUES ('POB-CRM-960', ?, ?, ?, ?, ?, 'diproses', 'unpaid', 100, 100, 'R', '0800', 'Jl', NOW(), NOW())`,
		agentA, crmID, salesID, korsalID, salesID)
	if err != nil {
		t.Fatalf("order: %v", err)
	}
	orderID, _ := res.LastInsertId()

	svc := &Service{Database: database}
	for _, tc := range []struct {
		name string
		v    RoleScopes
		want bool
	}{
		{"attributed Sales", RoleScopes{Role: "sales", UserID: salesID, AgentID: &a}, true},
		{"attributed SKS", RoleScopes{Role: "sales-kurir-sub", UserID: salesID, AgentID: &a}, true},
		{"attributed Korsal", RoleScopes{Role: "korsal", UserID: korsalID, AgentID: &a}, true},
		{"attributed KKS", RoleScopes{Role: "korsal-kurir-sub", UserID: korsalID, AgentID: &a}, true},
		{"unrelated Korsal same Agent", RoleScopes{Role: "korsal", UserID: otherK, AgentID: &a}, false},
		{"attributed Sales of another Agent", RoleScopes{Role: "sales", UserID: salesID, AgentID: &b}, false},
		{"attributed Korsal of another Agent", RoleScopes{Role: "korsal", UserID: korsalID, AgentID: &b}, false},
		{"Agen is not an on-behalf role", RoleScopes{Role: "agen", UserID: agentA, AgentID: &a}, false},
	} {
		got, err := svc.PayOnBehalf(ctx, tc.v, orderID)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("%s: PayOnBehalf = %v, want %v", tc.name, got, tc.want)
		}
	}
}
