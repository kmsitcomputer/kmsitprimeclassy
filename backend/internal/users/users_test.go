package users

import (
	"context"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
)

func TestCanCreateMirrorsAllowedRoleMatrix(t *testing.T) {
	tests := []struct {
		actor, target string
		want          bool
	}{
		{auth.RoleSuperAdmin, auth.RoleAgen, true},
		{auth.RoleSuperAdmin, auth.RoleAdmin, false},
		{auth.RoleAgen, auth.RoleSalesKurirSub, true},
		{auth.RoleAgen, auth.RoleKonsumen, false},
		{auth.RoleKorsal, auth.RoleSales, true},
		{auth.RoleKorsal, auth.RoleAdmin, false},
		{auth.RoleKoordinatorKurir, auth.RoleKurir, true},
		{auth.RoleKoordinatorKurir, auth.RoleSales, false},
		// ODL-KKS-002/003: an Agen may create a Korsal Kurir Sub, and that role coordinates exactly the
		// same downline shape as Korsal — nothing more.
		{auth.RoleAgen, auth.RoleKorsalKurirSub, true},
		{auth.RoleSuperAdmin, auth.RoleKorsalKurirSub, false},
		{auth.RoleKorsalKurirSub, auth.RoleSales, true},
		{auth.RoleKorsalKurirSub, auth.RoleSalesKurirSub, true},
		{auth.RoleKorsalKurirSub, auth.RoleKorsal, false},
		{auth.RoleKorsalKurirSub, auth.RoleAdmin, false},
		{auth.RoleKorsalKurirSub, auth.RoleKeuangan, false},
		{auth.RoleKorsalKurirSub, auth.RoleKurir, false},
		{auth.RoleKorsalKurirSub, auth.RoleKorsalKurirSub, false},
	}
	for _, tt := range tests {
		t.Run(tt.actor+"_"+tt.target, func(t *testing.T) {
			actor := &auth.User{Role: tt.actor, ID: 11}
			if got := CanCreate(actor, tt.target); got != tt.want {
				t.Fatalf("CanCreate(%s,%s)=%v, want %v", tt.actor, tt.target, got, tt.want)
			}
		})
	}
}

func TestVisibilityAndDeletionRemainBranchScoped(t *testing.T) {
	branchA, branchB := int64(4), int64(8)
	korsal := &auth.User{ID: 10, Role: auth.RoleKorsal, AgentID: &branchA}
	ownSales := &auth.User{ID: 11, Role: auth.RoleSales, AgentID: &branchA, KorsalID: intPtr(10)}
	foreignSales := &auth.User{ID: 12, Role: auth.RoleSales, AgentID: &branchB, KorsalID: intPtr(20)}
	if !CanView(korsal, ownSales) || CanView(korsal, foreignSales) {
		t.Fatal("Korsal visibility escaped its assigned downline")
	}
	agen := &auth.User{ID: 4, Role: auth.RoleAgen, AgentID: &branchA}
	downline := &auth.User{ID: 15, Role: auth.RoleAdmin, AgentID: &branchA}
	other := &auth.User{ID: 18, Role: auth.RoleAdmin, AgentID: &branchB}
	self := &auth.User{ID: 4, Role: auth.RoleAgen, AgentID: &branchA}
	if !CanDelete(agen, downline) || CanDelete(agen, other) || CanDelete(agen, self) {
		t.Fatal("Agen deletion scope or self-delete guard changed")
	}
}

func TestCanConvertKorsalToKorsalKurirSubIsBranchAndRoleScoped(t *testing.T) {
	a, b := int64(4), int64(8)
	agent := &auth.User{ID: 4, Role: auth.RoleAgen, AgentID: &a}
	ownKorsal := &auth.User{ID: 10, Role: auth.RoleKorsal, AgentID: &a}
	foreignKorsal := &auth.User{ID: 20, Role: auth.RoleKorsal, AgentID: &b}
	kks := &auth.User{ID: 11, Role: auth.RoleKorsalKurirSub, AgentID: &a}
	if !CanConvertKorsalToKorsalKurirSub(agent, ownKorsal) {
		t.Fatal("same-branch Agen conversion denied")
	}
	if CanConvertKorsalToKorsalKurirSub(agent, foreignKorsal) {
		t.Fatal("cross-Agen conversion allowed")
	}
	if CanConvertKorsalToKorsalKurirSub(agent, kks) {
		t.Fatal("repeat conversion eligibility should be denied by policy")
	}
	if CanConvertKorsalToKorsalKurirSub(ownKorsal, ownKorsal) {
		t.Fatal("self escalation allowed")
	}
}

