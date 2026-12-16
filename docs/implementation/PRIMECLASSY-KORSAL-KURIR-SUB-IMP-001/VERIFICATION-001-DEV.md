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

## Added after the §43 inventory fixture and the two policy fixes

Fixture (`primeclassy_kks_dev` only): Transit stock for product 23 (BCCB) set to **1000**; Sub Location 6
owned by user 279 started at 0.

| # | Check | Result | Evidence |
|---|---|---|---|
| 07 | Stock request chain | **PASS** | approve as admin 17 → OK; execute as gudang 25 → OK; receive as KKS 279 → OK. Request 4 `received`, `executed_by=25`, `received_by=279` |
| 07b | Stock arithmetic | **PASS** | Transit `1000 → 995`; Sub row `quantity=5`; movements `transfer_out -5` / `transfer_in +5` |
| §15 | Owner cannot approve own request | **PASS** | KKS `POST /sub-stock/requests/1/approve` → **403** |
| 08/11 | Personal order on Sub source | **PASS** | `POST /orders` as KKS → `201` (order 1152); item 1054 `stock_source=sub`, `sub_location_id=6` |
| 11 | Self-delivery shipment shape | **PASS** | shipment 1000001151 `delivery_mode=self_sub`, `self_delivered_by_user_id=279`, `courier_id=NULL`, `pending` |
| 12 | No double deduction | **PASS** | after ordering 2 units Sub physical stays **5**; `sub_stock_reservations` id 5 `active`, `quantity=2`, bound to `order_item_id=1054` |
| 12b | Courier profile provisioning | **PASS** | `couriers` id 12 (`internal`, `user_id=279`) created for the new role, mirroring SKS |
| 12c | `self_sub` excluded from dispatch | **PASS** | `GET /dispatch` → 0 entries; `GET …/eligible-couriers` → `[]`; `PATCH …/courier` with real kurir id 5 → **422 "Pengiriman self-delivery tidak dapat ditugaskan ke kurir."**, `courier_id` stayed NULL |

Two defects surfaced by running these scenarios, both fixed before this commit:

1. `canCreateOrder` (OrderPolicy::create mirror) left the new role out of its **self-purchase** arm, so a
   Korsal Kurir Sub buying for itself got 403 even though the `POST /orders` route gate admitted it (`3ba02f6`).
2. Four role whitelists are Go variables assigned on lines without `RequireRole(`, which the mechanical route
   pass missed (`8654b81`).

Environment correction recorded: the first API image baked `backend/.env` into its layer, so it connected as
`primeclassy_app` and hit `TRIGGER command denied` on the new schema. Resolved by granting that user privileges
on `primeclassy_kks_dev`, matching the real DEV setup — not a code change.

## Delivery completion, commissions and duplication (image `pc-kks-api:kks-004`)

| # | Check | Result | Evidence |
|---|---|---|---|
| 11 | Dispatch by the owner | **PASS** | `PATCH /shipments/1000001151/items/1054/status` `dikirim` → 200 |
| 11b | Proof mandatory for executors | **PASS** | `terkirim` without proof → **422** "Kurir wajib mengunggah bukti pengiriman…" (the branch uses `auth.IsSubInventoryRole`) |
| 11c | Delivery completed | **PASS** | `terkirim` with `proof=@proof.png` → 200; shipment `status=delivered`, `courier_id` still NULL |
| 12 | Consumption without double deduction | **PASS** | Sub physical **5 → 3** on dispatch; reservation row `consumed`; Transit unchanged at 995 |
| 15/16 | Personal sales commission | **PASS** | `commissions` for order 1152: `11 agent 10.000`, **`279 sales 8.000 approved`** — proves the `konsumenIsChainRole` fix, the KKS credits itself |
| 12d/§29 | Self-delivery commission | **PASS** | **`279 courier 4.000 approved`** written by the existing courier path — no new insert site, no new ledger role |
| 17 | Network view | **PASS** | `GET /dashboard/kpis` → `team_commissions` present, members = self(279) + 280 `sales` + 281 `sales-kurir-sub`, totals 8.000; `deals.count=1 value=1.358.350`. The new role is the **anchor**, not a descendant seller, so no member is counted twice |
| 18 | Replay/duplication | **PASS** | second `terkirim` → **422** "Transisi status order dari \"terkirim\" ke \"terkirim\" tidak diperbolehkan."; still exactly **1** courier row (4.000) and Sub stays 3 |

A third gate-class miss was found here: `shipGate`, `receiptGate`, `kurirAllGate` and the refusal hand-back route
listed the executor family without the new role, so a Korsal Kurir Sub could create a `self_sub` shipment but
could not move it (403). Fixed in `d2c2957`. The descendant-seller slug lists (Google Sheets sales dataset,
transaction-import role filter) were again deliberately left alone — a coordinator is not a downline seller.

## Still pending in this phase

Scenarios 13–14 (return, cancellation reversal), 19–20 (CRM scope, remaining dashboard payloads), 23
(cross-Agen denial), 24 (existing-role preservation sweep), 25 (historical inventory protection), 26 (Admin
schedule edit), plus browser-level SPA verification for the new role's screens.
