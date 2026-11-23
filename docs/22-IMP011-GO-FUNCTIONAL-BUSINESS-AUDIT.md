# IMP-011 — Go Functional & Business Workflow Audit

**Audit state: PARTIAL — NOT ACCEPTED.** The route matrix is migration evidence, not proof of business workflow health. The requested end-to-end audit is not complete; this report records reproduced evidence, bounded fixes, and remaining blockers without claiming acceptance.

## Executive summary

- Baseline: `main` at `ed8c2959a8d49607642125e06aa9b7d78064ffb2`, matching the supplied IMP-010 finalization baseline. The worktree was clean before this audit.
- IMP-010 inventory remains 375 in-scope Go routes across 45 areas; REM-11’s 19 Historical POS/report-registry routes were not included.
- Local Go API, SPA, Nuxt, Caddy, and MariaDB containers were reported running. The host could not connect to the local domain or Caddy’s loopback port during this session, so browser reproduction was unavailable.
- Redacted 24-hour Go API log metadata confirms repeated 422s for login, provider config/couriers/test, store-profile and checkout quote. For example: couriers `9d65db9c7b6dc7ce7279c672f3cca1d7`; config `1f7e317b4214c3dcd0ae996cbc94e41f`; provider test `20b3c6f5a01f0bf7d2bed9102f6b2bc8`; store-profile `73f8a5f5f8e3b2f92177fabd36dad935`; quote `40dc5765f332d7614918d0f798bb0835`. Log output was filtered to path/status/request ID only; user IDs and bodies were omitted.
- Source maps the couriers GET’s 422 to failure to decrypt the saved provider config. The exact config bytes and key were not read or printed. The local `backend/.env` has `APP_KEY` and no `APP_PREVIOUS_KEYS` entry.
- Source contained unconditional 422 responses for RajaOngkir destination search and shipping-provider connection checks. These were replaced with read-only provider requests using stored credentials, config and existing guarded routing clients.
- Agent store-profile GET returns decimal coordinates as JSON strings per the existing response contract, while the Vue form expects numbers. The frontend API adapter now converts finite decimal strings to numbers before form use, preserving the backend response format.
- GPS reverse-geocode mapping used the same Nominatim `suburb` label for both district and village, preventing exact master-region matches. The mapping now separates those levels and recognizes Nominatim key variants.
- Local logs show checkout order requests returned HTTP 500 with MySQL error 1449. Read-only metadata queries identify `shipments_self_sub_no_courier_insert` and `shipments_self_sub_no_courier_update` as the affected triggers; both are defined as `prime_app@%`, but that account is absent. They enforce the locked invariant that `self_sub` shipments cannot carry a courier. This database-schema/runtime issue remains open; no local database schema was changed.
- Go `vet` and the full serialized Go test runner passed. An earlier concurrent attempt reported `primeclassy_testing` was already owned by another runner and was stopped; the serialized rerun completed successfully. Frontend unit/build/SSR checks passed. Browser E2E was not run because Playwright/Chromium is unavailable.

## Baseline and runtime inventory

| Component | Evidence | Result |
|---|---|---|
| Branch / HEAD | `git branch --show-current`; `git rev-parse HEAD` | `main`, `ed8c2959a8d49607642125e06aa9b7d78064ffb2` |
| Worktree | `git status --short --branch` before edits | Clean; `main...origin/main` |
| Go API / SPA / Nuxt | Docker container listing and API logs | Running at inspection time |
| Caddy / MariaDB | Docker container listing; Caddy and MariaDB health inspection | Running / healthy at inspection time |
| Local domain / host proxy | `curl` to configured domain and `127.0.0.1:80` | Could not connect from this host session |
| Database | Docs/environment indicate imported `primeclassy_go_local`; test runner targets `primeclassy_testing` | Imported DB was not used as a test target |
| Storage / migrations / worker | Repository docs and runner inventory | No storage or worker mutation performed; Go additive session migration already applied to test DB |
| Service worker | `frontend/src-pwa/sw.js` source inspection | API/session paths bypass cache; failed fetch not reproduced in a browser |
| API registry | `backend/internal/api/parity_routes.json`; IMP-010 matrix | 375 active routes; REM-11 excluded |

## 45-area route and workflow matrix

The route counts below are the checked-in IMP-010 parity snapshot. “Functional audit” is deliberately separate: areas not exercised in this session remain **NOT RUN**, even though their routes are marked GO in the migration matrix.

| API area | IMP-010 routes (GO) | IMP-011 functional audit |
|---|---:|---|
| addresses | 4 | NOT RUN |
| Admin operations | 59 | NOT RUN |
| agent | 33 | PARTIAL — courier config decrypt failure + provider/profile defects |
| Agent directory | 1 | PASS — public contract and browser workflow verified |
| CMS — articles | 2 | PASS — public list/detail, validation, hidden draft and browser/DB verified |
| Identity & session | 8 | PARTIAL — login request/response unavailable |
| Catalog — bestsellers | 1 | NOT RUN |
| catalog | 3 | NOT RUN |
| Catalog — categories | 4 | PASS — public browse, role CRUD and validation verified |
| Checkout | 4 | PARTIAL — quote 422s; end-to-end blocked |
| CMS — admin | 14 | NOT RUN |
| commissions | 2 | NOT RUN |
| consent-events | 4 | NOT RUN |
| Consent | 2 | NOT RUN |
| CRM | 16 | NOT RUN |
| dashboard | 2 | NOT RUN |
| delivery-refusals | 3 | NOT RUN |
| Dispatch | 9 | NOT RUN |
| Integrations — Google Sheets | 7 | NOT RUN |
| CMS — homepage | 1 | NOT RUN |
| Installer | 8 | NOT RUN |
| Invoices | 2 | NOT RUN |
| Courier | 6 | NOT RUN |
| Site configuration — languages | 1 | NOT RUN |
| Catalog — management | 2 | NOT RUN |
| Media | 3 | NOT RUN |
| Notifications | 4 | NOT RUN |
| Orders — item receipts | 2 | NOT RUN |
| Orders | 25 | PARTIAL — local DB definer HTTP 500 |
| CMS — pages | 1 | PASS — admin lifecycle, public translations and access checks verified |
| Payments — proofs | 1 | NOT RUN |
| Catalog — products | 17 | NOT RUN |
| Profile | 11 | NOT RUN |
| Promotions | 8 | NOT RUN |
| Referral | 1 | NOT RUN |
| Regions | 4 | PARTIAL — reverse geocode mapping fixed; workflow unverified |
| Reporting | 17 | NOT RUN |
| Returns — items | 2 | NOT RUN |
| Site configuration — website | 1 | NOT RUN |
| Shipping & delivery | 9 | PARTIAL — source handlers fixed; provider workflow unverified |
| Inventory — agent | 3 | NOT RUN |
| Inventory — sub stock | 10 | NOT RUN |
| User management | 8 | NOT RUN |
| Inventory — warehouse stock | 1 | NOT RUN |
| Inventory — warehouse | 49 | NOT RUN |

## HTTP 422 and integration findings

| Endpoint / symptom | Evidence and root cause | Remediation / state |
|---|---|---|
| `POST /api/v1/auth/login` | Redacted logs show 422 request IDs `1a115d9dd91c767990369618abe52839` and `cc9eec104f04a4d0c49972905e25f39a`; frontend sends `{identifier,password}` as expected by Go. A 422 is also the defined response for invalid credentials. The bodies were not captured, so a credential or validation defect is not proven. | **Unresolved reproduction**; no credentials were guessed or exposed. |
| `GET /api/v1/agent/shipping-providers/1/couriers` | API logs confirm repeated 422s. This service returns 422 specifically when the Laravel-encrypted config cannot be decrypted with current `APP_KEY`; a key/config incompatibility is the source-level cause path. No previous key is configured or available in this worktree. | **Open** pending recovery of the historical encryption key or source config; the existing secret was not changed. |
| `PUT /api/v1/agent/shipping-providers/{id}/config` | Logs confirm repeated 422s, e.g. `1f7e317b4214c3dcd0ae996cbc94e41f`. Go validation is provider-specific and persists encrypted config; the actual request payload and response errors are not logged. | No validation relaxation. Exact UI payload is needed to identify which provider rule rejected it. |
| `POST /api/v1/agent/shipping-providers/{id}/test` | Logs confirm 422s; source always returned 422, regardless of saved credentials or connectivity. | Replaced unconditional failure with read-only RajaOngkir origin verification and ORS/KMSIT routing probes. Added a database-backed stub regression; it passed in the full Go suite. |
| `POST /api/v1/agent/shipping-providers/{id}/destinations` | Source always returned 422 after validating the request; it never called Komerce. | Replaced with read-only Komerce search; request-supplied unsaved key is used only in-memory. Numeric destination IDs are normalized to strings. The database-backed stub regression passed in the full Go suite. |
| `PUT /api/v1/agent/store-profile` | Logs confirm 422s, e.g. `73f8a5f5f8e3b2f92177fabd36dad935`. GET response coordinates are decimal strings, but SPA typed and treated them as numbers. A returned string could be submitted unchanged. Request bodies were not logged, so this is a proven contract mismatch but not proven as the cause of every logged 422. | Frontend adapter normalizes valid numeric strings and preserves null for invalid/missing coordinates; its regression passed. Backend response contract remains unchanged. |
| `POST /api/v1/checkout/geocode` | Reverse lookup assigned `suburb` to district and village, then required exact hierarchical master matches. Nominatim field names vary by region. | Split administrative levels and added alternate Nominatim keys with two focused regressions (passed). No unsupported fuzzy matching was introduced. |
| `POST /api/v1/checkout/quote` | Recent local log shows both 422 and 200 for the same authenticated user; without request payloads, the 422 cause is not attributable. The Go quote service has RajaOngkir, ORS, and guarded KMSIT routing implementations. | Provider test/search stubs fixed. Quote acceptance and provider live connectivity remain unverified. |
| `POST /api/v1/orders` | Local logs show HTTP 500, MySQL 1449. Read-only metadata confirms the two `shipments_self_sub_no_courier_*` triggers reference the missing `prime_app@%` definer. This is not a validation 422. | **Critical open blocker.** No data/schema mutation attempted. Repair those local trigger definers through a controlled DB schema change before checkout can pass. |
| `sw.js` “Failed to fetch” | Host could not reach configured local origin; no browser console/network trace was available. The service worker intentionally lets API and dynamic requests use network directly. | Cause not proven. Browser E2E not run. |

## Shipping, GPS, map and checkout status

- **RajaOngkir/Komerce V2:** existing quote client uses encrypted per-agent credentials, destination hierarchy matching, configured courier intersection, weight, timeouts and a short rate cache. The test/search handlers now invoke the existing API client. No real provider request was made because external connectivity and a live saved key could not be safely verified from this session.
- **ORS:** existing quote path uses the stored or deployment key, profile and `[longitude, latitude]` coordinates; ORS errors proceed through the existing KMSIT fallback path. A live ORS response was not obtained.
- **KMSIT routing:** existing route client enforces trusted-host/SSRF policy, HTTPS or explicit trusted-host HTTP, DNS pinning, profile and response validation. The new provider test delegates to that guarded client. Reachability was not tested.
- **Pricing/fallback:** no rate, fallback order, minimum distance, minimum charge, free-shipping rule, or activation rule was changed.
- **GPS:** exact region matching remains fail-closed; unmatched results retain manual-address fallback.
- **Map:** checkout uses Google Maps when configured. Configuration and tile/API-key behavior were not observable from this host session.
- **Checkout/order:** quote endpoint has a recorded successful response and 422 responses in logs; request details were unavailable. Order creation is blocked by the missing DB definer noted above, so checkout cannot meet acceptance.

## Business workflows and 45-area audit coverage

This session did not exercise all 45 areas’ happy paths, invalid input, permission denial, missing configuration, edge cases, database effects, and UI/backend compatibility. The matrix records that status honestly. In particular, authentication/RBAC, inventory reservation/fulfillment, payments/refunds, returns, commissions, notifications, CMS, reports, Google Sheets, Nuxt SSR, PWA lifecycle and audit-log consistency remain unverified by this IMP-011 run. No production payments, external messages, production data, or production services were touched. REM-11 was excluded.

## Defects and changes

| ID | Defect | Change |
|---|---|---|
| IMP011-F01 | Provider test/search endpoints were guaranteed 422 without calling integrations. | Added read-only provider calls; no credential persistence or activation changes. |
| IMP011-F02 | Komerce destination IDs encoded as JSON numbers could fail Go string decoding. | Accept raw provider ID representation and emit the API’s string ID contract. |
| IMP011-F03 | Nominatim suburb conflated district and village; city/county prefix differences could also prevent matches. | Separate region labels, support key variants, and normalize `Kota`/`Kabupaten` on both names. |
| IMP011-F04 | Store-profile decimal strings could flow back to Go as string coordinates despite frontend number contract. | Normalize coordinates at frontend API boundary and preserve null safely. |
| IMP011-B01 | Order creation fails on imported local schema due absent `prime_app` definer. | Not fixed; requires DB metadata inventory and repair outside source-only changes. |
| IMP011-B02 | Existing provider ciphertext cannot be decrypted on couriers read path. | Not fixed; prior key/config source is unknown and must not be guessed or overwritten. |

## Verification evidence

