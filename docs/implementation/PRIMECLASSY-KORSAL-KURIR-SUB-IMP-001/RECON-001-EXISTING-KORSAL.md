# RECON-001 — Existing Korsal Capabilities

Package: `PRIMECLASSY-KORSAL-KURIR-SUB-IMP-001`
Base revision: `60f736d5d0768f0e60e7a583ddce94d66c48f6b3`
Method: delegated read-only recon, with every load-bearing claim re-verified against source in this worktree (marked ✓ below).
Purpose: define the baseline that `korsal-kurir-sub` must reproduce (ODL-KKS-003) and the non-capabilities it must not acquire (ODL-KKS-008, §38).

## Vocabulary

`korsal` has **no legacy alias**: `SlugsFor` special-cases only `sales-kurir-sub`/`sales-kurir` (`auth/permissions.go:40-45`). Any new role slug must be added to `AllRoles` (`permissions.go:25-27`) which is the locked 11-role set asserted by `auth/permissions_test.go:33`.

## 1. Permission map ✓ verified

```go
case RoleKorsal, RoleSales:
        caps = []string{"users.view.network", "orders.view.network", "orders.create"}
```
(`auth/permissions.go:88-89`)

- Korsal and sales share one identical capability set — there is nothing to differentiate them here.
- `sales-kurir-sub` (`permissions.go:113-114`) gets `["users.view.network","orders.create","orders.view.assigned","orders.manage.shipment"]` — note it **lacks `orders.view.network`** but holds the two shipment caps korsal does not have.
- `sheets.manage` appended only for `super_admin, agen, admin` (`permissions.go:116-118`).
- The map is documented at `permissions.go:71-75` as **UX hints only, never a security boundary**. Route gates and service-level checks are the boundary.

**Design consequence.** The union for `korsal-kurir-sub` should be exactly
`["users.view.network","orders.view.network","orders.create","orders.view.assigned","orders.manage.shipment"]`
— korsal's three plus SKS's two shipment caps. Adding anything else would over-grant.

## 2. Route gates that include korsal ✓ spot-verified

Grouped constants in `api/domain_e_routes.go:69-70`:

```go
userRosterRoles := "super_admin,agen,korsal,sales,sales-kurir-sub,admin,keuangan,kurir,koordinator-kurir"
userCreateRoles := "super_admin,agen,korsal,koordinator-kurir"
```

So korsal is a **user-creating role** (list/show/update/reassign roster; create; no delete; no convert). Other gates naming korsal: checkout quote + order create (`api/server.go:123-126`, `148-151`), order list/show/regions (`server.go:129-131`), order cancel (`server.go:133`), assisted CRM order (`server.go:152-153`), dashboard kpis/summary (`domain_e_routes.go:23-24`), reports transactions/crm-visits/network-*/sales (`domain_e_routes.go:152`; `glm_laravel_only_routes.go:155,165,166,168`), `my-customers` (`:163`), CRM read (`domain_e_routes.go:116-120`), consent capture/act (`glm_laravel_only_routes.go:133-141`), refund-recipient (`:100-102`), commissions (`domain_e_routes.go:147-149`), product fee reads (`handlers_product_admin.go:56-58`), referral-code management (`handlers_cms_admin.go:25-31`).

Every korsal gate also contains `sales`, and no gate lists korsal without sales.

## 3. Sub-stock surface ✓ verified — Korsal is entirely absent

`api/server.go:181-192`:

| Endpoint | Allowed roles |
|---|---|
| `GET /sub-stock/my`, `/replenishment-targets` | `sales-kurir-sub` only |
| `POST /sub-stock/requests`, `.../cancel`, `.../receive` | `sales-kurir-sub` only |
| `GET /sub-stock/requests`, `GET .../{id}` | `sales-kurir-sub, agen, admin, gudang` |
| `POST .../{id}/approve`, `.../reject` | **`admin` only** |
| `POST .../{id}/execute` | **`gudang` only** |

This directly satisfies the mandate §15 constraint: a Korsal Kurir Sub may *request, cancel and receive* but must never gain approve/reject/execute. Those two gates must stay untouched.

## 4. Item-level order operations — Korsal cannot

`fulfillment` adjust, `reschedule`, `cancel-eligibility`, `cancel-undelivered`, order status update are `super_admin, agen, admin` (`server.go:132,135-138`); SC-03 add-line is `admin` only (`server.go:134`). Korsal may cancel the **whole** order only when `orders.korsal_id = actor` (`orders/lifecycle.go:521-524`).

## 5. Hierarchy ✓ verified

```go
case actor.IsRole(auth.RoleKorsal):
        return target == auth.RoleSales || target == auth.RoleSalesKurirSub
```
(`users/users.go:107-108`)