// TestKorsalKurirSubVisibilityMatchesKorsal pins the isolation requirement: the new role sees exactly its
// own assigned downline, never another coordinator's, and gains no delete right.
func TestKorsalKurirSubVisibilityMatchesKorsal(t *testing.T) {
	branchA, branchB := int64(4), int64(8)
	kks := &auth.User{ID: 30, Role: auth.RoleKorsalKurirSub, AgentID: &branchA}
	ownSales := &auth.User{ID: 31, Role: auth.RoleSales, AgentID: &branchA, KorsalID: intPtr(30)}
	ownSub := &auth.User{ID: 32, Role: auth.RoleSalesKurirSub, AgentID: &branchA, KorsalID: intPtr(30)}
	otherKorsalSales := &auth.User{ID: 33, Role: auth.RoleSales, AgentID: &branchA, KorsalID: intPtr(10)}
	foreign := &auth.User{ID: 34, Role: auth.RoleSales, AgentID: &branchB, KorsalID: intPtr(30)}
	if !CanView(kks, ownSales) || !CanView(kks, ownSub) {
		t.Fatal("Korsal Kurir Sub lost visibility of its own downline")
	}
	if CanView(kks, otherKorsalSales) {
		t.Error("Korsal Kurir Sub must not read a downline belonging to another coordinator")
	}
	// A manipulated korsal_id must not grant cross-Agen visibility for either coordinator role.
	legacyKorsal := &auth.User{ID: 40, Role: auth.RoleKorsal, AgentID: &branchA}
	foreignUnderLegacy := &auth.User{ID: 41, Role: auth.RoleSales, AgentID: &branchB, KorsalID: intPtr(40)}
	if CanView(kks, foreign) || CanView(legacyKorsal, foreignUnderLegacy) {
		t.Error("coordinator visibility must reject cross-Agen targets even when korsal_id is manipulated")
	}
	if CanDelete(kks, ownSales) {
		t.Error("coordinator standing must not grant deletion (Korsal does not have it either)")
	}
	// A Sales may not create anything, and a Korsal Kurir Sub is never a valid child of a Sales.
	if CanCreate(&auth.User{ID: 35, Role: auth.RoleSales}, auth.RoleKorsalKurirSub) {
		t.Error("Sales must not create a Korsal Kurir Sub")
	}
}

func TestCreateValidationRequiresMatchingPasswordAndKorsalData(t *testing.T) {
	actor := &auth.User{ID: 4, Role: auth.RoleAgen, AgentID: intPtr(4)}
	svc := New(nil)
	err := svc.validateCreate(context.Background(), actor, CreateInput{Name: "User", Email: "bad", Phone: "0812", Password: "password1", Confirmation: "password2"})
	domain, ok := err.(*Error)
	if !ok || domain.Status != 422 || domain.Fields["email"] == nil || domain.Fields["password"] == nil {
		t.Fatalf("invalid create request error = %#v", err)
	}
	if err := svc.validateCreate(context.Background(), actor, CreateInput{Role: auth.RoleSales, Name: "User", Email: "u@example.test", Phone: "08123456789", Password: "password1", Confirmation: "password1", KorsalID: intPtr(20)}); err != nil {
		t.Fatalf("valid create request rejected: %v", err)
	}
}

func TestPhoneNormalizerMatchesIdentityNormalizer(t *testing.T) {
	for input, want := range map[string]string{
		"+62 812-3456-7890": "081234567890",
		"6281234567890":     "081234567890",
		"08 (123) 456-7890": "081234567890",
	} {
		if got := NormalizePhone(input); got != want {
			t.Errorf("NormalizePhone(%q)=%q want %q", input, got, want)
		}
	}
}

func intPtr(v int64) *int64 { return &v }