- `GOCACHE=/private/tmp/primeclassy-imp011-gocache go test ./internal/agentadmin -count=1` — PASS.
- `GOCACHE=/private/tmp/primeclassy-imp011-gocache go test ./internal/api -run 'TestNominatimAddressLabels' -count=1` — PASS, 2 tests.
- `GOCACHE=/private/tmp/primeclassy-imp011-gocache go test ./internal/shipping -run 'TestSameRegencyNormalizes' -count=1` — PASS.
- `GOCACHE=/private/tmp/primeclassy-imp011-gocache go build ./...` — PASS.
- `bash tools/parity/run_go_tests.sh` — PASS on the serialized rerun: additive Go migrator had nothing new to apply, synthetic fixtures loaded, `go vet ./...` passed, and `go test -p 1 ./... -count=1` passed all packages, including the new provider stub regression, against `primeclassy_testing`.
- `npm run test -- --maxWorkers=2` — PASS, 57 files / 437 tests.
- `npm run type-check`, `npm run build-only`, `npm run nuxt:typecheck`, `npm run nuxt:build` — PASS. Vite reports an existing large-chunk advisory; Nuxt reports an annotation removal advisory.
- `npx oxlint .` — PASS, 0 warnings/errors. `npx eslint . --no-cache` — PASS, 0 errors and 1 unused `eslint-disable` warning in `src-pwa/sw.js:19`.
- Built Nuxt smoke — PASS, 56/56; i18n SSR integration — PASS, 37/37; production-shaped proxy/rollback — PASS, 42/42. All ran against the checked-in mock API.
- Browser E2E (login/dashboard/shipping/profile/catalog/cart/checkout/order) — **NOT RUN**, no Playwright/Chromium installation available.
- `git diff --check` — PASS.
- Imported local DB / production DB / production services — no writes from this audit.


## IMP-011 continuation — owner-authorized provider and browser work (2026-11-22)

This evidence supersedes the earlier point-in-time statements above about the local trigger repair, available browser tooling, live KMSIT reachability, and browser execution. It does not supersede the `NOT RUN`/`PARTIAL` statuses for workflows that remain unverified.

### Database trigger remediation and integrity

- Read-only metadata audit of `primeclassy_go_local`: 128 tables, five triggers, no routines or views. The two self-sub courier triggers alone referenced the unavailable `prime_app@%` definer. Their complete definitions and SQL mode/charset metadata were preserved in external logical backups before change.
- Logical pre-change backup: `/private/tmp/primeclassy_go_local_imp011_20261122_1645.sql` (4,251,776 bytes; SHA-256 `152c37b0da245515ad50792598b83239154911c09f5239a2bbdd67f2bdd3fc6e`). A post-change logical dump compared equal after normalizing only the two definer strings and dump timestamp. Trigger bodies, schema, and data were unchanged. Both definers now resolve to the authenticated schema account `primeclassy_app@%`.
- This was a local development database only. No production endpoint or database was accessed. Test DB backup: `/private/tmp/primeclassy_testing_imp011_before_trigger_repair.sql` (295,645 bytes; SHA-256 `cd04f9af72222be98de631c01dcfeff594c304c61672990c6c488e800b4d05d1`). Its five trigger definitions were preserved; only missing definer values were normalized. Post-dump comparison confirmed equality after those definer-only changes.
- Regression evidence: serialized `bash tools/parity/run_go_tests.sh` passed after trigger repair, including all Go packages and database-backed inventory/shipping/API tests. An actual order insert was attempted in browser but business validation rejected it before shipment creation because test Agent sellable stock was 0; therefore the trigger path was not re-exercised through a successful order. Trigger repair is **SCHEMA VERIFIED; ORDER E2E NOT VERIFIED**.

### Encryption compatibility and provider results

- Laravel `encrypted:array` envelope format is compatible with Go AES-256-CBC when the matching `APP_KEY` is available. Main local DB contained five valid Laravel envelopes (KMSIT 1, ORS 2, RajaOngkir 2). The current Go key decrypted the one KMSIT config, but neither ORS nor RajaOngkir configs. Available historical Laravel/IMP-010 environment sources were checked without printing keys; none supplied a key that decrypted those four rows, and no `APP_PREVIOUS_KEYS` was configured. Main DB was read only.
- Under the explicit owner authorization, the decryptable KMSIT encrypted blob was copied unchanged to the isolated testing DB for the synthetic Agent fixture. A guarded live routing request succeeded through both the Go service and the browser UI (HTTP 200); the service returned a real 3.33 km route for the isolated test fixture. A separate read-only request against the main local config also returned a route (10.1 km). No API key/token was printed, logged, screenshotted, or written to Git.
- RajaOngkir destination search, courier list, live quote, and provider connection **BLOCKED**: historical key unavailable. ORS connection and route **BLOCKED** for the same reason; the configured runtime has no ORS key. No substitute key was used. KMSIT real server connection and route are **PASS**; provider-specific checkout quote remains partial (see below).

### Real browser results and order attempt

- Chromium/Playwright 1.64.1 ran against the rebuilt frontend with a temporary Go API connected only to `primeclassy_testing`. The temporary browser/API containers were stopped afterward. Main local API, SPA, and Nuxt were rebuilt from current source and healthy; local routes `/up`, `/api/v1/install/status`, `/`, and `/products` returned HTTP 200. Production was not changed.
- Ten seeded active roles (Super Admin, Agen, Admin, Finance, Sales, Sub, Gudang, Koordinator, Kurir, Konsumen) each passed browser login → role landing/dashboard → `/auth/me` session check → logout; logout returned 200 and subsequent session check returned 401. The Agent UI also saved and reloaded store profile (PUT 200), tested real KMSIT (200), created a synthetic Korsal (201; visible through database-backed API list), and logged the Korsal in (200). Screenshots and sanitized summaries are outside the repository at `/private/tmp/primeclassy-imp011-evidence/`.
- Consumer browser workflow added the seeded Kue Lumpur product to cart, loaded the saved address, chose Kurir Toko, selected manual bank transfer, and reached review. `/api/v1/checkout/quote` returned 200. The displayed quote had 0 km / Rp0 shipping. The seeded destination lacked usable route coordinates, so this run could not evaluate the KMSIT checkout fallback; it does **not** prove a provider pricing defect or a successful fallback calculation. GPS permission/geolocation and map tile rendering were not verified.
- Browser order submission returned HTTP 422 with `Stok tidak mencukupi untuk "Kue Lumpur"` (`available=0`, `requested=1`). This is consistent with the isolated fixture lacking Agent sellable inventory. The API rejection occurred before a valid order was returned; a before/after aggregate database query was not captured, so DB-side absence of partial effects is **NOT VERIFIED**. No real payment occurred. Because the order did not reach shipment insertion, successful order/fulfillment and the repaired trigger remain unverified end to end. The order failure is not a 500 or trigger error.
- KMSIT was restored inactive in the isolated test DB after the fallback setup. The synthetic tariff/config/test fixture state is confined to `primeclassy_testing` and is reset by the repository fixture loader. No main local DB provider active flags or credentials were modified.

### Updated active-area matrix summary

The checked-in 45-area route snapshot remains the scope denominator. The earlier route table marks migration coverage only; this table records the continuation’s browser evidence. Every area not named below remains **NOT RUN** for functional end-to-end coverage (happy path + validation + permissions + DB effects + frontend contract + integration/error handling).

| Areas | Current continuation evidence | Status |
|---|---|---|
| Identity & session | Ten seeded roles logged in, loaded role landing page and `/auth/me`, logged out; tested login/session lifecycle only | PARTIAL — dashboard content and full RBAC matrix not audited |
| agent | Agent store profile save/reload (200); real KMSIT test (200); synthetic Korsal creation and Korsal login | PARTIAL |
| Checkout | Real browser product → cart → saved address → shipping/payment → quote 200; quote is 0 km/Rp0 due fixture coordinates; order rejected on unavailable stock | PARTIAL / BLOCKED for valid quote and order |
| Orders | Browser order API reached; rejected with stock validation before insert | BLOCKED for successful order state transitions |
| Shipping & delivery | Live KMSIT route/test passed; checkout route fallback not proven; Raja/ORS unavailable | PARTIAL |
| Regions / addresses | Saved test address loaded; GPS, reverse geocode in browser, address mutation, and map not verified | PARTIAL |
| commissions, products/catalog, inventory, payments, fulfillment, returns/refunds, CMS/storefront, dashboards/reporting, and all other matrix areas | No complete real browser happy/negative/RBAC/integrity audit in this continuation | NOT RUN (unless separately marked in the earlier evidence table) |

### Remaining blockers and verdict

- **B-01 — Historical encryption key:** RajaOngkir and ORS saved ciphertext cannot be decrypted by any available authorized local key source. Owner must provide the historical Laravel `APP_KEY`/`APP_PREVIOUS_KEYS` or restore those provider credentials through the supported UI. Existing rows were not altered.
- **B-02 — Checkout test data and inventory workflow:** current isolated checkout fixture provides no Agent sellable stock for the selected product and a destination without usable coordinates. A valid warehouse-authorized stock receipt/transfer workflow and test address with coordinates are required to prove live route quote and successful order creation. The tested agent must not bypass stock authorization with direct production-like data edits.
- **B-03 — Incomplete 45-area audit:** actual browser workflows, input validation, denied access, DB integrity and integration/error paths remain untested across most areas. No evidence supports the requested all-active-business-workflows PASS.
- **B-04 — RajaOngkir and ORS live integrations:** blocked by B-01; no live provider response claimed.

**Final verdict: NOT PASS / IMP-011 NOT CLOSED.** The local trigger metadata repair, Go regression suite, role login/session smoke, Agent profile/Korsal UI workflow, and live KMSIT route are evidenced. Acceptance is not met: Raja/ORS are credential-blocked, provider-backed checkout quote is unverified, browser order creation stops at stock validation, and most of the 45 areas have not had full functional audits.

## Remaining limitations and final verdict

**Superseded verdict: NOT PASS.** See the dated continuation section above for current evidence and remaining blockers. The original paragraph reflects the initial audit point in time.

## IMP-011 continuation — checkout, warehouse and courier completion (2026-11-22)

All writes below used `primeclassy_testing` through a temporary API/browser stack. The main local database was not a mutation target; production was not accessed.

### Newly completed browser workflow

- With the test-only KMSIT route configured, browser checkout received an HTTP 200 quote for 3.33 km / Rp4,660 and created order `D-112600001` (test order id 2) for Rp52,160. This supersedes the earlier insufficient-stock attempt recorded above. The order detail returned HTTP 200 and had a shipment-linked item. Payment proof upload was synthetic; Finance approved the simulated bank-transfer payment in the testing UI, and the test order became `paid`.
- Official warehouse UI flow added Transit stock, Admin approved the stock request, Koordinator requested fulfillment, Gudang handed over the item, and Koordinator received the proposal. The first receipt attempt reproduced MySQL argument count failure. Fixed the product/variation target argument handling in `backend/internal/inventory/proposals.go`; retry through the same browser workflow returned HTTP 200 and the proposal became approved. Sellable stock and reservation values were read back through the Go API.
- Koordinator assigned the shipment to a test courier. Courier UI multipart method spoofing initially returned 404. Added a POST form-spoof route with explicit `_method=PATCH` validation and the same authentication, agent-link and role middleware. A real Playwright call then completed pickup and delivery with a synthetic proof image; both returned HTTP 200.
- The real delivery test exposed two aggregate defects. A shipment aggregate attempted to write invalid `shipped` to the `shipments.status` enum; changed it to `in_transit`. It also classified completed `terkirim` items as `pending`; corrected the delivered predicate and timestamp predicate. **The aggregate correction was made after the successful browser transaction and still needs a fresh end-to-end regression.** Before correction, the test DB showed order/item `terkirim`, order payment `paid`, and shipment `pending`.
- Order read omitted the bank-transfer verification relation, preventing Finance UI review. Added relation loading to both full order read paths and an isolated-testing-DB regression.

### Verification performed in this continuation

- API and dispatch packages compile with `APP_ENV=testing DB_DATABASE=primeclassy_testing go test ./internal/api ./internal/dispatch -run '^$' -count=1` — PASS (compile-only).
- Inventory SQL-target regression passed; prior in-checkpoint order verification regression passed against the isolated test DB.
- Playwright Chromium, real app UI/session, courier multipart pickup and delivery against test API — PASS (HTTP 200 for both transitions after spoof-route and proof handling fixes).
- Database readback after courier flow — order `terkirim`, payment `paid`, item `terkirim`, shipment `pending`. This is evidence for the aggregate defect above, not a passing fulfillment state. The follow-up aggregate correction has not yet been re-run through a new browser transaction.
- `docker compose build api` and local API recreation — PASS. Test-only API was recreated from the same isolated env and synthetic install marker. No provider key was output.

### Open acceptance blockers

- RajaOngkir and ORS historical credentials remain undecryptable; no historical key was found. Their live API, quote and checkout result remain **BLOCKED**. KMSIT real route is available; live fallback checkout result is evidenced above.
- The shipment aggregate correction is unverified by a post-fix business transaction. Existing test order was created and completed before the final aggregate edit.
- Full 45-area active workflow verification remains incomplete. Most modules still lack browser happy-path, validation, denial, persistence and cross-module evidence. REM-11 remains excluded.
- No basis exists to declare all business workflows PASS. **IMP-011 remains NOT PASS / NOT CLOSED.**

## IMP-011 continuation — live shipping, checkout remediation, and current matrix (2026-11-23)

This section is the current source of truth for the continuation. Earlier dated statements that RajaOngkir/ORS were credential-blocked, courier options were unavailable, the shipment aggregate lacked a fresh E2E, or Playwright was unavailable are superseded below. This supersession does **not** imply the remaining 45-area workflows passed.

All application writes and orders below used `primeclassy_testing` through a temporary Go API and a freshly built SPA. `primeclassy_go_local` was not a write target during this continuation; production was not accessed. Provider keys came from the Owner’s authorized attachment, were entered only in the Agent UI against the test API, and were neither echoed nor included in screenshots, logs, this report, or Git. A DB readback confirmed the two saved provider ciphertexts contain neither Owner key as plaintext. The test API’s `APP_ENV=testing` / `DB_DATABASE=primeclassy_testing` were checked before it was recreated.

