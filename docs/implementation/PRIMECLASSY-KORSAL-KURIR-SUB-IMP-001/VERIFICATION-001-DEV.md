# VERIFICATION-001 — DEV isolated stack (in progress)

Revision verified: `8654b81` on `feat/korsal-kurir-sub-imp-001` (base `60f736d`).
Owner decision applied: **separate stack**, so the existing `primeclassy-go-local` DEV containers and their
`/tmp/pc-courier-assigned-orders.override.yaml` were **not** touched.

## Isolated environment actually used

| Item | Value |
|---|---|
| Database | `primeclassy_kks_dev` — clone of `primeclassy_go_local` (131 tables, 24.3 MB) |
| Migration state | `001..004` applied; `roles` = **12** rows; row `12 korsal-kurir-sub / Korsal Kurir Sub` |
| API image | `pc-kks-api:kks-002`, digest `sha256:99e4d03640e6…` |
| Container / port | `pc-kks-api`, `127.0.0.1:18092` |
| Session cookie | `pc_sid_kks` (distinct from DEV `pc_sid_local`, no cookie collision) |
| Test accounts | passwords re-hashed **inside the isolated DB only**, using `auth.HashPassword`. Never DEV, never production |

## Scenario results so far

| # | Scenario | Result | Evidence |
|---|---|---|---|
| 01 | Role creation via existing user management | **PASS** | `POST /api/v1/users` as agen → `201`, user `279`, `role=korsal-kurir-sub`, `parent_id=11`, `korsal_id=null`, `agent_id=11`, `referral_code=KKS-EECE6V` |
| 02 | Authentication | **PASS** | login ok; `permissions = [users.view.network, orders.view.network, orders.create, orders.view.assigned, orders.manage.shipment]` — exactly the designed union |
| 03 | Sales descendant | **PASS** | `POST /users` **as the KKS itself** → `201`, user `280`, `korsal_id=279`, `parent_id=279` |
| 04 | Sales-Kurir-Sub descendant | **PASS** | → `201`, user `281`, `korsal_id=279` |
| 05 | Sub Location ownership | **PASS** | `GET …/eligible-owners` lists 279 with `role=korsal-kurir-sub`; `POST /warehouse/sub-locations` → `201`, location `id=6`, `owner_user_id=279` |
| 06 | Stock request create | **PASS** | `POST /sub-stock/requests` → `201`, request `id=4`, direction `replenish` |
| 21/22 | Descendant & cross-user stock isolation | **PASS** | child Sales on `?stock_source=sub` → **403**; `GET /sub-stock/my` as that Sales → **403** |
| — | Authorization boundary check on sub-stock route | **PASS** | KKS `GET /sub-stock/my` reached the handler (404 "belum memiliki Sub Location aktif" before provisioning, then admitted after) — proves the role gate, not a bypass |
| — | Migration idempotency | **PASS** | ledger row deleted then re-applied in `primeclassy_testing`; still exactly **1** role row |

## Security boundaries confirmed still closed

`POST /sub-stock/requests/{id}/approve|reject` remain `admin`-only and `.../execute` remains `gudang`-only, so a
Korsal Kurir Sub cannot approve or execute its own request (ODL-KKS requirement, docs/05 §15). Payment
verify/settle remain `super_admin`/`keuangan`.

## Defect found and fixed during this verification

Scenario 03 initially failed with 403. Cause: four role lists are assigned to **variables** on lines without
`RequireRole(`, so the mechanical pass missed `userCreateRoles`, `userRosterRoles`, `crmRead`,
`commissionRoles`. Fixed in `8654b81`. Recorded because it validates the mandate's insistence on a per-site
audit: grep-by-construct under-reports, runtime scenario testing catches it.

## Environment notes (reproducible, not code issues)

1. `go test ./internal/api/` fails with "csrf-cookie did not set the session cookie" **whenever
   `backend/.env` is present** in the module root. Verified both directions: base commit fails with it, this
   branch passes without it. Run scoped Go tests with the file absent.
2. `go test` on several packages needs `-p 1`; the integration harness takes an exclusive lock on
   `primeclassy_testing` and otherwise reports "test database is already owned by another runner".
3. The app refuses `APP_ENV=local` against a `*_testing` database, so the runtime clone is named
   `primeclassy_kks_dev` while Go tests keep using `primeclassy_testing`.

## Still pending in this phase

Scenarios 07 (transfer/handover/receipt), 08–12 (personal order on Sub source, descendant order sources,
self-delivery `self_sub`, no double deduction), 13–14 (return, cancellation reversal), 15–18 (commission
personal / network / self-delivery / duplication), 19–20 (CRM, dashboard payloads), 23 (cross-Agen denial),
24 (existing-role preservation sweep), 25 (historical inventory protection), 26 (Admin schedule edit), plus
the §43 inventory-isolation fixture with the 1000/100/50 numbers.
