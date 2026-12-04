# Addendum 001 — Granularitas Tanggal Grafik Transaksi

Status: implemented and verified locally/DEV; production deployment and data-parity acceptance are pending because production is unreachable.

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

## Production status and remaining acceptance

At 2026-12-04 20:45 WIB, SSH alias `kmsit` repeatedly timed out connecting to `103.119.237.51:1210`; public `https://primeccookies.com/` and `/up` returned HTTP 523. Production preflight could not be completed; backup and deployment were not attempted. No production files, containers, database, or data were changed by this addendum.

Production image deployment, post-deployment smoke, authenticated role-by-role chart reconciliation, and variance-zero evidence remain pending recovery of the VPS/network. No production acceptance gate is marked PASS without that evidence.