### Defect register and fixes

| ID | Reproduced defect / root cause | Fix and verification | State |
|---|---|---|---|
| D-01 | Checkout `POST /checkout/courier-options` was a placeholder that unconditionally returned 422 after validation. | It now shares checkout identity, ownership, line-weight, address and agent-profile validation, then returns live prices from the same guarded RajaOngkir service as the order quote. Prices are recalculated by `/checkout/quote`; the picker’s returned price is not trusted for order creation. Local DB-backed shipping regression and browser live quote passed. | Fixed |
| D-02 | Disabling ORS in an Agent’s settings made offer eligibility fall back to KMSIT, but `openRouteDistance` still attempted ORS based only on its global flag. | Distance resolution now checks the Agent’s disabled-provider set before calling ORS. A DB-backed regression asserts ORS is not called and KMSIT supplies the distance. Real browser checkout with ORS disabled returned 200 / 3.33 km / Rp4.660; the Agent toggle was restored to active. | Fixed |
| D-03 | A saved RajaOngkir/ORS key is deliberately write-only, but blank key on edit was validated as a missing required field, causing 422. | Blank means preserve the encrypted old key only after successful decryption with the configured `APP_KEY`. First-time blank save remains 422; unreadable ciphertext returns a safe 422 and is left byte-for-byte untouched. UI now explains this behavior. DB regression covers RajaOngkir and ORS; actual Agent UI blank-key edits returned 200 and both live connection tests still returned 200. | Fixed |
| D-04 | Provider projection returned only RajaOngkir origin label, not its destination ID; a reload lost the ID needed to save other settings. | Safe non-secret `origin_destination_id` is returned, including legacy numeric IDs normalized to strings, and restored into the Agent form. Current test UI read ID `4816`, saved blank-key config with HTTP 200, and connected successfully. | Fixed |
| D-05 | Shipment recomputation could write invalid `shipped`, classify completed items as pending, and omit terminal timestamps. | Aggregate status/timestamp handling was corrected in the earlier continuation. A fresh transaction below verifies delivered shipment and timestamps after the fix. | Fixed / fresh E2E passed |
| D-06 | Courier return list used assignment as proof of pickup, showing post-pickup actions before the pickup event. | `picked_up_by_me` now comes from the courier’s pickup activity log. Browser return flow verified the pre-pickup and post-pickup action states and successful transitions. | Fixed |
| D-07 | Admin return UI showed Finance-only refund action; Finance could not read the list route needed for its action. | Finance is allowed to read returns; refund action is restricted to Finance/Super Admin; schedule/review controls remain operational-role-only. UI tests and latest-browser role checks passed. | Fixed |
| D-08 | Inventory proposal receipt had a SQL argument-count defect; transfer proof form method spoofing and order payment relation were incomplete. | Earlier fixes in the continuation corrected arguments, permitted explicit multipart `_method=PATCH` through courier middleware, and loaded transfer verification for order reads. Their browser/database evidence is recorded in the preceding section. | Fixed |
| D-09 | Local checkout order creation hit MySQL 1449 because two self-sub shipment triggers named a missing definer. | The controlled local definer-only repair and before/after logical dump comparison are recorded above. A new order reached shipment creation and the post-fix shipment aggregate passed. Trigger bodies, stock rules, and production were unchanged. | Fixed / fresh E2E passed |

### Live provider results

| Provider / workflow | Browser + API evidence | Result |
|---|---|---|
| RajaOngkir / Komerce | Agent UI destination search `POST /agent/shipping-providers/1/destinations` HTTP 200, 103 destination choices; selected Bandung destination ID `4816`. Agent courier list HTTP 200; two supported courier choices were enabled and saved. Config save and connection test returned HTTP 200. | Live provider response received. No credentials were returned by the provider projection or stored in frontend state after save. |
| RajaOngkir checkout picker | `POST /checkout/courier-options` HTTP 200 with 18 priced courier/service options. Current test build re-check: browser Review showed TIKI ECO at Rp6.000. | Live quote displayed in checkout. |
| RajaOngkir order | Browser `POST /orders` HTTP 201 created test order `D-112600004`. Database readback: order state `diterima`, payment `unpaid`, shipping fee Rp6.000, total Rp53.500; linked RajaOngkir shipment `pending` with Rp6.000 fee snapshot and one linked item. | Internal test order created. No payment, courier booking, or external shipment was initiated. |
| OpenRouteService | Agent UI saved the Owner key encrypted, connection test HTTP 200 returned a real route of 3.33 km / 6 minutes. Blank-key profile edits (`driving-hgv`, then restored `driving-car`) both returned HTTP 200; subsequent live connection still returned HTTP 200. | Live connection and supported route profile verified. The alternate profile was save-tested, not separately routed. |
| ORS-backed checkout | Browser selected Kurir Toko; `/checkout/quote` HTTP 200 returned provider `openroute`, distance 3.33 km, shipping Rp4.660, total Rp52.160. | Live route/price shown in review. |
| KMSIT Routing | Agent UI `POST /agent/shipping-providers/3/test` HTTP 200 returned 3.33 km / 4 minutes. A fresh browser run saved `motorcycle` temporarily with blank token, received HTTP 200 / 3.33 km / 4 minutes, restored `car`, and received HTTP 200 / 3.33 km / 4 minutes. Both configurations were testing-DB-only and the original `car` profile was restored. | Live route response received for both supported profiles; blank-token save retained the existing key. |
| KMSIT fallback | Agent UI temporarily disabled ORS for this Agent, then a browser checkout quote returned HTTP 200, 3.33 km / Rp4.660 through the Kurir Toko method. The ORS switch was restored through the UI and read back active. The regression pins that disabled ORS is not called and KMSIT is selected. | Fallback verified; no fallback policy or tariff changed. |

The Rajongkir order remains intentionally unpaid/pending. The prior test order `D-112600003` completed the internal bank-transfer simulation, warehouse/dispatch/courier delivery, commissions, return pickup, inspection/restock, and simulated Finance refund; it is the transaction that verified the fixed shipment aggregate. It was never a real payment or customer refund. Readback recorded order/item delivered and shipment `delivered` with both timestamps, then the return item completed and restock entered Transit. Three commissions remained approved (Agent Rp8.000, Sales Rp4.000, Courier Rp2.000); no duplicate was observed. The return/refund workflow did not trigger an external money transfer.

Screenshots are stored outside Git at `/private/tmp/primeclassy-imp011-evidence/`, including `raja-latest-checkout-review.png`, `raja-order-created.png`, `openroute-checkout-review.png`, `kmsit-fallback-checkout.png`, `gps-map-checkout.png`, and `provider-secret-retention.png`. These screenshots do not show provider keys. A Playwright trace was **NOT RUN**; sanitized API path/method/status summaries were captured outside the repository.

### GPS, geocoding, and map

- Browser geolocation permission supplied test coordinates `-6.9147, 107.6098`; the checkout form displayed those coordinates and `POST /checkout/geocode` returned HTTP 200.
- Reverse-geocode returned `matched:false`, so checkout correctly kept manual region selection. A single read-only Nominatim lookup returned public labels `Jawa Barat / Kota Bandung / Sumur Bandung / Babakan Ciamis`; no exact row exists for that full chain in `primeclassy_testing`. This is a test master-data mismatch, not evidence to guess or fuzzy-map a region. A valid matching region/address needs authoritative fixture data or a different test coordinate.
- The built SPA has no `VITE_GOOGLE_MAPS_API_KEY`: checkout rendered its “map unavailable” state and emitted no Google Maps request. Actual map rendering is **BLOCKED** on local build configuration. No Maps key was inferred or exposed.
- Saved-address checkout and manual-address fallback were exercised. GPS permission denial, map click/autocomplete, and responsive tablet/mobile flows remain NOT RUN.

### Regression and local build evidence

- `APP_ENV=testing DB_DATABASE=primeclassy_testing go test ./internal/agentadmin -count=1` — PASS, including encrypted-secret preservation, first-time required-key validation, unreadable-ciphertext no-mutation, and origin-ID projection.
- `APP_ENV=testing DB_DATABASE=primeclassy_testing go test ./internal/api -count=1` — PASS.
- `APP_ENV=testing DB_DATABASE=primeclassy_testing go test ./internal/shipping -count=1` — PASS, including live-courier-options contract and disabled-ORS → KMSIT regression.
- `go vet ./internal/api ./internal/agentadmin ./internal/checkout ./internal/shipping ./internal/courier ./internal/dispatch ./internal/inventory ./internal/orders` — PASS.
- `APP_ENV=testing DB_DATABASE=primeclassy_testing go build ./cmd/api` and `docker compose build api` — PASS. The temporary test API was recreated from that image and stayed attached only to the testing database. The primary local API container was not restarted; there was no production deployment.
- `npm run test -- --run src/views/admin/__tests__/AdminReturnsView.spec.ts src/views/dashboard/__tests__/AgentShippingProvidersKmsit.spec.ts` — PASS, 14 tests.
- `npm run type-check` and `npm run build-only` — PASS. Vite emitted the existing large-chunk advisory.
- Real Chromium Playwright ran against the rebuilt SPA and testing API. RajaOngkir quote/order, ORS checkout quote, KMSIT fallback checkout, Finance/Admin return permissions, live provider settings/connection, and GPS/manual-fallback checks are recorded above.
- `git diff --check` — PASS. Code/test commit: `0dbc4c47e47deb3cbf66b92a08f3356a5d46a56a` on branch `main`. Report update is being committed separately. Build image is local only; testing API is current, primary local API is not restarted, and production remains untouched.

### Current 45-area functional matrix

Area-level status is intentionally PARTIAL unless the area’s applicable UI/API/DB/negative/RBAC workflows were all audited. A passing representative path does not make a whole area PASS. The migration denominator remains 45 areas / 375 active Go routes; REM-11 remains excluded.

