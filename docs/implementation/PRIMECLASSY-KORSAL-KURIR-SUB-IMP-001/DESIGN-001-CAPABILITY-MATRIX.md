# DESIGN-001 — Capability matrix and design decisions

Package: `PRIMECLASSY-KORSAL-KURIR-SUB-IMP-001`
Sources: RECON-001 (Korsal), RECON-004 (Sales-Kurir-Sub mechanisms), RECON-005 (commission), plus the
repo-wide registry audit.

## 1. Capability matrix (§40 requirement)

| Capability | Konsumen | Sales | Sales-Kurir-Sub | **Korsal** | **Korsal Kurir Sub (new)** | Koordinator Kurir | Admin | Agen |
|---|---|---|---|---|---|---|---|---|
| `users.view.network` | – | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| `orders.view.network` | – | ✓ | – | ✓ | ✓ | – | ✓ | ✓ |
| `orders.create` | ✓ | ✓ | ✓ | ✓ | ✓ | – | ✓ | ✓ |
| `orders.view.assigned` | – | – | ✓ | – | ✓ | ✓ | ✓ | ✓ |
| `orders.manage.shipment` | – | – | ✓ | – | ✓ | ✓ | ✓ | ✓ |
| Own Sub Location ownership | – | – | ✓ | – | ✓ | – | – | – |
| `GET /sub-stock/my` + replenishment targets | – | – | ✓ | – | ✓ | – | – | – |
| Create / cancel / receive own Sub request | – | – | ✓ | – | ✓ | – | – | – |
| **Approve / reject** Sub request | – | – | – | – | **–** | – | ✓ | – |
| **Execute** Sub request (stock move) | – | – | – | – | **–** | – | – | – (gudang) |
| See Sub requests of others in branch | – | – | – | – | **–** (self only) | – | ✓ | ✓ |
| Own Sub stock used for own transactions | – | – | ✓ | – | ✓ | – | – | – |
| Descendant transactions using **its** Sub stock | – | – | – | – | **–** | – | – | – |
| Self-deliver own Sub-sourced order (`self_sub`) | – | – | ✓ | – | ✓ | – | – | – |
| Be assigned a normal kurir shipment | – | – | ✓ | – | ✓ | ✓ | – | – |
| Item-level fulfillment / cancel-undelivered / reschedule | – | – | – | – | **–** | – | ✓ | ✓ |
| `team_commissions` (network KPI) | – | – | – | ✓ | ✓ | – | – | – |
| Commission ledger visible | – | sales | sales, courier | sales | **sales, courier** | courier | sales, courier | agent, sales, courier |
| Create which child roles | – | – | – | sales, sks | **sales, sks** | kurir | – | all branch roles |
| Whole-order cancel | own | own sale | own sale | own network | own network | – | branch | branch |
| Shipment receipt print | – | – | own self_sub | – | own self_sub | ✓ | ✓ | ✓ |

"–" for Korsal Kurir Sub in approve/reject/execute/fulfillment rows is the **security boundary** the mandate
requires to stay closed (§15, §38) — verified live in VERIFICATION-001 (403/422 observed).

## 2. Design decisions and their justification

**D1 — Two capability-group helpers instead of ~30 literal edits.**
`auth.KorsalSlugs()/IsKorsalRole()` (coordinator standing) and `auth.SubInventorySlugs()/IsSubInventoryRole()`
(Sub ownership + self-delivery). Rationale: the mandate forbids a parallel RBAC architecture (§8) but also
forbids search-and-replace (§35). Helpers extend the existing `SlugsFor`/`SellerSlugs` pattern in the same file,
and they fix a latent bug class for free: several raw comparisons only accepted `sales-kurir-sub` and silently
excluded the legacy `sales-kurir` spelling.

**D2 — New role is a Korsal with an added capability group, not a "Sales-Kurir-Sub with more rights".**
Consequence: everywhere a switch dispatches on role, `korsal-kurir-sub` joins the **korsal arm**, never the
sales/sks arm. Two places deliberately keep it out of a descendant-seller list (§D5).

**D3 — `CommissionRoles(korsal-kurir-sub) = ["sales","courier"]`.**
There is no `korsal` value in `commissions.beneficiary_role` (only `agent`,`sales`,`courier`), and no korsal
fee config exists. So korsal value is carried by the existing **sales** ledger via attribution fallback, and the
delivery entitlement by the existing **courier** ledger. No rate, amount source, or insert site was added
(ODL-KKS-009).

**D4 — Ledger writers untouched.** The courier commission write has no role test and dedupes on
`(order_item_id, 'courier')`; adding a second insert site for the new role would bypass that guard and risk
double-crediting. Verified live: replaying delivery produced 422 and still exactly one courier row.

**D5 — Anchor vs descendant distinction.** The new slug was added to the `kpiTeam` **anchor** set
(`actor.Role == "korsal"` arms) but deliberately **not** to the descendant-seller slug lists
(`kpis.go:146`, Google Sheets sales dataset, transaction-import role filter). If it were added there, the same
`sales` rows could surface twice for one actor.

**D6 — Referral prefix `KKS-`.** Two independent prefix maps exist (`users.go`, `profile.go`); both updated.
Without the profile entry, referrer-code regeneration returned 403 for the new role. Prefixes are only
generated, never parsed, so a new prefix is safe.

**D7 — No auto-provisioning.** Sub Location creation stays an `agen`/`admin` action, matching existing Sales
Kurir Sub behaviour; the mandate asks for eligibility, not automation. Internal `couriers` profile creation on
user create **was** extended, because self-delivery requires it.

**D8 — Migration is data-only.** `roles` is a data table; the 12th role needs one row. Additive, guarded, no
schema change, so `docs/09-DATABASE-MODEL.md` needed only the count note.

## 3. What was deliberately not changed

- Any fee amount, percentage, or configuration source.
- `commissions.beneficiary_role` enum (no `korsal` value introduced).
- Approve/reject/execute gates for Sub stock requests.
- `PayOnBehalf` for CRM-origin orders (stays sales/SKS; korsal standing was not extended there).
- Payment verify/settle roles, invoice PDF attribution logic, and the storefront (no role logic exists there).
- The pre-existing cross-Agen gap in `CanView` — recorded in FINAL-REPORT as technical debt rather than
  silently changing existing Korsal behaviour.
