# IMP-011 continuation checkpoint

Date: 2026-11-23 (Asia/Jakarta)

## Objective and phase

Continue IMP-011 real functional/business verification against the local Go-only repository. Current phase: expand real provider/browser evidence and then continue the incomplete 45-area functional matrix. Do not close IMP-011 until every active workflow is evidenced PASS.

## Baseline and current source

- Branch: `main`
- Code baseline: `0dbc4c47e47deb3cbf66b92a08f3356a5d46a56a` (`fix IMP-011 live shipping and returns workflows`)
- The pending report/checkpoint documentation changes are to be committed separately from code.
- Production was not accessed or deployed.

## Locked constraints

- All application mutations for this audit use `primeclassy_testing` only. Do not use `primeclassy_go_local` for test writes, and do not touch production.
- Owner authorization for shipping credentials applies to read-only main-local credential source and use on the testing database. Never print, screenshot, log, commit, rotate, or replace credentials; preserve encrypted credentials and do not infer secrets.
- No real payments/refunds, courier bookings, shipments, or customer email/WhatsApp. Only test simulation and safe provider read requests.
- Preserve locked business rules, inventory/order/payment invariants, security and SSRF guards. Do not revive Laravel. REM-11 Historical POS/report-registry routes remain excluded.
- Historical local trigger repair was controlled and documented in `docs/22-IMP011-GO-FUNCTIONAL-BUSINESS-AUDIT.md`; production remained untouched.

## Completed evidence

- Code fixes committed in `0dbc4c4`: live courier-options quote path, disabled-ORS KMSIT fallback, safe blank-key retention and origin ID projection, plus earlier shipment/return/Finance/UI fixes.
- Real RajaOngkir/ORS/KMSIT happy paths, checkout quote/order, representative payment simulation, warehouse/fulfillment/delivery, commissions and return/refund simulation are documented in the audit report.
- Latest follow-up: real Chromium, test Agent, testing SPA/API. KMSIT `motorcycle` profile save + live connection returned HTTP 200 / 3.33 km / 4 minutes; restored `car` profile and retest returned HTTP 200 / 3.33 km / 4 minutes. Blank token retained stored secret. Test DB only.
- Current report matrix has 45 areas: 23 PARTIAL, 22 NOT RUN, 0 fully audited PASS. IMP-011 is NOT PASS / NOT CLOSED.
- Map is blocked by absent local test `VITE_GOOGLE_MAPS_API_KEY`; exact reverse-geocode region chain does not exist in test master data. Do not guess or fuzzy-map.

## Commands and results during this continuation

- Local `GET /` and `/up`: HTTP 200; isolated test API and temporary SPA proxy running.
- Real Playwright command used the local `mcr.microsoft.com/playwright:v1.64.1-noble` image on `primeclassy-net`, mounting `/private/tmp/imp011-pw`; script stayed outside Git and printed no credential values.
- Latest browser output: login 200; profile PUTs 200; KMSIT test POSTs 200 for both supported profiles; both showed 3.33 km / 4 minutes; final profile restored to `car`.
- Existing scoped backend/frontend tests and builds listed in the audit report passed at code commit `0dbc4c4`; this follow-up changed documentation only.

## Open blockers

- A-01: broad 45-area browser/API/DB/negative/RBAC coverage incomplete, including a fresh Agent creation and its complete product/stock/order workflow.
- A-02: local Google Maps key/config absent, so actual map rendering/picker remains blocked.
- A-03: live reverse-geocode result has no exact row in test region master data; valid authoritative fixture or matching coordinate is needed for automatic match evidence.
- A-04: provider negative/error matrix still incomplete (bad key/origin/destination, no courier, timeout/rate limit/malformed payload, ORS failure-triggered fallback).
- A-05: role-wide browser workflows, traces, responsive checks and console-error assertions incomplete.

## Exact next action

Continue with A-01 by enumerating the active 45 area-to-route mappings and their real UI entry points, then execute the next complete synthetic-user workflow in `primeclassy_testing` (new Agent activation/profile, product, authorized stock, checkout) only if it can be isolated and safely restored. Record each workflow's browser/API/DB/RBAC result and defects in `docs/22-IMP011-GO-FUNCTIONAL-BUSINESS-AUDIT.md`; remediate reproducible defects with a focused regression and a separate code commit. Keep map/provider unavailable conditions BLOCKED/NOT RUN rather than claiming PASS. Recompute the matrix and verdict after every verified unit.