| Area | Representative workflow / role | UI | API | DB | Negative / RBAC | Status / evidence |
|---|---|---|---|---|---|---|
| Addresses | Konsumen selects saved address; GPS coordinates/manual fallback | Partial | Geocode 200, unmatched | Read-only master lookup | Exact-match fails closed | PARTIAL — GPS screenshot |
| Admin operations | Admin return controls and role access | Partial | Return list 200 | Return workflow rows | Admin has no refund action | PARTIAL — RBAC browser check |
| Agent | Agen profile and shipping configuration | Partial | Profile/provider routes 200 | Encrypted test configs | Blank-key retention tested | PARTIAL — provider/browser evidence |
| Agent directory | Public store directory browse, map links and referral registration | Complete for public `GET /agents` route | Anonymous and authenticated `GET /agents` 200, 2 rows | Two active Agent profiles match API count | Contract exposes only address/coordinates/name/phone/referral; omits email/user_id/status; referral navigates to registration | PASS — real Chromium desktop/tablet/mobile |
| CMS articles | Published article list/detail, invalid type, hidden draft, missing slug | Complete for public article endpoints | List/detail 200; invalid type 422; unknown and draft slug 404 | One published article, two translation rows, zero draft rows; synthetic cover served by isolated test API | Anonymous public read expected; admin CMS guard separately verified (anonymous 401); draft leak denied | PASS — real Chromium desktop/mobile, API and test DB readback |
| Identity/session | Seeded active roles login/session/logout; consumer own-order vs other-owner read | Partial | Login/me/logout and owner-scoped order reads | Own order 9 HTTP 200; other consumer order 2 HTTP 404 | Full IDOR/cross-agent matrix absent | PARTIAL — role smoke + ownership probe |
| Catalog bestsellers | Public Agent-scoped results and query validation | Partial | Real-browser API: valid 200 empty; invalid period/limit/ref/agent_id 422 | Zero qualifying receipt rows match empty hidden result | Invalid query validation sampled; populated-rank/reversal matrix absent | PARTIAL — no active homepage bestseller block/UI admin coverage |
| Catalog | Storefront product listing/detail/cart | Partial | Product and catalog reads 200 | Seed product/cart used | Catalog CRUD/ownership not audited | PARTIAL — checkout browser |
| Catalog categories | Public hierarchy/filter plus category create/update/delete contract | Complete | Public categories 200; Kue product filter 200 (4); unknown filter 200 (0); Admin/Agen create 201; Super Admin update/delete 200 | 2 active categories, 4 active Kue-tree products; synthetic categories removed; 2 create audit events retained | Duplicate slug, missing parent, self-parent and cycle 422; anonymous write 401; Consumer write 403; Admin/Agen update/delete 403 | PASS — Chromium, API/RBAC and test DB |
| Checkout | Raja shipping order and ORS/KMSIT quotes | Partial | Courier options/quote/order 200/201 | Order/shipment fee readback | Validation matrix incomplete | PARTIAL — live provider E2E |
| CMS admin | Super Admin article list, duplicate-slug validation, draft create/delete | Partial | List 200; duplicate slug 422; draft create 201; delete 200; anonymous list 401 | Draft row and synthetic Super Admin account both removed; direct counts 0 | Super Admin allowed; anonymous denied; non-Super-Admin denial and page/homepage/media/language mutations untested | PARTIAL — real Chromium + DB cleanup readback |
| Commissions | Orders #4/#9 commission recipients/amounts | Partial | Workflow-created | Three approved rows verified for each sampled order | Settlement/negative cases absent | PARTIAL — DB readback |
| Consent-events | Order consent context/event reads and capture role gate | Partial | Admin reads 200; anonymous reads 401; Admin OTP attempt 403 by capture-role gate | Read-only `consent_events` count 0; no mutation | Session required; Admin is intentionally not a capture role | PARTIAL — browser/API probe; no event exists to render |
| Consent | OTP-verified capture, state transition, withdrawal/dispute/reinstate | BLOCKED | No authorized capture-role OTP flow run | No consent row changed | Successful OTP delivery would send external email; user prohibited customer email without authorization | BLOCKED — safe testing requires a non-delivering test mail channel or explicit authorization |
| CRM | Branch Admin customer list, stage/archive filters | Partial | List, FU, Deal, archived filters 200; anonymous list 401 | Branch 977 has 0 CRM customer rows; read-only aggregate matches empty UI | Admin is read-only (no create button); write, detail isolation, visit/OTP, and assisted-order scopes untested | PARTIAL — real Chromium/API/DB |
| Dashboard | Role landing/dashboard smoke | Partial | Dashboard reads sampled | Full metric reconciliation absent | Role content/branch matrix absent | PARTIAL — seeded role smoke |
| Delivery refusals | Reject post-delivery refusal and Coordinator-only list scope | Partial | Courier refusal on delivered item 422; Courier refusal-list access 403 | Refusal count stayed 0; shipment stayed delivered; item stayed terkirim | Terminal-state write rejected; Koordinator route denied to Courier; positive refusal/reverse-custody lifecycle absent | PARTIAL — real browser session/API/DB |
| Dispatch | Koordinator fulfillment/assignment | Partial | Request/receive/assign 200 | Shipment state read | Full denial/concurrency matrix absent | PARTIAL — orders #4/#9 workflow |
| Google Sheets | Credential/destination availability; sync/export | BLOCKED | No browser/provider request; test API credential file unavailable and no destination | `sheets_destinations`, `sheets_configs`, `sheets_sync_logs` each contain 0 rows in test DB | No Owner authorization to read/use any Google service credential from primary-local sources; no external call made | BLOCKED — no test credential/destination and no authorized source |
| CMS homepage | Public product block rendering | Partial | `/homepage` 200; synthetic image loaded at desktop/tablet/mobile | Active block links product 1; test-only file supplied in isolated API storage | Empty/error content and admin edits/permission untested | PARTIAL — browser and responsive probe |
| Installer | Existing install state and sealed setup guard | Partial | Real Chromium `/setup` redirected to `/`; install status 200; requirements endpoint 403 when locked | Read-only status confirmed schema and Super Admin present; no writes | Installed guard verified; fresh-database provisioning path untested | PARTIAL — installed environment only |
| Invoices | Existing issued order PDF download and owner/branch access | Partial | Same-branch Admin invoice HTTP 200 `application/pdf`; other branch 403; anonymous 401 | Order 9 stayed issued with one invoice snapshot before/after | Role/branch denial sampled; payment grouping, invoice config and PDF/layout matrix untested | PARTIAL — real Chromium + DB readback |
| Courier | Pickup/delivery and return pickup | Partial | Item pickup/delivery proof 200 | Shipment/item/audit verified | Courier ownership matrix incomplete | PARTIAL — orders #4/#9 workflow |
| Languages | Public locale + admin language lifecycle | PASS | Public list 200; Super Admin create/update/activate/default lifecycle; invalid and forbidden default transitions 422 | Synthetic `zz` row safely removed; baseline `id`,`en` unchanged; translation fallback to default verified | Anonymous admin 401; Admin/Consumer 403; public locales 200 | PASS — Chromium/API/DB, locale persistence and Arabic RTL |
| Catalog management | Super Admin category lifecycle; product and variation draft create, duplicate validation, images, deletion | Partial | Categories 201/200/200; product and variant 201; both image uploads 201; duplicate SKU 422; permanent deletes 200 | Product, product fee, variation, variation fees, catalog SKU, image rows/files and temporary users all 0 after cleanup | Duplicate SKU rejected; draft detail hidden; broader role, import, stock and order-linkage matrix remains open | PARTIAL — real Chromium + API + test DB readback |
| Media | Synthetic payment/shipment proof upload | Partial | Uploads returned success | Media refs read in workflow | MIME/size/access matrix absent | PARTIAL — synthetic proofs |
| Notifications | In-app own-notification list, mark one read, unread filter | Partial | List/unread count 200; mark-read 200; anonymous list 401 | Synthetic row changed unread→read then deleted; prior user row/unread counts restored to baseline 1/1 | Own row only; cross-user denial, pagination/validation and producer/idempotency cases absent | PARTIAL — real Chromium + DB readback |
| Item receipts | Warehouse handover/receipt proposal | Partial | Proposal/receive 201/200 | Stock movement readback | Duplicate/overreceipt tests absent | PARTIAL — orders #4/#9 workflow |
| Orders | Live Raja order paid and delivered; previous return/refund workflow | Partial | Quote/order/payment/fulfillment sampled | Totals/statuses/shipment linked | Cross-owner read denied (404); idempotency/double-submit matrix absent | PARTIAL — orders #4/#5/#9 |
| CMS pages | Admin create/edit/publish/unpublish/delete; public Indonesian/English render | Complete for static-page lifecycle | Create 201; duplicate slug 422; update/publish/unpublish/delete 200; public draft/unknown 404 and published 200 | Synthetic page and both translations removed; exact slug row counts return 0 | Anonymous CMS API 401; Consumer CMS API 403; published page rendered as anonymous | PASS — real Chromium, API and test DB |
| Payment proofs | Synthetic transfer proof and Finance simulation | Partial | Upload/review/approve 200 | Payment status/amount verified | Reject/idempotency cases absent | PARTIAL — orders #4/#9 |
| Products | Kue Lumpur storefront/checkout | Partial | Detail/list 200 | Existing fixture product only | New product CRUD/duplicate validation absent | PARTIAL — storefront path |
| Profile | New Agent store profile update/reload | Partial | Save/read sampled | Test Agent profile readback | Invalid/cross-agent profile cases absent | PARTIAL — new Agent browser workflow |
| Promotions | Admin voucher validation, isolated create/read/delete | Partial | Voucher list 200; invalid value 422; create 201; delete 200; anonymous list 401 | Temporary inactive product-targeted row verified and removed; DB count 0 after cleanup | Admin browser path allowed; anonymous read denied; broader branch/cross-role matrix absent | PARTIAL — real Chromium + testing DB |
| Referral | New consumer Agent-code attribution through completed order | Partial — real-browser registration/order workflow | Registration 201; `/auth/me` linked Agent 977; order 9 commissions linked beneficiaries | Consumer linked to Agent 977; 3 commission rows | Invalid/expired/reused/cross-Agent cases absent; one in-branch case only, abuse/isolation incomplete | PARTIAL — order 9 branch workflow |
| Regions | Raja destination search and reverse-geocode | Partial | Search/geocode 200 | Master mismatch confirmed | No fuzzy mapping | PARTIAL — provider/GPS evidence |
| Reporting | Admin transaction, fee, cancellation/refund, payment-status tabs | Partial | 5 visible report tabs returned 200; direct Agent fee report 403; anonymous finance report 401 | Report-to-ledger totals not reconciled | UI omits Agent fee tab for Admin; direct endpoint is denied; other-role scope and invalid filters untested | PARTIAL — real Chromium; no financial reconciliation |
| Returns | Consumer request → pickup → inspection → refund simulation | Partial | Workflow transitions 200 | Restock/refund/order ledger checked | Repeated refund/invalid return matrix absent | PARTIAL — completed return #1 |
| Website settings | Public site settings and brand render | Partial | `/settings` HTTP 200; frontend title/brand consistent | Read-only `settings` rows; no mutation | Public response has no secret/password/key/token fields; invalid/admin update and settings-admin RBAC untested | PARTIAL — real Chromium storefront |
| Shipping/delivery | RajaOngkir, ORS, KMSIT and fallback | Partial | Live tests/quotes 200 | Encrypted configs and fee snapshots | Timeout/quota/invalid provider matrix absent | PARTIAL — live provider evidence |
| Agent inventory | Official receipt/fulfillment and source checks | Partial | Warehouse/dispatch actions sampled | Transit/sellable and shipping movement read | Concurrency/over-request cases incomplete | PARTIAL — orders #4/#9 workflows |
| Sub inventory | Sub-owned stock, replenishment targets, own requests/detail | Partial | Stock 200 (2 rows), targets 200 (4), own requests/detail 200, missing request 404, anonymous 401 | 2 stock rows and own request #1 (`requested`) read; no mutation | `requested_by` query cannot widen caller's result; cross-Sub/branch IDOR, writes, transfer/reservation lifecycle not tested | PARTIAL — real Chromium/API/DB readback |
| User management | New Agent registration; branch Admin/Gudang/Coordinator/Courier creation | Partial | Registration/create/login sampled | Synthetic users and referral attribution read back | Full role CRUD/denial/cross-Agent matrix absent | PARTIAL — branch workflow |
| Warehouse stock | Official order fulfillment receipt and stock-addition request/rejection | Partial | Order proposal/receipt 201/200; Gudang request 201; Admin create denied 403; rejected request 200 | Existing order #4/#9 transit/inventory movement readback; rejected addition had zero stock movements | Empty rejection reason blocked in UI; invalid role denied; shortage/duplicate receipt cases remain open | PARTIAL — order fulfillment and real Chromium request/reject |
| Warehouse operations | Gudang addition request → Admin review/rejection; separate order proposal/receipt | Partial | Gudang UI request 201; Admin requester POST 403; blank rejection blocked locally; valid rejection 200 | Request #5 rejected with zero linked stock movements, then exact synthetic row removed; baseline request count restored | Admin cannot create as Gudang; reason required; positive addition approval/ledger lifecycle and full concurrency matrix remain open | PARTIAL — real Chromium + API + DB |

**Area totals before the Promotions probe:** 45 areas: FULL PASS 0, PARTIAL 32, FAIL 0, BLOCKED 0 at area-status level, NOT RUN 13. The 10 workflow evidence rows at that point were all PARTIAL. No source-code defect was discovered or fixed in that docs-only continuation. One test-media fixture gap was corrected by adding a valid synthetic JPEG only to isolated test API storage and browser-verifying it. CMS edit/RBAC, negative-path, and full integration coverage remain open. The complete sub-workflow catalog is not yet enumerated, so the total count of all intended workflows remains unfinalized.

### Remaining blockers and verdict

- **A-01 — Acceptance breadth:** At this report point, 13 areas remain NOT RUN and 32 were representative-path PARTIAL (updated by the dated continuation below). New Agent creation/activation, new product/category CRUD, authorized stock receipt for a newly created Agent, broad role CRUD/denial/cross-Agent isolation, settlement/reporting, and remaining active modules still need real UI/API/DB tests. REM-11 stays excluded.
- **A-02 — Map configuration:** testing build has no `VITE_GOOGLE_MAPS_API_KEY`; map rendering and map-picker interaction cannot be verified until a valid local test configuration is supplied. Do not infer or copy a production key.
- **A-03 — Reverse-geocode fixture match:** the live public geocoder’s exact Bandung village/district chain is absent from the current test master data. GPS coordinates are captured and manual fallback works; exact automatic region selection remains unverified. Resolve only with authoritative region fixture data or a matching test coordinate.
- **A-04 — Provider negative matrix:** live happy paths and both KMSIT profiles passed, but invalid credential, invalid origin/destination, no courier, timeout, rate-limit, malformed provider response, and ORS failure-triggered fallback still lack end-to-end evidence. Stub regressions cover selected parser/fallback behavior only.
- **A-05 — Browser evidence breadth:** a real desktop trace and representative desktop/tablet/mobile checks now exist for public directory/catalog/CMS screens, but the trace is not sanitized and console assertions plus responsive/all-role workflows remain incomplete across most modules.

**Final verdict: NOT PASS / IMP-011 NOT CLOSED.** Shipping credentials, provider connectivity, live quote/checkout, current test ciphertext use, trigger repair, and representative order/fulfillment/return flows now have real evidence. The all-active-workflows acceptance condition is not met while A-01 through A-05 remain open. The local source commit is `0dbc4c47e47deb3cbf66b92a08f3356a5d46a56a`; the testing API runs the current source image, the primary local API was not restarted, and no production deployment occurred.

### Follow-up: KMSIT supported routing profiles (2026-11-23)

Real Chromium against the testing SPA/API logged in as the test Agent, saved the KMSIT profile as `motorcycle` with the token field blank, ran `POST /api/v1/agent/shipping-providers/3/test`, and observed HTTP 200 with 3.33 km / 4 minutes. The browser then restored `car`, re-ran the live test, and observed the same HTTP 200 / 3.33 km / 4 minutes. Both profile saves returned HTTP 200; the final UI reflected `car`. Provider credential was neither read nor displayed. This closes the alternate-profile happy-path item only; provider negative/error cases remain open.


### Follow-up: complete Agent branch order fulfillment (2026-11-23)

A fresh synthetic branch workflow was executed in a real Chromium browser against the rebuilt local SPA and the isolated Go test API (`APP_ENV=testing`, `DB_DATABASE=primeclassy_testing`). The main-local database was not a write target and production was not accessed. For continuity, a random temporary password was set only for the synthetic Koordinator and Kurir test users in `primeclassy_testing`; no business user credential or provider secret was changed. Temporary passwords and hash helper files for synthetic Koordinator, Kurir, and Konsumen accounts were kept outside Git and removed after their browser runs.

