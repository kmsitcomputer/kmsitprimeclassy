# PrimeClassy Go — Integrated Remediation Report (2026-12-21)

Status: **implemented, committed locally on `main` (15+ commits ahead of origin), deployed to DEV only.
NOT pushed, NOT deployed to production** — see section H for the unmet preconditions.

## A. Scope and baseline
Baseline `a9e9642`. One repository, no worktrees left (the temporary commission worktree was merged and removed).
DEV DB backup before work: `~/primeclassy-backups/dev-pre-remed-20261221-104231.sql.gz` (sha256 `26d7cbdc…bd`, outside Git).

## B. Owner problems — result
| # | Problem | Result | Commit |
|---|---|---|---|
| 1 | Stock adjust vs sellable/Transit | `applyAdjustment` writes the `transit` row for warehouse-authoritative targets; legacy-only targets unchanged | 2ceb483 |
| 2 | COD/new vs historical detail | Detail returns the newest OPEN payment transaction (never hidden by a settled installment); same path for imported/historical orders | 068f685 |
| 3 | Sales/Korsal/SKS/KKS proof upload 403/422 | `PayOnBehalf` CRM branch requires same Agent + attribution; proof submit targets newest submittable manual tx; server `payment_actions` DTO drives the UI forms | 36f29b0, 2cd669d, 068f685, 473e2cf |
| 4 | Admin shipment management | Admin (same branch) may list candidates, assign, reschedule courier; route + service gates | 016c2dd |
| 5 | Admin Diproses→Terkirim | `POST /orders/{id}/admin-mark-delivered` (date + courier), real lifecycle through the shared `transition` core in one tx; UI form in order detail | 8ce6a94, 474f2aa |
| 6 | Order list filter/page/scroll on Back | URL-query state + scroll restore (history and Diproses views) | 3d260d2 |
| 7 | SKS/KKS Sub stock consume (critical) | `inventory.ConsumeSubReservation`: consumes the Sub reservation + ledger movement with Sub lock order preserved; ledger asserted in three-source test | 5251204 |
| + | Commission rule (`ApproveIfSettled`) | Integrated, order-independent (payment-first / delivery-first) | c9d2827 |

## C. Geocoding (Pelias with Photon fallback)
- Existing provider: Photon (public) for search, Nominatim for reverse (unchanged).
- Implemented: optional Pelias primary (`GEOCODE_SEARCH_PROVIDER=pelias`, `GEOCODE_PELIAS_BASE_URL` https only,
  `GEOCODE_PELIAS_API_KEY` server-side only), Photon fallback (`GEOCODE_SEARCH_FALLBACK=off` disables), Indonesian
  abbreviation expansion, coarse focus bias from the map centre only (no customer address sent), bias in cache key.
- **Not activated anywhere.** No verified Pelias endpoint exists, so no dataset-coverage claim and **no Pelias-vs-Photon
  benchmark was run**. Photon stays live. Unit tests cover parsing, fallback and config guards.
- Not verified in a browser: region sync, pin move, "Lokasi Saya".

## D. Tests
- Full Test `tools/parity/run_go_tests.sh --no-seed`: exit 0 after the final change (go vet clean, all packages ok).
- Frontend: `vue-tsc --build` clean, vitest 513/513, `build-only` OK.
- New regression tests: subconsume, adjust_source, pay_on_behalf, payment_submittable, admin_courier_gate,
  admin_deliver, read_open_transaction, payment_actions, listQueryState, geocode_pelias.
- Not run: Nuxt storefront type-check/build, PWA check, two-order concurrency on the same stock.

## E. DEV
Rebuilt/redeployed `api`, `worker`, `spa` from the final code: api healthy, SPA 200. Nuxt not rebuilt.

## F. Open items / limitations
1. **SKS/KKS personal-sale stock source** — RESOLVED by Owner (2026-12-21): both Agent stock and Sub stock are
   allowed for SKS/KKS. The existing REM-09 selector is therefore correct and stays unchanged.
2. Browser acceptance was run with Playwright Chromium (desktop 1280×900) against a TEMPORARY stack (current API
   image + SPA) on `primeclassy_testing` with synthetic `@imp010.test` users (no DEV account exists; DEV data
   untouched; temp containers removed). Results: login OK for admin/agen/sales/sub with no page errors or 5xx on
   `/orders` and the Diproses view; order list filter `?status=terkirim` survives detail → Back; Admin sees and
   uses "Catat terkirim" (API 200, order shown Terkirim); `payment_actions` returned per viewer and out-of-scope
   orders 404 for Sales/SKS. Second pass: Agent opened a synthetic COD order with an open pending transaction, the
   proof form appeared, a real file upload returned 200 (`POST /orders/{id}/payment/cod-proof`) and the server verdict
   then flipped to `can_submit_proof=false`; order detail at 390×844 has no horizontal overflow. Checkout (Konsumen, 1280 and 390 wide): cart seeded, saved address list, "+ Alamat baru" renders the MapLibre/
   OpenFreeMap canvas, address search returned 8 suggestions (Photon), "Gunakan Lokasi Saya" handled a denied
   permission with a clear message, no page errors or horizontal overflow. **Not covered:** Korsal/KKS browser sessions
   (Go integration tests only), PWA install, suggestion→region-dropdown sync click-through, Pelias.
3. Cross-surface inventory display consistency (catalog/checkout/dashboard/reports/Transit) checked via tests only.

## G. Production
Untouched. Laravel `/opt/primeccookies` untouched.

## H. Why production was not deployed / pushed
Mandate preconditions not met: browser acceptance on DEV not done; production backup + isolated restore
verification not done. Next steps once satisfied: push `main` (no force), back up
`primeclassy_go_prod` + media + config and restore into an isolated DB, record image digests and migration
baseline, deploy api/worker/spa/nuxt from the verified revision on `/opt/primeclassy-go` (production `.env`
preserved, Pelias not enabled), read-only verification, rollback plan ready.
