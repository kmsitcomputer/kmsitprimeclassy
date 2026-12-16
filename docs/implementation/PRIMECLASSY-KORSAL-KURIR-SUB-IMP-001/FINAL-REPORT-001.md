# FINAL-REPORT-001 — Korsal Kurir Sub (ODL-KKS-001…011)

**Status: implemented, verified, deployed to DEV-isolated and PRODUCTION. Production carries the role with zero
accounts assigned, as authorised.**

Date: 2026-12-16 · Package: `PRIMECLASSY-KORSAL-KURIR-SUB-IMP-001` · Branch: `feat/korsal-kurir-sub-imp-001`

## 1. What was delivered

A twelfth role `korsal-kurir-sub` = existing **Korsal** standing **plus** the Sub-ownership and self-delivery
capability group of existing **Sales-Kurir-Sub**, across registry, RBAC, hierarchy, user management, inventory,
order lifecycle, self-delivery, commission and reporting, backend and frontend, with one additive migration, and
deployed.

| Layer | Change |
|---|---|
| Registry | `RoleKorsalKurirSub`, `AllRoles` (11→12), `Permissions()` case, helpers `KorsalSlugs/IsKorsalRole`, `SubInventorySlugs/IsSubInventoryRole` |
| Migration | `004_korsal_kurir_sub_role.sql` (guarded single row) |
| Hierarchy | `agen → korsal-kurir-sub`; `korsal-kurir-sub → sales, sales-kurir-sub`; roster scope, `korsal_id` validation (2 SQL sites), reassign anchor, `KO-`-family prefix `KKS-`, internal courier provisioning |
| Sub inventory | owner eligibility, request create/cancel/receive, self-scoped reads (index + detail), owner picker query and label, 7 route gates |
| Checkout | Sub stock-source admission, self-purchase chain role, `OrderPolicy::create` arms |
| Self-delivery | executor allowlists, proof requirement, candidate query, `resolveSksExecutor`, `assignCourierTx`, receipt gating, 4 courier-family route gates |
| Commission/reporting | `CommissionRoles → [sales, courier]`, commission scope, KPI `team_commissions` anchor, order scope, rosters, network seller roles, headcounts, 11 SQL chain lists, 2 Sheets datasets |
| CRM/consent | network read scope, write arms, link/consent gates, refund recipient, assisted return |
| Frontend | role union in `api/users.ts`, labels in 3 maps, `DASHBOARD_ROLES`, 26 nav/route lists, stock source selector, checkout, catalog availability, courier dashboard, order detail, user management, dashboard cards + data loads |
| Docs | `docs/05` §2/§30 (LOCKED 11→12 + HierarchyRules), `docs/04` §1, `docs/09`, `docs/16`, `AGENTS.md` §12, plus this package |

## 2. Verification evidence

**Static / automated**

- `go build ./...`, `go vet ./internal/...`, `gofmt -l` clean.
- `go test -p 1` passes for auth, users, inventory, orders, dispatch, reporting, crm, consent, profile, catalog,
  transactionimport, api against `primeclassy_testing`.
- New tests: locked 12-role set, `SubInventoryVocabulary`, `KorsalStanding`, `CommissionRoles` mapping,
  `KorsalKurirSub` permissions + forbidden-cap list, `CanCreate` matrix and visibility parity.
- Frontend: `npm run type-check` clean, `npm run build-only` succeeded, 37 vitest cases across
  CheckoutView.stockSource, CatalogStockSource, ProfileView, DashboardHomeView, KurirDashboardView.