- A new synthetic Agent was registered and configured its own store profile through the browser. The Agent created synthetic Admin and Gudang users; Gudang requested one Kue Lumpur unit and Admin approved it. Agent sellable readback moved Transit 0→1 and Available 0→1. A new consumer registered with that Agent referral attribution; catalog showed the real fixture product and available stock.
- Agent saved the Owner-authorized RajaOngkir and ORS credentials through the UI into the test database, selected a live Bandung destination and enabled courier services. Provider connection tests passed (HTTP 200). Checkout displayed 18 live courier/service options, selected TIKI ECO Rp6.000, and `/checkout/quote` returned HTTP 200 (total Rp53.500). The ORS route with distinct coordinates returned HTTP 200 / 2.47 km / 6 minutes. No key or ciphertext was included in output or evidence.
- Consumer created test order `D-112600005` (order 9) through the browser; `/orders` returned HTTP 201 and `/orders/9` returned HTTP 200. A synthetic proof image was uploaded and Finance approved the test bank-transfer payment in the browser; no real funds moved. Agent moved the order into `diproses`.
- Coordinator requested fulfillment in Dispatch; Gudang submitted a synthetic handover proof through the warehouse UI (proposal create HTTP 201). Coordinator receipt confirmation through `Penerimaan Gudang` returned HTTP 200. Dispatch showed received 1 and outstanding 0; Coordinator assigned the synthetic branch Courier via UI (`PATCH /shipments/6/courier` HTTP 200).
- Courier UI took the order (`POST /shipments/6/items/8/status` HTTP 200), attached a synthetic delivery image, and marked it delivered (`POST /shipments/6/items/8/status` HTTP 200). After delivery the order disappeared from the courier active queue.
- Direct readback from `primeclassy_testing`: order 9 `terkirim` / `paid`; order item 8 `terkirim`, original/fulfilled quantity 1/1; shipment 6 `delivered` with non-null `shipped_at` and `delivered_at`. Proposal item 4 recorded quantity 1, accepted 1, short 0, damaged 0. Stock ledger showed factory receipt +1 to Transit, reservation +1 for order 9, fulfillment Transit −1 and Shipping +1. Final Agent balance was Transit 0 / Shipping 1. Commissions were three approved rows: Agent Rp8.000, Sales Rp4.000, Courier Rp2.000.
- This fresh transaction verifies the post-fix delivered shipment aggregate in browser/UI plus database (superseding the earlier pre-fix aggregate failure evidence). It does not close negative-path, concurrency, reconciliation or 45-area coverage requirements. The Playwright trace was NOT RUN; the transaction was an internal test only, with no carrier booking or external shipment.

**Status remains NOT PASS / NOT CLOSED.** At the end of this follow-up, the area matrix is 45 total: FULL PASS 0, PARTIAL 32, FAIL 0, BLOCKED 0 at area-status level, NOT RUN 13. Existing open items A-01 through A-05 remain active: broad API/role/error/RBAC coverage; absent Google Maps test key; exact reverse-geocode region fixture mismatch; provider negative/failure matrix; and trace sanitization plus remaining-module responsive/console verification. Local code commit remains `0dbc4c47e47deb3cbf66b92a08f3356a5d46a56a`; no code was changed in this follow-up. Test API is running the current local image; primary local API was not restarted; no deployment occurred.


### Follow-up: consumer order ownership check (2026-11-23)

Using the synthetic Konsumen account for order 9 in real Chromium, `GET /api/v1/orders/9` returned HTTP 200. Reading order 2, which belongs to another consumer and another Agent in `primeclassy_testing`, returned HTTP 404 with the standard envelope and no order data. The test consumer was not allowed to enumerate or read the other user’s order. This is sampled owner isolation evidence only; broader cross-Agent, admin/role, and order mutation IDOR cases remain open under A-01.


### Workflow evidence matrix — recent real-browser probes (2026-11-23)

| Area | Feature | Role | Browser | API | DB | Negative | RBAC | Regression | Evidence | Status |
|---|---|---|---|---|---|---|---|---|---|---|
| Agent directory | Public directory, referral navigation and response contract | Public visitor | Real Chromium desktop/tablet/mobile; 2 cards and map links; referral navigates to registration; no overflow or browser errors | `GET /api/v1/agents` 200 anonymous and Consumer; 2 rows, exact public-field allowlist | Two active Agent profiles match API count | No parameters accepted; empty-state not applicable | Public read contract verified; directory contains no admin mutations | No source change or scoped regression applicable | `/private/tmp/imp011-pw/agent-directory-*.png` | PASS |
| CMS homepage | Render active product block and responsive layout | Public visitor | Real Chromium at desktop/tablet/mobile; synthetic product JPEG loaded; no horizontal overflow | `GET /api/v1/homepage` HTTP 200; one product block | Read-only DB: one active `product` block points at product 1 | Empty/error content and CMS edit/RBAC cases absent | Public read only; CMS homepage editing permissions not tested | No source change; no regression suite run | Browser screenshots `/private/tmp/imp011-pw/cms-home-{desktop,tablet,mobile}-valid-media.png`; API/DB readback above | PARTIAL |
| Orders / Identity-session | Consumer reads own order and attempts another consumer’s order | Konsumen | Real Chromium login to synthetic test account; authenticated browser `fetch` | `GET /orders/9` HTTP 200; `GET /orders/2` HTTP 404 with standard envelope and no order payload | Read-only ownership mapping confirmed order 9 belongs to test consumer 980 and order 2 to a different consumer/Agent | Cross-owner read denied | One consumer-order ownership case; broader IDOR/RBAC matrix still open | No source change; no regression suite run | Added in prior continuation; summarized in checkpoint | PARTIAL |
| Catalog bestsellers | Agent-scoped bestseller read + query validation | Public visitor | Real Chromium on storefront; no bestseller block configured in current homepage | Valid scoped request returned 200 / empty / hidden=true; invalid period, limit, overlong ref, and non-integer Agent ID each returned 422 on the expected field | No eligible paid/fully-received Agent receipt rows for this Agent; count 0 agrees with empty result | Invalid query cases verified | Public read only; Super Admin homepage configuration/RBAC not tested | No source changes; no regression suite run | Sanitized Playwright output contains case/status/count/error-field only; script and output remain outside Git | PARTIAL — no populated result/UI block |
| Catalog categories | Public hierarchy/filter and category CRUD/RBAC | Public, Super Admin, Admin, Agen, Consumer, anonymous | Real Chromium desktop/mobile; Kue shows 4 products; no overflow/errors | Categories and filtered products 200; unknown category returns empty 200 | 2 baseline categories and 4 matching Kue-tree products; synthetic categories removed | Duplicate slug, missing parent, self-parent and cycle 422; write role matrix verified | Anonymous write 401; Consumer write 403; Admin/Agen update/delete 403; Super Admin CRUD succeeds | No source change; test media remained outside Git | `/private/tmp/imp011-pw/catalog-categories-{desktop,mobile}.png` | PASS |
| CMS articles | Published list/detail, invalid type, unknown/draft slug | Public + Super Admin | Chromium desktop/mobile list/detail; cover decoded; no overflow/errors | List/detail 200; invalid type 422; unknown/draft 404 | One published article, 2 translations, 0 drafts; test-only cover fixture | Draft is hidden; anonymous admin list 401 | Public reads and CMS draft control verified in isolated testing stack | No source change; no regression suite applicable | `/private/tmp/imp011-pw/cms-articles-*.png`, `/private/tmp/imp011-pw/cms-article-detail-*-verified.png` | PASS |
| CMS pages | Super Admin draft/edit/publish/unpublish/delete; public translation render | Super Admin + anonymous + Consumer | Chromium English desktop/Indonesian mobile; published content rendered without overflow | Create/edit/publish/unpublish/delete 201/200; public draft/unknown 404, published 200 | Synthetic page and both translation rows removed | Duplicate slug 422; anonymous admin 401; Consumer 403 | Full isolated page lifecycle and public role checks | No source change; no regression suite applicable | `/private/tmp/imp011-pw/cms-page-{desktop,mobile}.png` | PASS |
| Languages | Public locale, translation fallback, and admin language lifecycle | Super Admin + public/anonymous/Admin/Consumer | Public selector switched English and Arabic; reload retained both; `lang=en/ltr`, `lang=ar/rtl` | Public `/languages` reflected activation; CMS English request fell back to Indonesian default translation | `zz` create 201; duplicate/malformed create 422; update 200; set-default/activate 200; default deactivation and inactive default 422; public active filtering verified | Admin languages: anonymous 401, Admin/Consumer 403; public list 200 | Test language row deleted with exact inactive/nondefault/no-translation guard; DB returned to `id`,`en` baseline | No source change; no regression suite applicable | `/private/tmp/imp011-pw/language-en.png`, `language-ar.png`; latest real-browser output `/private/tmp/imp011-pw/languages-verification-neutral.mjs` | PASS |
| Website settings | Verify public site metadata contract and storefront branding | Public visitor | Real Chromium homepage showed configured brand/title | `GET /api/v1/settings` HTTP 200; public fields only, no secret-like keys | Read-only settings table count; no mutation | Secret-like key-field check negative; SEO meta contract not verified | Public route only; admin settings edits/RBAC not tested | No source changes; no regression suite run | `/private/tmp/imp011-pw/website-settings-public.png`; API and DB summary | PARTIAL |
| Referral | Consumer registration attribution through Agent code to completed order | Agen/Konsumen | Real Chromium created a synthetic consumer using the new Agent’s referral code; later completed checkout and order flow | Registration 201; `/auth/me` returned linked Agent id 977 | Consumer row linked to Agent 977; order 9 produced Agent/Sales/Courier commission rows | Invalid, expired, reused, and cross-Agent referral cases absent | One in-branch attribution case only | No source changes; no regression suite run | Detailed order #9 evidence in preceding branch workflow section | PARTIAL |
| Promotions | Admin creates an inactive voucher targeted to product 1; invalid-value validation; delete cleanup | Admin / anonymous | Real Chromium on isolated storefront; voucher shown as nonactive before deletion | List 200; invalid `value=0` POST 422 with `value` error; create 201; delete 200; anonymous list 401 | Temporary code inserted then deleted; direct read-only count from `primeclassy_testing.vouchers` = 0; final API list empty | Invalid numeric boundary and no-session read denied | Admin could access management UI; anonymous request denied; other roles/Agent scope not tested | No source change, so no source regression suite was applicable | `/private/tmp/imp011-pw/promo-cycle.mjs`; sanitized output recorded outside Git; temporary browser workspace only | PARTIAL |
| CRM | Branch Admin list and stage/archive filters | Admin / anonymous | Real Chromium desktop/mobile; empty-state layout; no horizontal overflow | List/FU/Deal/archived all 200; anonymous 401; per_page=101 capped at 100 | Read-only count for Agent 977 is 0, matching UI/API; no writes | Session required; Admin create action absent | Admin read-only verified in UI; detail/cross-branch/write matrix absent | No source change or regression suite applicable | `/private/tmp/imp011-pw/crm-customers-{desktop,mobile}.png`; sanitized API summary | PARTIAL |
| Reporting | Admin visible report tabs and Agent-fee denial | Admin / anonymous | Real Chromium; five tabs loaded; 390px mobile no overflow | Transactions, sales/korsal fees, courier fees, cancellations/refunds, payment status all 200; direct Agent-fee 403; anonymous finance 401 | Row counts observed only; no transaction/ledger reconciliation performed | Admin denied Agent-fee route | Admin role visibility and denial verified; other roles, filters and exports absent | No source change or regression suite applicable | `/private/tmp/imp011-pw/reports-desktop.png`; response counts 1/2/1/3/1 (not reconciliation) | PARTIAL |
| Invoices | Download already-issued order 9 PDF; try foreign-branch and anonymous access | Branch Admin / anonymous | Real Chromium download completed; PDF not retained; button visible on order 9 | Invoice response 200 `application/pdf`, 2,124 bytes; order 2 denied 403; anonymous 401 | `invoice_issued_at` remained set and snapshot count stayed 1 before/after | Cross-branch and no-session denial verified | Same-branch Admin allowed; other role/owner matrix absent | No source changes; PDF issuance was already complete, so no issuance regression ran | API response headers/length only, no invoice content or PII logged; test browser temp container removed at exit | PARTIAL |
| CMS admin | Super Admin manages temporary draft article | Super Admin / anonymous | Real Chromium created and removed draft via admin UI | CMS list 200, duplicate slug 422 (`slug`), create 201, delete 200; anonymous list 401; draft public read 404 | Test article slug count 0 and synthetic Super Admin user count 0 after cleanup | Draft stayed unpublished; no public content leak | Super Admin access demonstrated; other authenticated role denial matrix absent | No source change or regression suite applicable | Temporary test user/article deleted; output contains statuses/field name only | PARTIAL |
| Notifications | Admin reads and marks a synthetic in-app event read | Admin / anonymous | Real Chromium; event title was synthetic, no screenshots or payloads retained | List/unread-count 200; mark-read 200; fresh anonymous list 401 | Inserted exact test row, verified read_at set, deleted it; original row/unread baseline restored to 1/1 | No external send; no-session access denied | Own notification only; cross-recipient 404 not tested | No source change/regression suite applicable | Sanitized output reports unread 2→1 and API statuses only | PARTIAL |
| Catalog management | Super Admin category create/rename/delete and duplicate validation | Super Admin | Real Chromium on product-management page; temporary category appeared and was removed | Duplicate `Kue` 422; temporary create 201, rename 200, delete 200; public category list 200 and no temporary entry | Temporary category rows 0 after cleanup; synthetic Super Admin user row deleted | Duplicate root name rejected without mutation | Super Admin allowed; Admin/Agen create-only versus edit/delete denial not tested | No source change/regression suite applicable | API statuses only; temporary user/category removed; no external integrations | PARTIAL |
| Catalog management | Super Admin product draft create, public invisibility, duplicate SKU rejection, permanent cleanup | Super Admin | Real Chromium on the freshly built isolated test SPA; create form and management list | Product POST 201; default fee PUT 200; public search 200 with 0 match; draft detail 404; duplicate SKU POST 422 (`sku`); management list 200/count 1; permanent delete 200 | Direct testing DB readback after cleanup: product, product_fees, catalog_skus, images, variations, and temporary Super Admin each 0 | Duplicate SKU rejected without inserting a second product; draft is not publicly visible | Super Admin allowed; cross-role product write/read matrix remains open | Regression: `ProductFormView.gallery.spec.ts` 6/6; Vue type-check/build and targeted Oxlint/ESLint passed | Sanitized Playwright status/count output; script and synthetic identity stayed under `/private/tmp`; no screenshots, secrets, or credentials retained | PARTIAL |
| Catalog management | Super Admin creates a draft product with one staged variation, variant image and product image; verifies visibility and cleanup | Super Admin | Real Chromium create form and product-management UI; test-only JPEG supplied to each gallery | Product POST 201; variation POST 201; variation-fee PUT 200; both image POSTs 201; management detail 200; public draft detail 404; permanent delete 200 | Testing DB after cleanup: product, variation SKU, variation fees, catalog SKU and image rows all 0; temporary Super Admin deleted; test media file count 0 | Draft not public; initial upload attempt returned 500 because isolated container lacked its configured writable media mount; after mounting an isolated media root, both uploads returned 201 | Super Admin path exercised; cross-role image/variation authorization remains open | No source change; product-form regression/typecheck/build remained passing from `f876e0d` | Sanitized response status and relation fields only; script and test media outside Git; no credentials or retained image payload | PARTIAL |
| Delivery refusals | Assigned Courier attempts refusal on already-delivered order item | Courier / Coordinator scope | Real Chromium authenticated Courier session on courier dashboard; real browser fetch to refusal endpoint | Delivered item refusal 422; Coordinator-only refusal list denied 403 to Courier | `delivery_refusals` count remained 0; shipment 6 stayed `delivered`; item 8 stayed `terkirim` | Terminal-state action rejected and role split enforced | Courier cannot view Coordinator refusal list; positive Coordinator reverse-custody path not tested | No source changed; no refusal was persisted, so no rollback required | Sanitized output records status codes and DB state only | PARTIAL |
| Sub inventory | Sub user reads own stock, targets, request list/detail | Sales-Kurir-Sub / anonymous | Real Chromium opened `/dashboard/sub-stock` (“Stok Sub Saya”) | `/my` 200 (2 rows), replenishment targets 200 (4), own requests 200 (1), request 1 detail 200, nonexistent 404, anonymous 401 | DB shows 2 own stock rows and request #1 requested; no writes | Added `requested_by=1` query did not widen/alter the one-row result; no cross-Sub fixture to test foreign request | Active Sub account allowed; anonymous denied; Admin/Gudang/Agen roles not tested | No source change/regression suite applicable | Sanitized status/count output only; temporary password/email files removed | PARTIAL |
| Warehouse operations | Gudang requests one transit addition for product 1; Admin role denial and rejection | Gudang / Admin | Real Chromium used `/dashboard/warehouse` for both roles; UI empty-reason validation and rejection | Gudang POST 201; Admin requester POST 403 with CSRF present; valid reject POST 200; list reads 200 | Request #5 reached rejected, linked stock movements 0; exact request + both synthetic users removed; warehouse request count returned to baseline 3 | Admin cannot create; empty rejection reason showed UI error and sent no request | Gudang can request; Admin can reject but cannot submit as Gudang; broader role/branch matrix open | No source change; no scoped regression needed | Sanitized statuses only; random credentials and helper files removed; no movement/stock changed | PARTIAL |
| Google Sheets | Local prerequisite/credential availability only | N/A — blocked before UI/provider | No browser or Google API request because test destination/credential absent | Isolated test credential path unavailable; 0 destinations/configs/sync logs | No DB write or provider call | Primary-local Google credential source not read; not authorized for use | No sync/export attempted | No source change/regression suite applicable | Non-secret path readability and aggregate row counts only | BLOCKED |
The first media run reproduced a missing test storage fixture (the product/article DB rows referenced paths absent from the isolated API container). A valid synthetic JPEG was generated in the temporary Playwright workspace and copied only to that container’s media root. Browser hostname mapping routed asset requests to the isolated test web container; product and article images then loaded at desktop/tablet/mobile. No database or main-local storage mutation occurred. The expected unauthenticated `GET /auth/me` 401 is excluded from application error counts.

