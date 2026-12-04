# Addendum 001 — Granularitas Tanggal Grafik Transaksi

Status: implemented and deployed to DEV and production on 2026-12-04. Infrastructure smoke and aggregate preservation passed. Authenticated role-by-role reconciliation and historical source-date acceptance remain unverified.

## Implementation

- `GET /api/v1/reports/network-transaction-series` uses the same order-scope builder as Transaksi Jaringan for Super Admin, Admin, Agen, Korsal, Sales, and SKS. Keuangan receives the authorized branch projection. Kurir, Gudang, Koordinator Kurir, and Konsumen receive counts only in their assigned queue, dispatch queue, or personal order scope.
- Role/date/status filters are server-side and independent of page size. The series contains explicit zero-valued days. Financial values are omitted as `null` for count-only roles.
- Business date remains `orders.created_at`, as locked by `IMPORT-TD-001` and the import data contract. It is grouped in WIB by adding seven hours to the UTC database timestamp. Source import dates remain provenance and are not substituted for order creation time.
- Dashboard chart choices are daily, weekly, monthly, yearly, and custom. The date/status/agent filters applied in Transaksi Jaringan are retained for the Dashboard chart within the browser session. Labels auto-skip on long ranges; tooltips show full date/range, Rupiah values, and order counts. Chart.js legend toggles each series.

## Verification evidence

- `go test ./internal/reporting` — PASS (scope, WIB bounds, range validation, role projections).
- `go test -run '^$' ./internal/api` — PASS (API package compiles without running unrelated integration tests).
- Dashboard Vitest focused spec — PASS, 10 tests; includes series request coverage across all 11 active dashboard roles.
- `npm run type-check && npm run build-only` — PASS. Existing large RichTextEditor chunk warning remains.
- DEV API and SPA recreated from the build. `/dashboard` = 200, `/up` = 200, unauthenticated series endpoint = 401. API container healthy.
- No database migration or transaction mutation was performed.

## Production deployment and verification

- SSH `kmsit`; Compose project `primeclassy-go-prod` at `/opt/primeclassy-go/deploy/compose.yaml`.
- Production backup before deployment: `/opt/primeclassy-go/private/backups/primeclassy_go_prod-pre-20261204-chart-001.sql.gz`; `gzip -t` passed; SHA-256 `b0297599a79f91e84a919799eabf7b5b24ea7e83532576652e7748412c31d354`; mode `0600`. Compose and protected API env copies are beside it. Compose backup SHA-256 `2c2e2a6dbe3bb9c94062c76af21962311ce2248bbb439fc7ff50a5b4f6be6854`.
- API image `primeclassy-go-prod-api:charts-20261204`, image ID `sha256:cc86cfd3ec15cac9af4bfb6c871d410b7fc16b8bca35b00c58231f3c6bb8746b`. SPA image `primeclassy-go-prod-spa:charts-20261204`, image ID `sha256:accdeb63083cd06540787b0760e719e56175df3960238cc1114249501bbfc5d8`.
- Recreated only API and SPA. API is healthy with zero restarts. Worker, Nuxt, MariaDB, Redis, persistent storage, and Laravel fallback were not changed.
- Public smoke: `/`, `/products`, `/dashboard`, `/up` = 200; unauthenticated `GET /api/v1/reports/network-transaction-series` = 401.
- DB aggregate before and after deployment: 580 orders; value Rp75.680.000; paid Rp29.369.000; outstanding Rp46.611.000. No migration or transaction mutation was performed.

## Remaining acceptance

- No authorized authenticated browser sessions were available to compare each role's chart against Transaksi Jaringan. The role-by-role variance-zero acceptance is therefore unverified; public smoke does not prove authenticated chart data.
- Live `orders` has no separate business/transaction-date column. The active business contract and Transaksi Jaringan use `orders.created_at`; source transaction dates from import remain provenance. The chart follows that canonical report date in WIB. This establishes parity with the current contract, but does not prove each historical imported order's `created_at` is its original source transaction date. No date data was rewritten.
- The last known good image tags remain available for rollback. Restore the backed-up Compose file and recreate only `api` and `spa` if rollback is required.
