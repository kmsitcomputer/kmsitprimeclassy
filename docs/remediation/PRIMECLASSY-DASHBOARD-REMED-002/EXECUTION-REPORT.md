# PRIMECLASSY-DASHBOARD-REMED-002 — Execution Report

Status: source remediation, scoped verification, DEV deployment and production deployment complete. Authenticated role-by-role acceptance remains unverified because no role sessions were supplied.

## Scope and recon

- Dashboard role variants are shaped in `frontend/src/views/dashboard/DashboardHomeView.vue`; backend handlers retain role scope.
- `/dashboard/summary` reports `total_revenue` as the sum of order totals where `payment_status='paid'`, not all invoice value. `/reports/finance-summary` distinguishes paid order value (`total_transactions`), recorded payments including DP (`total_received`), canonical collectible receivable (`total_outstanding`), DP subset, and refunds.
- `/commissions/summary` returns only beneficiary roles and records allowed for the actor. Agen's KPI `/dashboard/kpis.own_fee` is personal Agen fee; the commission strip is a separately scoped breakdown.
- The network transaction report already returns order-grained totals and full server-side status aggregation. The Dashboard previously derived an order status distribution from a page of up to 200 report rows and disclosed the sample in the label.
- CRM PATCH `/api/v1/crm/customers/{customer}` and backend validation, ownership checks, and `crm.customer.updated` activity audit already existed. The list API joins the current owner user name. Sales/SKS write their own CRM record; Korsal writes self/downline in the same branch; Agen/Admin remain read-only.

## Changes in this round

- Remove the duplicate Dashboard “Informasi Transaksi Jaringan” component and its associated view state.
- Keep a limited recent-activity list for display only; do not use paginated rows for business statistics. Status distribution uses `NetworkTransactionsReport.by_status` for authorized roles and labels the chart by actual scope.
- Clarify financial KPI names and hints for paid value, received payment, outstanding/DP, refunds, and active Sales count. Rename commission status labels and distinguish commission scope.
- Preserve daily/weekly/monthly/yearly/custom chart controls and canonical series endpoint; chart titles now describe the displayed transaction scope.
- Add CRM Edit UI using the existing PATCH API, current schema fields, save/cancel behavior, error retention, and list refresh in place. Display current owner name, with an explicit fallback when the relation is absent.
- Change CRM owner lookup to a left join so a missing owner relation does not hide a historical CRM customer. Missing user identity is returned as null rather than fabricated.

## CRM permission matrix

| Role | List scope | Edit profile | Owner shown |
|---|---|---|---|
| Super Admin | Existing global read | No | Yes |
| Admin | Assigned branch read | No | Yes |
| Agen | Own branch read | No | Yes |
| Korsal | Self + existing downline in branch | Self/downline, API-enforced | Yes |
| Sales / Sales-Kurir-Sub | Own records | Own records, API-enforced | Hidden |
| Keuangan, Gudang, Kurir, Koordinator Kurir, Konsumen | No CRM listing permission | No | No |

Create/archive/visit/link/ownership permissions are unchanged.

## Data preservation

No transaction, payment, refund, commission, stock, shipment, CRM ownership, or hierarchy rows were intentionally changed. No migration or import was added. Historical order snapshots remain independent of CRM profile edits.

## Verification and release evidence

Completed scoped checks:

- `go test ./internal/reporting ./internal/crm` — PASS.
- Focused Vitest specs for Dashboard and CRM — 20 tests PASS (11 Dashboard, 9 CRM).
- `npm run type-check` — PASS.
- `npm run build-only` — PASS; existing large RichTextEditor chunk warning remains.
- `git diff --cached --check` — PASS before commit.

The production pre-deployment backup is complete and `gzip -t` passed. Its SHA-256 is `a09f7cee1091ec14ea55dfada1c7c30562f94ff996734958d813155dd4a5f6fc`; protected compose, gateway and environment copies are stored beside it under `/opt/primeclassy-go/private/backups/` with mode `0600`. ### Release record — 2026-12-04