### Follow-up: Promotions validation and cleanup (2026-11-23)

Real Chromium exercised Admin voucher management against the current local SPA and the API configured for `primeclassy_testing`. The provider was not involved. `GET /promo/vouchers` returned 200. Submitting value 0 returned 422 for `value` and made no row. A temporary voucher targeted to product 1 was created with `is_active=false` (201), appeared in the Admin table as Nonaktif, and was deleted through the UI (200). The list returned 200 and no matching code; direct read-only SQL against the isolated testing DB confirmed zero matching `vouchers` rows. A fresh anonymous browser session received 401 for the protected voucher list. No production or primary-local DB was written, and no business pricing or checkout behavior was changed. This is a narrow positive/negative/RBAC sample only; discount CRUD, voucher redemption/applicability, other role/Agent scopes, update/toggle and edge cases remain untested.

**Updated area totals before the Consent probe:** 45 areas: FULL PASS 0, PARTIAL 33, FAIL 0, BLOCKED 0, NOT RUN 12. Promotions is PARTIAL, not PASS. This count is superseded by the dated Consent follow-up below.

### Follow-up: Consent read scope and safe OTP boundary (2026-11-23)

Using a synthetic branch Admin in real Chromium on `/orders/9`, the order detail rendered and called consent endpoints. `GET /orders/9/consent-context` and `/orders/9/consent-events` returned 200; context correctly reported `can_capture=false`, the event list was empty, and the panel remained hidden. Fresh anonymous Chromium requests to both routes returned 401. An authenticated Admin POST to the OTP endpoint was denied 403 by the capture-role gate; no OTP was issued or email sent. Direct read-only SQL confirmed `consent_events` remained at 0 rows. An earlier request without CSRF returned 419 before the handler and is not treated as a business validation result.

Consent event reads are PARTIAL (read scope/auth proven; no stored event or broader Agent/consumer IDOR matrix). Consent capture/state lifecycle is BLOCKED: the accepted capture path requires a successful OTP to a verified consumer email, and this audit is not authorized to send customer email. The test environment has no confirmed non-delivering mail sink; no email channel was invoked. A safe test sink or explicit send authorization is needed to test successful OTP verification and subsequent capture/withdrawal/state transitions.

**Updated area totals:** 45 areas: FULL PASS 0, PARTIAL 34, FAIL 0, BLOCKED 1, NOT RUN 10. IMP-011 remains NOT PASS / NOT CLOSED; no source code changed.

### Follow-up: CRM and Reporting read workflows (2026-11-23)

Real Chromium on the isolated API/SPA as synthetic branch Admin (`agent_id=977`) verified `/dashboard/crm/customers`: list returned 200 with zero rows, and the Follow Up, Deal, and archived filters each returned 200 with zero rows. The create control was absent for Admin as intended by the UI role contract. `per_page=101` was clamped to 100. A direct read-only SQL count for branch 977 was zero; a fresh anonymous browser received 401. Desktop and 390px mobile render had no horizontal overflow. No CRM row was created or modified. This is a read-only/empty-state sample; Sales/Korsal writes, populated customer details, branch-crossing IDOR, visits, OTP/link, assisted order and archive remain untested.

The same Admin used `/dashboard/reports` in real Chromium. The five role-visible tabs (Transactions, Sales & Korsal fees, Courier fees, Cancellations & refunds, Payment status) each fetched successfully (HTTP 200); the UI did not show Agent fees, and direct `GET /reports/fees/agent` returned 403. Fresh anonymous finance-summary access returned 401. Mobile rendering at 390px had no horizontal overflow. Response row counts were 1, 2, 1, 3 and 1 respectively; they are not financial reconciliation evidence. No report export was triggered and no report totals were reconciled against ledger/order rows. This remains PARTIAL pending role matrix, date/invalid-filter checks, export verification and database/financial reconciliation.

**Updated area totals:** 45 areas: FULL PASS 0, PARTIAL 36, FAIL 0, BLOCKED 1, NOT RUN 8. CRM and Reporting are PARTIAL. Consent remains BLOCKED at OTP lifecycle; IMP-011 remains NOT PASS / NOT CLOSED. No source code changed.

### Follow-up: Existing invoice download and access scope (2026-11-23)

Before testing, order 9 in `primeclassy_testing` already had `invoice_issued_at` set and one `order_invoice_snapshots` row. A same-branch Admin opened the real browser order page and downloaded the invoice: the UI download completed, API returned HTTP 200 `application/pdf` (2,124 bytes). The PDF was not saved or logged. Direct Admin access to order 2 (another branch) returned 403; anonymous invoice access returned 401. Afterward, order 9 remained issued and still had one snapshot. Thus no new invoice issue event, numbering, or snapshot was created. This verifies one already-issued PDF and access boundary only; order/payment grouping, config variants, owner and role matrix, PDF visual contents/accessibility, and multi-payment/partial-refund cases remain untested.

**Updated area totals:** 45 areas: FULL PASS 0, PARTIAL 37, FAIL 0, BLOCKED 1, NOT RUN 7. Invoices remains PARTIAL; Consent remains BLOCKED. IMP-011 remains NOT PASS / NOT CLOSED. No source code changed.

### Follow-up: CMS Admin draft workflow and cleanup (2026-11-23)

CMS admin endpoints require Super Admin, so a synthetic active Super Admin with a random password was inserted only into `primeclassy_testing` and removed at the end. In real Chromium, `/admin/articles` loaded through `GET /cms/articles` (200). On the create form, reusing the existing `tips-kue-imp010` slug returned 422 for `slug` without inserting. A unique article was created as `draft` (201); it appeared in the UI, while the public article detail returned 404. The UI delete action returned 200. Direct read-only SQL afterward confirmed zero rows for the temporary slug and zero rows for the synthetic user id. Anonymous CMS list access returned 401. No published content or external effects were involved.

This is one bounded Article draft workflow only. CMS pages, homepage block create/reorder/toggle, media, language admin, translation completeness, authenticated non-Super-Admin denial, and CMS public-cache behavior remain untested. No source code changed; no source regression suite was applicable.

**Updated area totals:** 45 areas: FULL PASS 0, PARTIAL 38, FAIL 0, BLOCKED 1, NOT RUN 6. CMS admin is PARTIAL. Consent capture/OTP remains BLOCKED; IMP-011 remains NOT PASS / NOT CLOSED.

### Follow-up: In-app notifications read lifecycle (2026-11-23)

Using the synthetic branch Admin in Chromium, a unique synthetic in-app notification row was inserted directly into `primeclassy_testing` (no email or WhatsApp dispatch). The page showed the unread count increase from the baseline 1 to 2. Clicking the row called `POST /notifications/admin/17/read` and returned 200; the unread count decreased to 1 and the Unread-only filter no longer showed the fixture. Read-only SQL confirmed `read_at` was set. The fixture row was deleted afterward; the Admin notification total/unread baseline returned to 1/1. Unauthenticated list access returned 401. No screenshot or notification contents were retained. This tests one caller-owned row only; cross-recipient 404, pagination, invalid queries, producer dedupe/retry, delivery failures and external delivery are not covered.

**Updated area totals:** 45 areas: FULL PASS 0, PARTIAL 39, FAIL 0, BLOCKED 1, NOT RUN 5. Notifications is PARTIAL. No source code changed; IMP-011 remains NOT PASS / NOT CLOSED.

### Follow-up: Category management create/rename/delete (2026-11-23)

The product-management UI showed the existing category tree to a temporary Super Admin seeded only in `primeclassy_testing`. Submitting duplicate root category name `Kue` returned HTTP 422 without insertion. A unique root category was created (201), renamed through the UI prompt (PATCH 200), and removed through the UI (DELETE 200). Public `GET /categories` remained 200 and contained neither temporary name after cleanup. An initial browser locator matched category parent selectors as well as the category row; no unexpected category mutation occurred. The accidentally created first temp category was identified by its exact synthetic name, deleted via UI (200), and verified absent before the second isolated cycle. Final direct SQL confirmed zero rows for all temporary names; temporary Super Admin user id 985 was also deleted. No product, stock, pricing or order rows were touched.

This is category-only coverage. Product create/edit/archive/import, create-only Agent/Admin category restrictions, hierarchy/cycle/parent conflicts, and full catalog integration remain untested.

**Updated area totals:** 45 areas: FULL PASS 0, PARTIAL 40, FAIL 0, BLOCKED 1, NOT RUN 4. Catalog management is PARTIAL; Consent OTP lifecycle remains BLOCKED; IMP-011 remains NOT PASS / NOT CLOSED. No source code changed.

### Follow-up: Installer state and first-run boundary (2026-11-23)

Real Chromium navigated to `/setup` against the isolated, already-installed test API. The router redirected to `/`. `GET /api/v1/install/status` returned 200 with `installed`, `has_tables` and `has_super_admin` all true. `GET /api/v1/install/requirements` returned 403 because the installation lock is present. This confirmed the post-install guard without attempting any installer writes.

Fresh installation remains unverified. The test environment already has a full schema and the checked-in `backend/cmd/migrate` intentionally provisions only Go-owned runtime tables (`pc_go_sessions`), not the business domain schema. No canonical full schema bootstrap/fresh database fixture is present in the repository, and no second disposable schema was provisioned in this probe. Do not claim first-run install PASS based on the locked-state check. A verified full schema bootstrap fixture/source is needed to exercise the wizard end to end without reintroducing Laravel.

**Updated area totals:** 45 areas: FULL PASS 0, PARTIAL 41, FAIL 0, BLOCKED 1, NOT RUN 3. Installer is PARTIAL for installed-state guard only; fresh provisioning remains an explicit acceptance gap. IMP-011 remains NOT PASS / NOT CLOSED. No source code changed.

