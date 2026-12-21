package orders

import (
	"context"
	"errors"
	"testing"
)

// Owner decision 2026-12-21: SKS and KKS may sell from Agent stock OR their own Sub stock. Everything else stays
// closed: regular Sales/Korsal never use Sub stock, a Sub is never used across owners, the Sub Location is derived
// from ownership (never from the client), and a KKS never spends their Sub on a subordinate Sales' customer.
func TestStockSourcePolicyForSubOwners(t *testing.T) {
	database := openDisposableOrdersDB(t)
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()
	const agent, kks, sks, salesUnderKKS, kksReferral, subordCustomer, regularSales, korsalNoSub, otherKKS = int64(774401), int64(774402), int64(774403),
		int64(774404), int64(774405), int64(774406), int64(774407), int64(774408), int64(774409)
	ids := []int64{agent, kks, sks, salesUnderKKS, kksReferral, subordCustomer, regularSales, korsalNoSub, otherKKS}
	cleanup := func() {
		_, _ = database.ExecContext(ctx, `DELETE FROM warehouse_sub_locations WHERE agent_id=?`, agent)
		for i := len(ids) - 1; i >= 0; i-- {
			_, _ = database.ExecContext(ctx, `DELETE FROM users WHERE id=?`, ids[i])
		}
	}
	cleanup()
	t.Cleanup(cleanup)
	mk := func(id int64, slug string, withAgent bool, salesID any) {
		t.Helper()
		var a any
		if withAgent {
			a = agent
		}
		if _, err := database.ExecContext(ctx, `INSERT INTO users (id, role_id, agent_id, sales_id, name, status, password, created_at, updated_at)
			SELECT ?, r.id, ?, ?, 'SSP', 'active', 'x', NOW(), NOW() FROM roles r WHERE r.slug=?`, id, a, salesID, slug); err != nil {
			t.Fatal(err)
		}
	}
	mk(agent, "agen", false, nil)
	mk(kks, "korsal-kurir-sub", true, nil)
	mk(sks, "sales-kurir-sub", true, nil)
	mk(salesUnderKKS, "sales", true, nil)
	mk(kksReferral, "konsumen", true, kks)
	mk(subordCustomer, "konsumen", true, salesUnderKKS)
	mk(regularSales, "sales", true, nil)
	mk(korsalNoSub, "korsal-kurir-sub", true, nil)
	mk(otherKKS, "korsal-kurir-sub", true, nil)
	var kksLoc, sksLoc, otherLoc int64
	for _, l := range []struct {
		owner int64
		out   *int64
	}{{kks, &kksLoc}, {sks, &sksLoc}, {otherKKS, &otherLoc}} {
		r, err := database.ExecContext(ctx, `INSERT INTO warehouse_sub_locations (agent_id, owner_user_id, code, name, address, is_active, created_by, created_at, updated_at)
			VALUES (?, ?, CONCAT('SSP-', ?), 'SSP', 'Jl', 1, ?, NOW(), NOW())`, agent, l.owner, l.owner, agent)
		if err != nil {
			t.Fatal(err)
		}
		*l.out, _ = r.LastInsertId()
	}

	s := &Service{Database: database, Messages: func(key string, _ ...string) string { return key }}
	sub, agentSrc := stockSourceSub, stockSourceAgent
	status := func(err error) int {
		var p *Problem
		if errors.As(err, &p) {
			return p.Status
		}
		return 0
	}
	resolve := func(in Input) (string, *int64, error) { return s.resolveStockSource(ctx, in) }

	// SKS and KKS: own purchase from their own Sub -> allowed, location derived from ownership.
	if src, loc, err := resolve(Input{ActorID: kks, KonsumenID: kks, StockSource: &sub}); err != nil || src != "sub" || loc == nil || *loc != kksLoc {
		t.Fatalf("KKS own Sub: %v %v %v", src, loc, err)
	}
	if src, loc, err := resolve(Input{ActorID: sks, KonsumenID: sks, StockSource: &sub}); err != nil || src != "sub" || loc == nil || *loc != sksLoc {
		t.Fatalf("SKS own Sub: %v %v %v", src, loc, err)
	}
	// ... and from Agent stock (the same people, same order flow) -> allowed.
	for _, id := range []int64{kks, sks} {
		if src, loc, err := resolve(Input{ActorID: id, KonsumenID: id, StockSource: &agentSrc}); err != nil || src != "agent" || loc != nil {
			t.Fatalf("actor %d Agent stock: %v %v %v", id, src, loc, err)
		}
	}
	// Default (no source) is Agent stock.
	if src, _, err := resolve(Input{ActorID: kks, KonsumenID: kks}); err != nil || src != "agent" {
		t.Fatalf("default source: %v %v", src, err)
	}
	// KKS for their own referral customer -> allowed.
	if _, _, err := resolve(Input{ActorID: kks, KonsumenID: kksReferral, StockSource: &sub}); err != nil {
		t.Fatalf("KKS referral customer: %v", err)
	}
	// Sales UNDER a KKS, and any regular Sales: never Sub.
	for _, id := range []int64{salesUnderKKS, regularSales} {
		if _, _, err := resolve(Input{ActorID: id, KonsumenID: id, StockSource: &sub}); status(err) != 403 {
			t.Fatalf("non-Sub role %d using Sub: %v; want 403", id, err)
		}
	}
	// KKS must not spend their Sub on a subordinate Sales' customer.
	if _, _, err := resolve(Input{ActorID: kks, KonsumenID: subordCustomer, StockSource: &sub}); status(err) != 403 {
		t.Fatalf("KKS on subordinate's customer: %v; want 403", err)
	}
	// A client-supplied foreign Sub Location is refused; the client cannot pick another owner's Sub.
	if _, _, err := resolve(Input{ActorID: kks, KonsumenID: kks, StockSource: &sub, SubLocationID: &otherLoc}); status(err) != 403 {
		t.Fatalf("foreign Sub Location: %v; want 403", err)
	}
	// Sub owner without an active Sub Location -> 422, no silent fallback to Agent stock.
	if _, _, err := resolve(Input{ActorID: korsalNoSub, KonsumenID: korsalNoSub, StockSource: &sub}); status(err) != 422 {
		t.Fatalf("no Sub Location: %v; want 422", err)
	}
	// Sub location with Agent source is a contradiction -> 422.
	if _, _, err := resolve(Input{ActorID: kks, KonsumenID: kks, StockSource: &agentSrc, SubLocationID: &kksLoc}); status(err) != 422 {
		t.Fatalf("sub_location_id with Agent source: %v; want 422", err)
	}
	// Garbage source -> 422.
	bad := "warehouse"
	if _, _, err := resolve(Input{ActorID: kks, KonsumenID: kks, StockSource: &bad}); status(err) != 422 {
		t.Fatalf("invalid source: %v; want 422", err)
	}
}
