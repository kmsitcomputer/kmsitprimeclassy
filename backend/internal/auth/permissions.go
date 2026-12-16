package auth

import "strings"

// Role slugs. These mirror App\Models\Role — the locked role vocabulary from docs/05 §1, extended to 12 by
// ODL-KKS-001 (Owner, 2026-12-16) which adds Korsal Kurir Sub.
const (
	RoleSuperAdmin       = "super_admin"
	RoleAgen             = "agen"
	RoleKorsal           = "korsal"
	RoleSales            = "sales"
	RoleSalesKurirSub    = "sales-kurir-sub"
	RoleKonsumen         = "konsumen"
	RoleAdmin            = "admin"
	RoleKeuangan         = "keuangan"
	RoleKurir            = "kurir"
	RoleKoordinatorKurir = "koordinator-kurir"
	RoleGudang           = "gudang"
	RoleKorsalKurirSub   = "korsal-kurir-sub"

	// legacySalesKurir is the pre-rename spelling still present in old rows.
	legacySalesKurir = "sales-kurir"
)

// AllRoles is the locked role set (docs/05 §1). Used by the parity test to prove the Go and Laravel
// role vocabularies have not diverged.
var AllRoles = []string{
	RoleSuperAdmin, RoleAgen, RoleKorsal, RoleSales, RoleSalesKurirSub, RoleKonsumen,
	RoleAdmin, RoleKeuangan, RoleKurir, RoleKoordinatorKurir, RoleGudang, RoleKorsalKurirSub,
}

// SubInventorySlugs is every stored slug that may own a Sub Location and self-deliver its own Sub-sourced
// orders. Use it in `r.slug IN (...)` lookups so Korsal Kurir Sub is admitted wherever Sales Kurir Sub is,
// without re-listing the legacy rename spelling at each call site.
func SubInventorySlugs() []string {
	return append(SlugsFor(RoleSalesKurirSub), RoleKorsalKurirSub)
}

// IsSubInventoryRole is the canonical single-point test for the Sub-inventory / self-delivery capability
// group. Prefer it over comparing a raw `r.slug` read against one literal, which silently drops the legacy
// spelling.
func IsSubInventoryRole(slug string) bool {
	switch CanonicalSlug(slug) {
	case RoleSalesKurirSub, RoleKorsalKurirSub:
		return true
	}
	return false
}

// KorsalSlugs is every slug that holds Korsal standing in the network, i.e. may parent Sales and be recorded
// as `users.korsal_id` / `orders.korsal_id`. ODL-KKS-002 puts Korsal Kurir Sub at the same standing as
// Korsal, so any check that asks "is this user a korsal?" must use this pair — otherwise a Sales created
// under a Korsal Kurir Sub fails validation while the same shape under a Korsal passes.
func KorsalSlugs() []string {
	return []string{RoleKorsal, RoleKorsalKurirSub}
}

// IsKorsalRole reports whether the slug holds Korsal standing. Unlike the Sub-inventory group, the plain
// Sales-Kurir-Sub is deliberately not included: it is a seller, not a coordinator.
func IsKorsalRole(slug string) bool {
	switch CanonicalSlug(slug) {
	case RoleKorsal, RoleKorsalKurirSub:
		return true
	}
	return false
}

// CanonicalSlug maps a stored slug to its canonical spelling (Role::canonicalSlug).
func CanonicalSlug(slug string) string {
	if slug == legacySalesKurir {
		return RoleSalesKurirSub
	}
	return slug
}

// SlugsFor returns every stored spelling of a canonical slug, for `IN (...)` queries that must keep
// matching during the rename window (Role::slugsFor).
func SlugsFor(canonical string) []string {
	if canonical == RoleSalesKurirSub {
		return []string{RoleSalesKurirSub, legacySalesKurir}
	}
	return []string{canonical}
}

// SellerSlugs is every slug that counts as a Sales seller (Sales-Kurir-Sub inherits all Sales rights).
func SellerSlugs() []string {
	return append([]string{RoleSales}, SlugsFor(RoleSalesKurirSub)...)
}

// IsRole reports whether the user's canonical role matches any of the given slugs.
func (u *User) IsRole(slugs ...string) bool {
	mine := CanonicalSlug(u.Role)
	if mine == "" {
		return false
	}
	for _, s := range slugs {
		if CanonicalSlug(s) == mine {
			return true
		}
	}
	return false
}

// HasAnyRole is the middleware-level check used by `role:` route groups (EnsureRole).
func (u *User) HasAnyRole(slugs ...string) bool { return u.IsRole(slugs...) }

// Permissions is the frontend capability-hint map (App\Support\PermissionMap).
//
// These are UX hints only. Every capability here is independently enforced server-side by the route's
// role group and by ownership checks in the domain layer — the map is never a security boundary.
func Permissions(roleSlug string) []string {
	var caps []string
	switch CanonicalSlug(roleSlug) {
	case RoleSuperAdmin:
		caps = []string{
			"system.config.manage", "system.payment.manage", "system.shipping.manage", "system.cms.manage",
			"users.view.all", "orders.view.all", "orders.manage.status", "orders.manage.payment",
			"orders.manage.fulfillment", "orders.manage.shipment", "orders.cancel",
		}
	case RoleAgen:
		caps = []string{
			"users.view.network", "stock.view.own", "stock.manage",
			"orders.view.network", "orders.manage.status", "orders.manage.payment",
			"orders.manage.fulfillment", "orders.manage.shipment", "orders.cancel", "orders.create",
		}
	case RoleKorsal, RoleSales:
		caps = []string{"users.view.network", "orders.view.network", "orders.create"}
	case RoleKonsumen:
		caps = []string{"orders.view.own", "orders.create"}
	case RoleAdmin:
		caps = []string{
			"users.view.network", "stock.view.own", "stock.manage",
			"orders.view.network", "orders.manage.status",
			"orders.manage.fulfillment", "orders.manage.shipment", "orders.cancel",
		}
	case RoleKeuangan:
		// Separation of duties: financial operations only, never operational progression and never
		// system configuration (docs/05 §1).
		caps = []string{
			"users.view.network", "orders.view.network",
			"finance.view", "finance.payment.verify", "finance.cod.settle",
			"finance.dp.verify", "finance.dp.settle",
			"finance.refund.manage", "finance.additional.manage", "finance.report.view",
		}
	case RoleKurir:
		caps = []string{"orders.view.assigned", "orders.manage.shipment"}
	case RoleKoordinatorKurir:
		caps = []string{"users.view.network", "orders.view.network", "orders.manage.shipment"}
	case RoleGudang:
		caps = []string{"stock.view.own", "orders.view.assigned"}
	case RoleSalesKurirSub:
		caps = []string{"users.view.network", "orders.create", "orders.view.assigned", "orders.manage.shipment"}
	case RoleKorsalKurirSub:
		// Korsal's network view + create rights, plus the shipment caps Sales Kurir Sub holds. Nothing
		// beyond that: fulfilment editing, status changes and Sub-request approval stay out (docs/05 §15,
		// ODL-KKS-008).
		caps = []string{
			"users.view.network", "orders.view.network", "orders.create",
			"orders.view.assigned", "orders.manage.shipment",
		}
	}
	switch CanonicalSlug(roleSlug) {
	case RoleSuperAdmin, RoleAgen, RoleAdmin:
		caps = append(caps, "sheets.manage")
	}
	return caps
}

// ParseRoleList parses the `role:a,b,c` middleware argument.
func ParseRoleList(param string) []string {
	var out []string
	for _, part := range strings.Split(param, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