### Follow-up: Delivery refusal terminal-state and role boundary (2026-11-23)

Using the already-assigned synthetic Courier account for shipment 6, a real Chromium session opened `/dashboard/kurir` and submitted a refusal attempt for order item 8, which had already been delivered. The API returned 422; no refusal row was created. The Courier then attempted `GET /dispatch/refusals`, which is Coordinator-only, and received 403. Read-only DB after the probe showed `delivery_refusals` count 0, shipment 6 still `delivered`, item 8 still `terkirim`. No order, inventory, shipment or refusal state changed. Temporary password/email files used for the synthetic account were removed.

This is negative terminal-state and role-gate evidence only; there is no active out-for-delivery fixture for a positive refusal. Courier refusal capture, partial quantity carving, Coordinator hand-back/receipt/disposition, retry and stock/accounting effects remain untested.

**Updated area totals:** 45 areas: FULL PASS 0, PARTIAL 42, FAIL 0, BLOCKED 1, NOT RUN 2. Delivery refusals is PARTIAL. IMP-011 remains NOT PASS / NOT CLOSED; no source code changed.

### Follow-up: Sub-owned inventory reads and request scope (2026-11-23)

Using the existing synthetic active Sales-Kurir-Sub account in real Chromium, `/dashboard/sub-stock` rendered “Stok Sub Saya”. API reads returned: own stock 200 with 2 stock rows, replenishment targets 200 with 4 rows, own request list 200 with 1 row, and request #1 detail 200. A nonexistent request id returned 404; unauthenticated own-stock read returned 401. Supplying `requested_by=1` to the list did not widen or alter the Sub's one-row result because ownership is derived server-side. Direct read-only DB queries confirmed 2 stock rows and request #1 remains `requested`; no inventory/reservation/request writes were performed. Temporary password/email files for the synthetic account were removed.

This covers read scope only. Request/cancel, Admin approve/reject, Gudang execute, Sub receive, transfer rows and reservation/lock-order/concurrency invariants remain unverified; no second Sub account exists in the current fixture to prove foreign-Sub isolation.

**Area totals at the end of the Sub probe:** 45 areas: FULL PASS 0, PARTIAL 43, FAIL 0, BLOCKED 1, NOT RUN 1. Google Sheets was still NOT RUN then; the later prerequisite audit below reclassifies it BLOCKED. Consent OTP remains BLOCKED; IMP-011 remains NOT PASS / NOT CLOSED. No source code changed.

### Follow-up: Google Sheets prerequisite audit (2026-11-23)

Only non-secret local metadata was checked; no credential file was opened, no primary-local Google configuration was read, and no Google API request, connection test, sync, or export was sent. The isolated test API's configured service-account path was not readable. Read-only counts in `primeclassy_testing` showed 0 `sheets_destinations`, 0 `sheets_configs`, and 0 `sheets_sync_logs`. With neither a test credential nor a configured destination, an actual provider check cannot run. Owner authorization in this session covers local shipping credentials only; it does not authorize access to Google service credentials from primary-local sources. Google Sheets is therefore BLOCKED, not PASS/NOT RUN.

**Updated area totals:** 45 areas: FULL PASS 0, PARTIAL 43, FAIL 0, BLOCKED 2, NOT RUN 0. The two blockers are the Consent OTP lifecycle (email authorization/safe sink) and Google Sheets live integration (credential/destination). Installer first-run remains unverified within its PARTIAL area. IMP-011 remains NOT PASS / NOT CLOSED.


### Follow-up: Product draft workflow and weight contract remediation (2026-11-23)

The first real-browser submit against the latest Go API reproduced HTTP 422 on a new simple draft product: the Vue form sent `weight_grams=0`, while `validateProductAdmin` requires a minimum of 1. No product row was inserted. Root cause was the create-form default and `min="0"` UI constraints; the variation creation defaults had the same mismatch with `validateVariationAdmin`.

Committed source fix `f876e0d` (`fix product form default weight contract`): simple product and staged/new variation defaults now start at 1 gram, and product/variation weight inputs advertise minimum 1. Server validation and business rules were not changed. Added a component regression asserting the create payload includes `weight_grams: 1`. Scoped validation in an isolated Linux copy of the current frontend source/lockfile (the host lacks Node): `ProductFormView.gallery.spec.ts` — 6/6 PASS; `npm run type-check` — PASS; `npm run build-only` — PASS (existing bundle-size advisory only); Oxlint on both changed files — 0 warnings/errors; ESLint on both changed files — exit 0; `git diff --check` — PASS.

After build, the isolated testing SPA served the new bundle and the latest Go API image was built from the repository backend source. Real Chromium in `primeclassy_testing` then logged in as a temporary Super Admin. Product creation returned 201 and default fee save returned 200. Public search returned 200 with zero draft matches and the draft detail returned 404. A second create using the same SKU returned 422 on `sku`; the management listing retained exactly one matching product. The UI permanent-delete action returned 200. Direct readback confirmed zero remaining rows for the exact product SKU, its fee, catalog SKU, images, variations, and the synthetic Super Admin. No stock/order/price/commission data was changed.

The API test container uses `HTTP_ADDR=:8082`; the inherited image healthcheck probes 8081. The isolated container was recreated with a matching test-only `/up` healthcheck and now reports `running/healthy`; `/up` through the isolated web proxy returned 200. Primary local API/SPA services and production were not restarted or changed. This additional workflow increases Catalog management evidence but does not make that area FULL PASS: variation, image, stock, import, ownership, and complete role matrices remain open.

**Current matrix:** 45 areas; FULL PASS 0, PARTIAL 43, FAIL 0, BLOCKED 2, NOT RUN 0. Consent OTP remains blocked by the external-email boundary; Google Sheets remains blocked because no authorized test credential/destination is available. IMP-011 remains NOT PASS / NOT CLOSED.


### Follow-up: Product variation and gallery workflow (2026-11-23)

The first browser attempt created a draft product and one variation (201/201), then the product-image upload returned 500 with `mkdir /srv/storage: permission denied`. Read-only environment inspection showed the isolated API had a private-storage mount at `/tmp/imp011-storage`, but its configured public `MEDIA_ROOT` `/srv/storage/public` had no writable mount. No image row/file was written. The partially created synthetic product/variation/zero-fee rows were removed through the Super Admin UI (`DELETE /products/20/permanent` 200); DB check confirmed cleanup. This was isolated test-container setup, not an application defect.

Added a separate disposable writable media mount at `/srv/storage/public` on the isolated test API container and reran the real browser workflow. A draft variation product was created (201), its staged variation was created (201), zero-valued variation fees persisted (200), and two synthetic JPEG uploads returned 201: one product-level image and one image linked to the variation. Management detail returned 200 and read back `has_variations=true`, draft status, weight 1g, `Ukuran=1kg`, and both images with their respective product/variation scopes and primary flags. Public draft detail returned 404. The UI permanent-delete action returned 200.

After cleanup, direct `primeclassy_testing` reads showed zero rows for the exact product, variation SKU, variation fees, catalog SKU and product images; the temporary Super Admin was deleted, and the isolated media directory held zero files. No stock/order/commission/primary-local/production data changed. Product create/variant/gallery coverage is now broader but remains PARTIAL: multi-variation/edit/delete, MIME/size errors, image reorder/primary lifecycle, authorized stock, role matrix and catalog-to-order linkage remain open.

**Current matrix remains:** 45 areas; FULL PASS 0, PARTIAL 43, FAIL 0, BLOCKED 2, NOT RUN 0. Consent OTP and Google Sheets remain blocked for their recorded authorization/configuration prerequisites. IMP-011 remains NOT PASS / NOT CLOSED.


### Follow-up: Warehouse stock addition request and safe rejection (2026-11-23)

Real Chromium on the isolated test SPA/API used synthetic Gudang/Admin users linked to Agent 10. Gudang opened `/dashboard/warehouse`, selected active test fixture product 1, and submitted one transit stock-addition request (HTTP 201). The first browser attempt stopped before Admin processing because the temporary Admin password file had been overwritten while preparing the second role hash. The exact pending request was removed only after readback showed it had no linked stock movement; no balance changed. Temporary Admin credentials were regenerated only in `primeclassy_testing`. Dashboard requests were allowed to finish before navigation on the successful rerun (Gudang KPI 200; Admin summary 200).

On the successful Admin browser session, a same-origin POST attempt to create a stock-addition request as Admin returned 403 with the XSRF cookie present. Clicking Reject with an empty reason showed the UI validation message and emitted no API request. Supplying a reason called the rejection endpoint, which returned 200; the row rendered `Ditolak`. Direct readback showed the request status `rejected` and zero `stock_movements` rows linked to it. The exact rejected synthetic request and both temporary users were then removed; the warehouse request table returned to its prior count of 3, and there are no remaining linked movements for the test request IDs.

This verifies request creation, requester-role denial, rejection validation and a no-stock-effect terminal path. It does not verify an approved factory receipt or stock transfer. Those positive paths add immutable stock ledger rows; the test will proceed only with a complete business workflow or retain valid synthetic ledger evidence rather than deleting ledger rows directly. No application source, pricing, stock balance, order, primary-local DB, or production data was changed. Warehouse stock/operations remain PARTIAL.

**Current matrix:** 45 areas; FULL PASS 0, PARTIAL 43, FAIL 0, BLOCKED 2, NOT RUN 0. IMP-011 remains NOT PASS / NOT CLOSED.


## Integrated variation order, fulfillment and return continuation (2026-11-23)

All business writes in this continuation used `primeclassy_testing` and the isolated Chromium SPA/API (`localhost:8094` / API `:8082`). The synthetic Agent 977 workflow used product 22 / variation 5 (`IMP011-VAR-1123-01-S`), order 10 (`D-112600006`), return 2 / item 2, and synthetic Courier profile 3. The regular local API/database and production were not mutated or deployed.

| Area | Feature | Role | Browser | API | DB | Negative | RBAC | Regression | Evidence | Status |
|---|---|---|---|---|---|---|---|---|---|---|
| Catalog / Checkout / Orders / Payment / Warehouse / Courier / Invoice / Reporting | New variation product → official stock request/approval → live RajaOngkir checkout quote → test order → synthetic payment proof/Finance approval → warehouse fulfillment → courier delivery → invoice download and Admin transaction report | Agent, Gudang, Admin, Konsumen, Keuangan, Koordinator Kurir, Kurir | Real Chromium throughout; product/variation forms, storefront, GPS/address, checkout, warehouse, dispatch, courier dashboard, order/invoice and reports | Product/variation and images created through UI; checkout courier options 200 with 18 live RajaOngkir offers; quote 200; order 201; proof upload 200; payment approval 200; fulfillment request/receive 200; courier assignment/pickup/delivery 200; invoice PDF 200; transaction report 200 | Test order 10 total Rp58,500, paid and delivered; item qty/fulfilled 1; shipment 7 delivered; variation stock movements preserve Transit→Shipping; no order-10 commissions because its fee schedule is zero | Courier-role read of order 10 was denied 403 as expected; broader negative matrices remain open | Finance payment approval, coordinator dispatch and courier actions exercised by their own roles; full role/IDOR matrix remains open | Focused inventory regression and build below; workflow itself also exposed the nullable-description and exclusive stock-target defects | Sanitized real-browser/API evidence, test DB readback; no payment gateway or external shipment was called | PARTIAL |
| Returns / Warehouse operations / Refunds | Consumer return request → Admin approval/schedule → Coordinator courier assignment → courier pickup/received → Gudang inspection → Admin disposition → Finance refund simulation | Konsumen, Admin, Koordinator Kurir, Kurir, Gudang, Keuangan | Real Chromium on customer order detail, `/admin/returns`, `/dashboard/dispatch` → Penugasan Retur, courier Retur tab and Warehouse Returns | Return request 201; pickup schedule 200; assignment 200; pickup 200; received confirmation 200; inspection 200; first disposition attempt 500; after fix disposition 200; idempotent disposition replay 200; internal refund marker 200 | Return item 2 ends approved/processed, inspected `good`, disposition `restocked`; variation Transit bucket qty 1; exactly one `return_restock` movement; refund recorded only in the test refund ledger. No bank/payment provider was called and no money moved | Finalization duplicate replay returned 200 without another stock movement; failed pre-fix transaction rolled back its attempted insert | Each role used its own synthetic account; Admin/Coordinator assignment path and courier ownership enforced by active workflow | `go test ./internal/api -run "TestReturnStockTargetUsesExclusiveVariationTarget|TestReturnStockTargetUsesProductWhenNoVariation" -count=1`; `go vet ./internal/api`; real Chromium retest and DB ledger assertion | Failure root cause and safe retry below; sanitized HTTP statuses and aggregate stock/movement counts only | PARTIAL |

### Defects reproduced and remediated

| ID | Root cause | Fix | Verification |
|---|---|---|---|
| D-10 | `serializeProduct` scanned nullable `products.description` and `short_description` into Go strings. A real warehouse detail GET failed on a product with SQL `NULL`. | Scan as `sql.NullString` and return JSON `null` for SQL NULL. | Isolated MySQL regression inserts a synthetic nullable-description product, serializes it, asserts both JSON null fields, and cleans up the exact row. Included in the focused inventory test command below. |
| D-11 | Fulfillment receipt wrote both a parent `product_id` and a `product_variation_id` to `stock_movements`; the database's exclusive target constraint rejected variation receipt. | Normalize movement target to the canonical product-or-variation `Target`, matching warehouse stock/reservation invariants. | Product and variation argument-target tests pass; real fulfillment receipt for order 10 completed and DB movement rows reference only variation 5. |
| D-12 | Return restock queried `warehouse_stocks` using both the order-item parent product and variation IDs. It missed the existing variation bucket, then attempted a duplicate insert and got MySQL 1062. | Normalize return stock lookup to the exclusive variation target while retaining parent/variation snapshots on the order item. | API package regression tests pass; rebuilt testing API returned finalization 200, replay 200, and DB shows one restock movement and Transit quantity 1. Both Agent and Sub restock lookups use the normalized target. |