- Created rows get `parent_id = actor`, `korsal_id = actor` (`users.go:473-482`); a korsal may submit only its own `korsal_id` (`users.go:419-421`).
- Referral prefix for korsal-created accounts is `KO-` (`users.go:285-291`; `profile/profile.go:217`).
- Downline definition is consistently `users.korsal_id = actor` with seller slugs `('sales','sales-kurir-sub')` (+legacy `sales-kurir`): `crm/writes.go:617-624`, `reporting/kpis.go:146`, `users/users.go:129-131`.
- `Reassign` requires target sales/SKS and the new korsal to be a same-branch korsal (`users.go:673-681`); `user_closures` is attached on create (`users.go:806-816`) and re-attached under lock on reassign (`users.go:702-804`), rejecting cycles.
- `kpiTeam` requires `actor.AgentID` else `ErrForbidden` (`kpis.go:141-143`).

## 6. CRM asymmetry

Read: own + downline within its Agent (`crm/crm.go:49-56`). Create: own-owned (`crm/writes.go:49-51`, `95-113`). **Edit asymmetry**: profile fields editable across the downline (`crm/writes.go:62-79`, Owner decision 2026-12-04), but visits / archive / link / consent-capture remain **owner-only** (`writes.go:54-59`, `crm/link.go:442-444`, `540-542`).

## 7. Reporting

- Order scope: `o.agent_id=? AND (o.korsal_id=? OR o.konsumen_id=?)` (`reporting/reporting.go:329-333`).
- `team_commissions` emitted **only** when `actor.Role == "korsal"` (`reporting/kpis.go:52`) via `kpiTeam` (`:144-188`).
- `CommissionRoles("korsal") = ["sales"]` (`reporting/reporting.go:36`).
- `NetworkTransactions`: korsal satisfies `seeSales` but not `seeKorsal` (`reports2.go:947-948`).
- Not reachable: `GET /reports/korsal`, `/reports/fees/sales-korsal`, `/reports/network-summary`, finance/couriers/customers/payment-status (`glm_laravel_only_routes.go:159,162,164,153-171`).

## 8. Frontend

- `navConfig.ts`: visible to korsal — dashboard, orders, my commissions, user roster (via `users.view.network`), CRM customers, follow-ups, visit funnel, sales report, orders report, network report, my customers, view website. Hidden: reports hub (`:283-288`), korsal-report (`:292-296`), **Stok Sub Saya (`:158-162`)**, dispatch, import, Google Sheets.
- Route guards in `router/routeDefs.ts` mirror §2; enforced with OR-semantics (`router/index.ts:64-76`).
- **There is no closed role union type** — `AuthUser.role: string` (`api/types.ts:366`), so the frontend needs list/label edits, not a type change.
- Label is hardcoded `ROLE_LABELS.korsal = 'Korsal'` in `layouts/DashboardLayout.vue:109`, duplicated in `views/dashboard/UserManagementView.vue:74`; child-role matrix `['sales','sales-kurir-sub']` at `UserManagementView.vue:25-26`. `id.ts` has no `roles.korsal` key.

## 9. Korsal baseline — what `korsal-kurir-sub` must reproduce

1. Capabilities `users.view.network`, `orders.view.network`, `orders.create` (+ SKS's two shipment caps, per §1).
2. Network-scoped order browse with financial fields.
3. Order creation for self and for downline konsumen; CRM-assisted with typed destination only.
4. Whole-order cancel when `orders.korsal_id = self`.
5. Payment-proof submit / pay-on-behalf for non-CRM downline orders, `paid_by=korsal`, cash-receiver validity.
6. Invoice PDF as non-owner upline.
7. User roster of downline; create only `sales` and `sales-kurir-sub`; reassign in branch; no delete; no convert.
8. CRM read own+downline, create own, edit profile fields downline-wide; owner-only visits/archive/link/consent capture.
9. Assisted return and refund-recipient evidence within its chain.
10. Consent capture/withdraw/dispute (not reinstate).
11. `sales`-role commission visibility for self + downline.
12. Reports: dashboard KPIs incl. `team_commissions`, summary, transactions, sales roster, my-customers, crm funnel, network transactions + series.
13. Product fee reads and own referral-code management.
14. Nav/route union in §8.

## 10. Explicit non-capabilities to preserve (§38 security boundary)

No shipment/delivery operation, no sub-stock approve/reject/execute, no item-level fulfillment/cancel/reschedule, no order status update, no SC-03 add-line, no pay-on-behalf for CRM-origin orders (`orders/payment.go:2133-2136`), no normal return filing (konsumen-only), no address CRUD, no consent reinstate, no user delete, no sales→SKS conversion (`users.go:935-937`), no Google Sheets/transaction import, no korsal-report/network-summary/finance visibility.

## Pending from other recon

Sub Location provisioning validator, seller-role unions elsewhere, and the complete role-check inventory are covered by RECON-002/003/004 which had not returned when this file was written.