- Commit `c73f6f5860ec0151c8d4cab9874eb2915fcd3581` pushed to `origin/main`.
- Built API image `primeclassy-go-api:dashboard-remed-002` (image ID `sha256:bfb97dafde5795904104a6b1253f10de5c0695d66a8240b638165a8036a28f28`) and SPA image `primeclassy-go-spa:dashboard-remed-002` (image ID `sha256:85d3d5de80af129d3dcd6d1d0618962b0a7b5a99a199834a7e1a6157ef496239`) from the committed source.
- DEV API and SPA now use `dev-dashboard-remed-002`; `/`, `/products`, `/dashboard`, `/up` returned 200 and unauthenticated `/api/v1/auth/me` returned 401.
- Production API and SPA now use the same two image IDs. API is healthy; Nuxt, worker, MariaDB, Redis, gateway, production `.env`, storage, DNS, and Laravel fallback were left intact. No migration was run.
- Public domain smoke at `https://primeccookies.com`: `/`, `/products`, `/dashboard`, `/up` returned 200; unauthenticated `/api/v1/auth/me` returned 401.
- Read-only production reconciliation after deployment: orders 580; total order value Rp75,680,000; fully paid order value Rp27,491,000; collected `paid_amount` Rp29,369,000; canonical outstanding Rp46,611,000; CRM customers 565; warehouse stock rows 52 / total quantity 2,960; commissions 2,036 / Rp13,768,700 (pending). Values match the captured pre-deployment baseline; no business rows were changed by this deployment.
- Backup: `/opt/primeclassy-go/private/backups/primeclassy_go_prod-pre-dashboard-remed-002-20261204.sql.gz`, SHA-256 `a09f7cee1091ec14ea55dfada1c7c30562f94ff996734958d813155dd4a5f6fc`, `gzip -t` passed. Protected compose, gateway and environment backups remain alongside it.
- Authenticated browser/API acceptance for each role and permission variant was not run because no valid role sessions were available; do not infer it from the public unauthenticated smoke.

## Addendum — Qty Terjual

On the Owner follow-up, Dashboard now shows `Qty Terjual` for every role that can open the dashboard. It sums active item order quantity (`original_quantity`, excluding canceled item rows) from the server-side, role-scoped transaction series for the selected chart period; empty dates contribute zero. Transaction reports now include `total_quantity_sold` in server pagination metadata, so both the Reports transaction tab and Laporan Order display totals across the complete filtered result, independent of the visible page. The order-item quantity column uses the same active order quantity.

Production read-only inspection found all 1,018 item rows had `fulfilled_quantity=0`, while active `original_quantity` summed to 1,309; item statuses were `diproses`. The report uses current active ordered quantity so imported/history rows remain countable. No historical rows or stock data were modified.

Scoped verification for this addendum: `go test ./internal/reporting` PASS; Dashboard focused Vitest 12/12 PASS (including all 11 role variants); frontend `npm run type-check` and `npm run build-only` PASS. `go test ./internal/api` was also attempted, but its integration-test safety guard rejected the configured `primeclassy_go_local` database because it is not named `_test`/`_testing`; no integration tests ran against that database and no data was changed. `git diff --check` PASS.

### Qty Terjual production release — 2026-12-04

- Commit `04a4ac767559ef6c6c9077f64d8c39ec6738b948` added the metric; commit `01539169fde2f6608ec73862ae419965f2dd6cd5` corrected it to use active `original_quantity`. Both are pushed to `origin/main`.
- The production read-only aggregate returns 1,018 order-item rows and `total_quantity_sold=1,309` using the deployed definition. It matches the inspected source data; no rows were changed.
- DEV runs API image `primeclassy-go-api:dev-qty-remed-002` and SPA `primeclassy-go-spa:dev-qty-remed-001`. Production runs API image `primeclassy-go-api:qty-remed-002` (ID `sha256:680e768828a3c65112cd525c33530649577a07ba3f30abac725e2cfdd8e4571b`) and SPA image `primeclassy-go-spa:qty-remed-001` (ID `sha256:b23ca886376a563761f853fcf1f0ac4e8cd8af0854b66b7b558c5ed94acc939e`).
- DEV `/`, `/dashboard`, `/products`, `/up` returned 200. Production `https://primeccookies.com/`, `/products`, `/dashboard`, `/up` returned 200 and unauthenticated `/api/v1/auth/me` returned 401. API is healthy.
- No migration ran. Database, stocks, historical orders, worker, Nuxt, and Laravel fallback were not changed. Authenticated visual acceptance remains unverified without user role sessions.
