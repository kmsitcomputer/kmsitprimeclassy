# PRIMECLASSY-DASHBOARD-REMED-002 — Execution Report

Status: source remediation and scoped build/test pass. DEV/production deployment and final authenticated role-by-role acceptance remain in progress/unverified.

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

- `go test ./internal/crm` — PASS.
- Focused Vitest specs for Dashboard and CRM — 20 tests PASS (11 Dashboard, 9 CRM).
- `npm run type-check` — PASS.
- `npm run build-only` — PASS; existing large RichTextEditor chunk warning remains.
- `git diff --check` — PASS.

The production pre-deployment backup is complete and `gzip -t` passed. Its SHA-256 is `a09f7cee1091ec14ea55dfada1c7c30562f94ff996734958d813155dd4a5f6fc`; protected compose, gateway and environment copies are stored beside it under `/opt/primeclassy-go/private/backups/` with mode `0600`. DEV deployment, production image release, smoke checks and post-deployment reconciliation remain to be recorded below. Do not treat an unauthenticated HTTP smoke as authenticated role acceptance. Record any roles without a legitimate authenticated session as unverified.