**Live behaviour (isolated stack, never the Owner's DEV stack)** — scenarios 01–12, 14–20, 23–26:
role creation via API, authentication and permission payload, Sales and SKS descendants with closure, Sub
Location provisioning through the admin path, request chain approve→execute→execute-by-gudang→receive with
**Transit 1000→995 and Sub 0→5**, owner cannot approve own request (403), personal Sub order created with
`self_sub` shipment (`courier_id NULL`), reservation active without double deduction, delivery completed only
with proof, **sales 8.000 + courier 4.000** credited to the new account through the existing ledger paths,
`team_commissions` anchoring on it with no double count, replayed delivery rejected leaving one courier row,
order cancellation releasing the reservation once, Sub requests scoped to the owner only, and the `self_sub`
shipment absent from dispatch with courier assignment refused (422).

**Production** — `roles=12`, `users with role_id=12 = 0`, healthz ok, public site 200, no ERROR/panic in
api/worker logs, RestartCount 0, baseline reconciled with no decreased count (orders 824, commissions 2909,
shipments 824 unchanged; roles the only intended delta). See DEPLOYMENT-001.

## 3. Findings that contradict the mandate's own references

These are recorded rather than silently worked around:

1. **`main` was not the production baseline.** The mandate names `21071a0` (2026-12-04). Production actually ran
   `fix/coordinator-courier-dispatch` @ `60f736d` (2026-12-06), **10 commits ahead and never pushed**. Building
   from `main` would have reverted live dispatch/courier features. Owner decision: push that branch, then base
   on it. Pushed: `60f736d5d0768f0e60e7a583ddce94d66c48f6b3`.
2. **DEV runtime names differ from the mandate.** Services are `primeclassy-go-{api,worker,spa,nuxt}` with DB
   container `primeclassy-mariadb`, not `primeclassy-go-local-*`; DEV images are built (not bind mounts) and
   `compose.yaml` requires `backend/.env` to exist.
3. **The role package collides with a live feature stack.** DEV was mid-use by `courier-assigned-orders`
   (override file + pinned spa tag). Owner decision: separate isolated stack; nothing of that work was touched.
4. **"Follow Korsal commission rules" has no literal referent.** No `korsal` beneficiary_role and no korsal fee
   configuration exists; korsal value comes from the `sales` ledger plus read-time downline projection.
   Interpreted as "same ledger, same projection" (DESIGN-001 D3/D5) — no new rate introduced, per the mandate's
   own prohibition.
5. **Production cannot evidence the self-delivery/sub-stock scenarios.** At baseline: 782 shipments all
   `delivery_mode='standard'`, 1 Sub Location, 0 Sub stock rows, 0 Sub reservations. Creating such data in
   production is forbidden by the mandate. So behavioural proof is DEV-isolated, and production shows role and
   configuration availability only. Gates 12, 13, 21, 32 are reported on that basis, not as production PASS.
6. **Invoice config decision of 2026-12-11 landed per-branch, not global.** `invoice_configs` holds one row with
   `agent_id=11`, although "global for all agents" was the intent. Flagged; out of scope here.

## 4. Defects found by running the system, not by reading it

Four distinct classes of missed role list — each escaped a static sweep and only appeared as a live 403/leak:

| Class | Example | Symptom | Fix |
|---|---|---|---|
| Variable-assigned route lists | `userCreateRoles`, `crmRead`, `commissionRoles` | KKS could not create a Sales (403) | `8654b81` |
| Policy-internal `IsRole` lists | `canCreateOrder` self-purchase arm | KKS buying for itself → 403 | `3ba02f6` |
| Gates naming SKS but not Korsal | `shipGate`, `receiptGate`, `kurirAllGate`, hand-back | could create `self_sub` shipment, could not move it | `d2c2957` |
| Read-scope filters | `handlers_inventory.go` ×2, `loadSubRequestForViewer` | **listed another owner's Sub requests** (user 140 visible) | `f7e6b21` |

The fourth was a genuine isolation weakness against the mandate's own intent, found only by asserting the
expected row set.

## 5. Open items and risks

1. **Pre-existing cross-Agen gap** in `CanView`'s korsal arm (checks `korsal_id` without an agent boundary).
   Applies identically to Korsal; not changed here. Test asserts parity instead of a stricter rule. **Owner
   decision needed.**
2. **Worker image was five days behind the API** (`bfd3ab8`, 2026-12-01 vs 2026-12-06). This deploy aligned it,
   which also delivered the Dec-6 coordinator-dispatch code to the worker — a behaviour change outside this
   feature. Watch background jobs.
3. **Browser check for role conversion:** Safari WebDriver authenticated as the seeded Agen in an isolated
   SPA/API stack backed only by `primeclassy_testing`, converted a synthetic same-branch Korsal, accepted the
   confirmation, and verified the success message and refreshed Korsal Kurir Sub role. The synthetic account,
   Sub Location, courier, audit rows, and sessions were removed after the run. This does not cover every KKS
   dashboard screen or prove external shipment/payment-provider behaviour.
4. **Production behavioural verification of this role is inherently limited** — see finding 5 above. First real
   account should be created deliberately, with a Sub Location assigned by agen/admin.
5. **Sub return coverage:** CRM-origin KKS return request/replay and KKS physical inspection/restock/replay now
   have separate isolated integration evidence. The physical restock path is not combined with the 1,000/100/50
   order fixture, and Sub-sourced items remain blocked from office `cancel-undelivered` by the existing
   `sub_sourced` rule. No external refund transfer was performed.
6. `go.mod` marks several directly-used modules as `// indirect`; left untouched to keep this package's diff
   clean.
7. Two role-capability areas intentionally untouched, so the new role keeps Korsal's existing limits:
   `PayOnBehalf` for CRM-origin orders, and `paid_by` declaration semantics.

## 6. Rollback

See ROLLBACK-001. Code revert and role-row removal are independent; the full dump is restore-verified.