Scoped code verification:

- `go test ./internal/inventory -run "TestProposalSettlementMutationArgumentsMatchProductAndVariationQueries|TestStockMovementTargetUsesExclusiveProductOrVariationID|TestSerializeProductPreservesNullDescriptions" -count=1` — PASS against `primeclassy_testing`.
- `go vet ./internal/inventory` — PASS.
- `go test ./internal/api -run "TestReturnStockTargetUsesExclusiveVariationTarget|TestReturnStockTargetUsesProductWhenNoVariation" -count=1` — PASS.
- `go vet ./internal/api` — PASS.
- `docker build -f docker/Dockerfile.go -t primeclassy-imp011-test-api:20261123-returnfix .` — PASS. The isolated API is running healthy from this image with its test-only lock/storage mounts restored. The Vue build was already the fresh build used for the browser workflow; no frontend source changed in this unit.
- Source commit: `7f9af5b7dfda5a9704927c43a11e7591d8a92fc8` (`fix IMP-011 variant return restocking`). No production deployment occurred.

The test-only refund endpoint records a simulated/manual refund ledger event. It did not initiate a real transfer or payment-provider call. The internal refund marker was completed before the retry of warehouse disposition; final readback shows both the refund marker and stock disposition recorded. No external payment moved.

### Consent OTP and SMTP test data follow-up

`backend/smtp.text` is an untracked local test-data file and is intentionally excluded from Git and all logs. Its values were not printed as credentials, copied to an environment dump, or sent to an SMTP server in this continuation. Source inspection found that the Go consent `IssueOtp` path creates a challenge/hash and returns a generic “sent” response but does not enqueue `email_messages`, invoke the notification worker, or send through SMTP. The code hash is intentionally not returned by the API. Consequently, the file alone cannot produce an OTP email, and successful OTP delivery/verification is still **BLOCKED** pending a real Go delivery path and end-to-end test to the explicitly designated test recipient. No customer email was sent. This replaces the earlier assumption that an OTP would reach a verified email; evidence from active Go source takes precedence.

**Current acceptance status remains:** 45 areas; FULL PASS 0, PARTIAL 43, FAIL 0, BLOCKED 2, NOT RUN 0. The blockers are Consent OTP delivery/verification and Google Sheets' missing authorized testing destination/credential. These new integrated workflows improve evidence for Catalog, Checkout, Orders, Payment, Warehouse, Courier, Invoice, Reporting and Returns but do not make any area FULL PASS. The total count of all sub-workflows remains unfinalized; IMP-011 is NOT PASS / NOT CLOSED. Local test API is running the new test image; no production deployment occurred.

### SMTP configuration and OTP delivery continuation (2026-11-23)

Owner authorized use of the designated test SMTP settings and recipient from the local `backend/smtp.text`. The file remains untracked and excluded from Git. Credentials were entered through the Super Admin SMTP settings UI in the isolated browser/API environment; they were not emitted to terminal output, browser logs, screenshots, or this report. The settings endpoint accepted the configuration after a code fix and persists the password encrypted. The live SMTP connection/authentication test returned HTTP 200. This is a live SMTP relay test, not a mock.

The first settings save returned 422 because the handler parsed the port as an integer but the “all fields present” check accepted only strings. `smtpConfigValue` now consistently handles string/integer setting representations. A focused regression passed. Browser configuration save returned 200 and the test-connection action returned 200.

The Go email-verification path previously created a challenge without delivering it. The active Go path now sends the verification message through the configured SMTP transport, keeps OTP/hash out of the public response, and invalidates the challenge when delivery fails. A scoped regression confirms public response fields do not contain a code or email. This is defect D-15 (SMTP integer-port validation) and D-16 (missing actual SMTP OTP delivery).

A synthetic Consumer was registered in `primeclassy_testing` with the one explicitly designated test recipient. In real Chromium the user requested email verification; the API returned HTTP 201 with only non-secret challenge metadata, the UI showed the generic sent state, and test-database readback confirmed the active challenge stores a non-placeholder hash. The SMTP server accepted/authenticated the message. The code was not returned by the API, and inbox access is unavailable in this environment. Therefore **email delivery is evidenced but inbox receipt and code verification are BLOCKED**; the Consumer remains unverified and Consent OTP lifecycle remains BLOCKED. Do not claim OTP verification or consent capture PASS until the recipient supplies the received code through the browser flow. No further OTP was sent.

Verification: `go test ./internal/api -run "TestSMTPConfigValueReadsIntegerPortBeforeAndAfterSave|TestPublicOTPChallengeContainsOnlyNonSecretFields" -count=1` PASS; `go vet ./internal/api ./internal/auth ./internal/consent` PASS; `docker build -f docker/Dockerfile.go -t primeclassy-imp011-test-api:20261123-otp .` PASS. The isolated test API is healthy on this image; production was not accessed or deployed. Source commit: `482ce2e67ffa035d5f52131b7df9fe12f787bb6b` (`fix email OTP delivery via configured SMTP`).

**Current matrix remains:** 45 areas; FULL PASS 0, PARTIAL 43, FAIL 0, BLOCKED 2, NOT RUN 0. Consent OTP verification and Google Sheets live integration remain blocked. SMTP transport setup and a live verification-message send improve evidence but do not satisfy full area acceptance. IMP-011 remains NOT PASS / NOT CLOSED.

### CMS public articles acceptance (2026-11-23)

Completed the public CMS articles area against the isolated Go API and `primeclassy_testing`. A read-only database query showed one published article, two translations, and no draft rows. The public API returned that published row with pagination metadata (200); unsupported `type` returned 422; an unknown slug returned 404. An earlier real-browser CMS-admin cycle created a draft and confirmed its public detail route returned 404 before the exact test row was deleted (evidence row above). Anonymous access to the public list/detail is intentional; the CMS admin list remains protected (anonymous 401, separately verified).

Real Chromium verified public list and detail at desktop (1440px) and mobile (390px). The list/detail content rendered, their cover image loaded, document width did not overflow, and no browser request or page errors were recorded. The first pass used the test proxy origin `localhost:8094`, while the API's configured `APP_URL` emitted canonical absolute storage URLs; that produced a cross-origin error because the canonical host pointed outside the test proxy. The browser harness now routes only those canonical asset requests back through the isolated test proxy. No request was sent to or data read from the primary-local app during the final browser run.

The referenced cover file was missing from the disposable test media mount, so a synthetic JPEG fixture was supplied at the existing test article path. The isolated API served it as `image/jpeg` (200); this changed no database row or repository source and is not a production asset.

Evidence: Playwright/Chromium public list/detail at desktop/mobile, image decode true in both, zero overflow/errors; API list 200, invalid type 422, unknown slug 404, prior unpublished-draft detail 404; read-only DB counts above; test asset request 200 `image/jpeg`. No source code changed and no scoped source test/build was needed for this data-fixture/browser verification.

**Updated matrix:** 45 areas; FULL PASS 1 (CMS articles), PARTIAL 42, FAIL 0, BLOCKED 2, NOT RUN 0. The remaining PARTIAL areas are not promoted by representative-path evidence. Consent OTP verification and Google Sheets live integration remain blocked. IMP-011 remains NOT PASS / NOT CLOSED.

### CMS static pages acceptance (2026-11-23)

Completed the static-page lifecycle in the isolated browser/API and `primeclassy_testing`. Super Admin created a synthetic draft (201); the admin table showed it as draft and its public route returned 404. Reusing an existing slug returned 422. The page was edited with Indonesian and English translations and published (200); anonymous public page requests returned 200, exposed both translations, and rendered the correct English title under `?lang=en` on desktop and Indonesian title on mobile. Both views had no horizontal overflow or browser/page errors. Unpublishing returned 200 and made the public route return 404; the Admin UI delete returned 200.

Access/error checks: anonymous CMS admin list 401; authenticated Consumer CMS admin list 403; missing public slug 404; invalid admin status filter 422. Direct read-only DB checks after cleanup showed zero rows for the exact synthetic page slug and its translations. The broader site Language administration/fallback matrix remains in its separate PARTIAL area; this pass covers page translation storage and display.

Evidence: real Chromium Admin UI draft/create/edit/publish/unpublish/delete; anonymous desktop/mobile published-page rendering in English/Indonesian; API statuses above; DB cleanup counts zero. The first probe used the plural `/pages/{slug}` path, which is not the public route; it was corrected to the canonical singular `/page/{slug}` and the full lifecycle was rerun successfully. No source code changed and no financial, inventory, external-provider, primary-local, or production data was touched.

**Updated matrix:** 45 areas; FULL PASS 2 (CMS articles, CMS pages), PARTIAL 41, FAIL 0, BLOCKED 2, NOT RUN 0. IMP-011 remains NOT PASS / NOT CLOSED.

### Public Agent directory acceptance (2026-11-23)

Completed the public Agent directory route in anonymous real Chromium at desktop (1440px), tablet (820px), and mobile (390px). Each viewport rendered two cards, two map links, and the “Gunakan Kode Ini” action navigated to registration with a referral query. No horizontal overflow or browser request/page errors occurred. The directory API returned HTTP 200 with two entries for both anonymous and authenticated Consumer sessions; the response key allowlist was exactly address, latitude, longitude, name, phone, referral_code, with no email, user ID, or status fields. A direct read-only query found two active Agent profiles, matching the response. This public route accepts no query inputs; unused search filters and malformed query cases therefore do not apply. The admin agent-management endpoints are outside this single-route directory area and remain part of the separate User management PARTIAL area.

The first probe logged a missing homepage product-image request before navigating to the directory. The exact referenced image did not exist in the disposable test media mount. A synthetic JPEG was supplied at that existing test path; the isolated API served it as `image/jpeg` (200). The final browser rerun routed canonical assets back to the test proxy, so it remained isolated from the primary-local app. No database or source changes were made for this fixture.

Evidence: Playwright/Chromium directory UI at 3 breakpoints; anonymous/authenticated API 200 and key contract; referral navigation; two API entries versus two active-profile rows; no UI errors/overflow. No source change or scoped source test was applicable.

**Updated matrix:** 45 areas; FULL PASS 3 (CMS articles, CMS pages, Agent directory), PARTIAL 40, FAIL 0, BLOCKED 2, NOT RUN 0. IMP-011 remains NOT PASS / NOT CLOSED.

### Catalog categories acceptance (2026-11-23)

Completed the four active category routes using `primeclassy_testing`. Existing Super Admin UI evidence covers duplicate-name rejection, create, rename, and delete. This continuation verified both Admin and Agen create-only API behavior: each create returned 201; supplied slug/active/sort controls were ignored (slug generated by server, active true, sort zero); their update and delete attempts returned 403. Super Admin updated/deleted each exact synthetic category successfully (200). Anonymous write returned 401; authenticated Consumer create returned 403. Duplicate slug and missing parent validation returned 422. Attempts to assign a category as its own parent or move the Kue root beneath its child returned 422; no tree mutation occurred.

Public browser/API validation: categories endpoint returned 200 with two active categories; “Kue” navigation showed four products at desktop and mobile, matching API count 4 and a direct DB recursive category-tree count of four active products. Unknown category filter returned 200 with an empty list. UI had no overflow, no browser errors, and both existing product images decoded after a synthetic JPEG was supplied for the missing test-only `products/kue-lumpur.jpg` path. Active category DB count returned to its baseline two after cleanup; no temporary `imp011-*` category rows remain. The two `category.create` activity-log rows emitted by these test operations were retained as immutable application audit evidence.

Evidence: real browser category list/filter desktop and mobile; prior Super Admin UI CRUD; authenticated Playwright API requests across Super Admin, Admin, Agen, Consumer, and anonymous contexts; category/product DB counts and post-cleanup verification. No source code changed; tests/build not applicable. Test media changes are only in the isolated `/private/tmp/imp011-media` mount.

**Updated matrix:** 45 areas; FULL PASS 4 (CMS articles, CMS pages, Agent directory, Catalog categories), PARTIAL 39, FAIL 0, BLOCKED 2, NOT RUN 0. IMP-011 remains NOT PASS / NOT CLOSED.


### Languages acceptance (2026-11-23)

Verified public and admin language workflows against `primeclassy_testing` using real Chromium. Public locale selection switched to English and Arabic; reload from a neutral URL retained each selection (`lang=en`, `dir=ltr`; `lang=ar`, `dir=rtl`). Public `/languages` returned HTTP 200 and listed only active languages. A CMS page with only its default Indonesian translation returned the same title for `?lang=en`, confirming default-language fallback.

Super Admin language management created synthetic code `zz` (201), rejected duplicate/malformed requests (422), updated it (200), and exercised activation/default transitions. Setting active `zz` as default returned 200; deactivating the default returned 422. Default was restored to `id` (200); deactivating `id` and setting inactive `zz` as default returned 422. Public list included active `zz` and excluded it after deactivation. Anonymous admin-list access returned 401; Admin and Consumer returned 403; their public-list requests returned 200.

The temporary `zz` row was removed with a guarded test-DB delete requiring it to be inactive, nondefault, and unused by page/article translations. DB verification shows only baseline `id` and `en` rows remain, with `id` still active/default. No source changed; source tests/build were not applicable.

**Updated matrix:** 45 areas; FULL PASS 5 (CMS articles, CMS pages, Agent directory, Catalog categories, Languages), PARTIAL 38, FAIL 0, BLOCKED 2, NOT RUN 0. IMP-011 remains NOT PASS / NOT CLOSED.
