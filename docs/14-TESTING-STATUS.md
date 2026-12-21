# 14 — Testing Status

## Current Owner authorization — 2026-12-18

For the current checkout completion assignment, the Owner explicitly authorizes a full backend and frontend run,
including available unit, integration, regression, database, RBAC/security, inventory, payment, commission,
checkout, Maps, build, type-check and static-analysis checks. This specific authorization supersedes the prior
general decision that Full Test is not a release requirement. Run all database tests only against
`primeclassy_testing`; do not run destructive tests against DEV or production. Browser E2E must use a test
account and isolated test data. Record unavailable browser tooling as skipped with its concrete reason.

## Checkout completion verification — 2026-12-18

- Backend full suite: `bash tools/parity/run_go_tests.sh --no-seed` — PASS (all packages, exit 0; isolated
  `primeclassy_testing`).
- Frontend: `npm run test -- --maxWorkers=2` — PASS (66 files, 502 tests); `npm run type-check` — PASS;
  `npm run build-only` — PASS; `npm run nuxt:typecheck` — PASS; `npm run nuxt:build` — PASS; `npx oxlint .`
  — PASS (0 warnings/errors); `npx eslint . --no-cache` — PASS (0 errors, one existing unused-disable warning
  in `src-pwa/sw.js:19`). Vite reports the existing large MapLibre chunk warning.
- E2E fixtures: checkout smoke 56/56, i18n SSR 37/37, proxy routing 42/42 — PASS against isolated mock API.
- DEV: rebuilt API, SPA and Nuxt using Docker Compose; API `/up` and storefront `/checkout` returned HTTP 200;
  the SPA image contains the checkout and checkout-settings bundles; admin settings endpoint returns HTTP 401
  without authentication. No test users or customer/order data were created in DEV.
- Actual authenticated Safari role verification remains unavailable: SafariDriver session creation timed out,
  and no valid DEV test account is present. At this initial verification checkpoint production had not changed;
  the later checkout-region deployment is documented below and used no production customer/order data.

## Checkout address autocomplete follow-up — 2026-12-18

- Added debounced Photon address suggestions; selection updates coordinates and the existing MapLibre pin.
  Search queries include manually selected administrative region names, and manual region selection biases the
  map via Photon results. Search uses a 10-minute bounded in-memory cache, one-request-per-second provider
  pacing, and a browser-facing rate limit. Nominatim remains limited to reverse-geocoding.
- Restored registration of the existing reverse-geocode endpoint, which the frontend already called but the
  Go router did not expose.
- `bash tools/parity/run_go_tests.sh --no-seed` — PASS (all Go packages, `primeclassy_testing`); `go vet` PASS.
- Frontend full run — PASS: 67 files / 503 tests; `npm run type-check`, Vite/PWA build, Nuxt typecheck/build,
  Oxlint all PASS. ESLint has 0 errors and one existing unused-disable warning at `src-pwa/sw.js:19`.
  Checkout/map focused run — PASS: 3 files / 6 tests, type-check and Vite/PWA build PASS.
- Rebuilt DEV API and SPA. Direct API request inside the running API container returned HTTP 200 with five real
  Photon results for `Jalan Sudirman Jakarta`, each with valid coordinates. No test data was written to DEV.
- Actual Chromium browser test on DEV used browser-only auth/cart/checkout fixtures and did not submit an order.
  It loaded the checkout SPA, queried the real Photon-backed API, selected “Jalan Kendal Sudirman”, moved the
  MapLibre marker to `-6.2024081, 106.8234493`, and rendered OpenFreeMap Liberty tiles. The browser supplied a
  test GPS position; the reverse-geocode response did not match a master region and the UI kept region selectors
  available for manual correction. Console errors: 0; failed network requests: 0. Screenshot:
  `/tmp/primeclassy-checkout-autocomplete.png` (captured 2026-12-18; no credentials or persisted customer data).
- Browser/plugin discovery: no browser-driver plugin/tool is connected in this session. SafariDriver is installed,
  but its WebDriver session creation timed out; Chromium via the available Playwright container completed the
  browser verification. The browser session used route fixtures for identity/cart/checkout steps, so authenticated
  account, payment and saved-customer workflows were not browser-tested in this pass.
- At the end of this initial autocomplete verification production had not changed. The later combined checkout
  autocomplete/region deployment is documented below.

## Photon checkout autocomplete — browser evidence

- Screenshot evidence: `/tmp/primeclassy-checkout-autocomplete.png`. Browser network log from the run recorded
  successful Photon API and OpenFreeMap style, sprite, font and vector-tile responses (HTTP 200), with no blocked
  CSP/CORS requests or API-key errors. Browser console and failed-request lists were empty.
- Browser action sequence: open DEV checkout using in-memory route fixtures → enter `Jalan Sudirman Jakarta` →
  wait for debounced suggestions → select Photon result → verify selected address, coordinates and map marker →
  grant browser test geolocation → verify coordinates update and unmatched region remains manually editable.

## Checkout administrative-region auto-fill correction — 2026-12-18

- Root cause: Nominatim can omit `state`/province for an address inside a major city (the checked Jakarta reverse
  response returned village/suburb `Menteng`, city `Jakarta Pusat`, and postcode `10310`). The old matcher required
  province and exact regency text, so it returned `matched:false` and left all four selects manual. The UI fallback
  worked as designed; the canonical lookup was too strict for provider label variants.
- Backend now permits missing provider province, resolves province from the canonical master only when the
  village/district/regency chain is unique, and matches standard `Kota`/`Kabupaten` name prefixes. Ambiguous chains
  still return no match, leaving the selects editable.
- `go test -v -p 1 ./internal/api -run "TestGeocodeLocateResolvesProvinceFromUniqueMasterChain|TestNominatimAddressLabelsAllowMissingProvince" -count=1`
  — PASS against `primeclassy_testing`. The integration regression sends a Nominatim-shaped reverse response with
  `city=Bandung` and no province, resolves the seeded master chain `Jawa Barat → Kota Bandung → Sukajadi →
  Sukawarna`, and checks the geocode endpoint's response.
- Final `bash tools/parity/run_go_tests.sh --no-seed` — PASS: `go vet ./...` and all Go packages passed against
  `primeclassy_testing`.
- Actual Chromium UI verification on DEV: address selection set all four select values to `32, 3273, 327301,
  32730101`; labels were Jawa Barat, Kota Bandung, Sukajadi and Sukawarna. Coordinates became `-6.8821306,
  107.5792614`; one marker rendered; OpenFreeMap Liberty style, planet, sprite and font requests returned 200;
  console errors and failed requests were zero. Search/reverse API replies in this isolated UI run were browser
  fixtures, not saved application data. Screenshot: `/tmp/primeclassy-region-autocomplete.png`. Separately, the
  DEV API's real Photon-backed search returned five results for `Jalan Sudirman Jakarta` with coordinates.
- DEV API was rebuilt and is healthy. No customer/order data was created.
- Production deployment completed after a fresh database backup and isolated restore. Backup:
  `/opt/primeclassy-go/backups/PRIMECLASSY-CHECKOUT-REGION-AUTOFILL-001/production-20261217T220041Z.sql.gz`,
  SHA-256 `3e73f209f6ad4931b9811ed2df6a21e240ff0476aae14add11704bdf99190a94`; gzip integrity and restore passed
  (131 tables; roles/orders/shipments/commissions/returns `12/1003/1004/3607/0`). Temporary restore container was
  removed. Rollback compose copy:
  `/opt/primeclassy-go/private/compose.yaml.pre-checkout-autocomplete-20261217T220406Z.bak`.
- Production API/worker image `primeclassy-go-api:checkout-region-20261218`, digest
  `sha256:89b5783a19b5d63d65aaa942b0b18e882c074968f5adadd3926cc21381f816d5`; SPA image
  `primeclassy-go-spa:checkout-autocomplete-20261218`, digest
  `sha256:f53fdd012973c993b0ac3d4701d73ef4973fcefa1e69c63b2789f62f2bc3c930`. API health is `ok`, API/worker/SPA
  restart counts are zero. Production `/`, `/checkout`, `/up`, `/api/v1/settings` and real Photon-backed
  `/api/v1/checkout/address-search` returned 200; unauthenticated `/api/v1/auth/me` returned the expected 401.
  Post-deploy roles/users/orders/shipments/commissions/returns remained `12/269/1003/1004/3607/0`; recent API
  error/panic/fatal count was zero.
- Production Chromium browser: actual Photon suggestion and OpenFreeMap Liberty style/planet/sprites/fonts loaded
  with HTTP 200; all four canonical region selectors showed Jawa Barat → Kota Bandung → Sukajadi → Sukawarna,
  with coordinates `-6.8821306, 107.5792614` and one map marker. Console errors and failed requests were zero.
  The browser used temporary checkout/cart and reverse-geocode fixtures; it did not save an order or customer. The
  authenticated production reverse-geocode endpoint itself was not called in that browser session; its exact
  missing-province behavior is covered by the isolated test-database integration test above. Screenshot:
  `/tmp/primeclassy-production-region-autocomplete.png`.
- Read-only production master lookup using the actual reverse labels `village=Menteng`, `district=Menteng`,
  `regency=Jakarta Pusat`, and no province returned exactly one canonical chain:
  Daerah Khusus Ibukota Jakarta → Kota Jakarta Pusat → Menteng → Menteng. This confirms the repaired matcher finds
  a unique production master result for the real previously failing city case without changing production data.

Test commands and verified evidence for the Go-only backend and Vue/Nuxt frontend. Run tests only against isolated `*_test` / `*_testing` databases. Production and the imported `primeclassy_go_local` snapshot are not test targets.

## Backend Go

From the repository root:

```sh
bash tools/parity/run_go_tests.sh
```

The runner verifies the database name is `primeclassy_testing`, applies only additive Go-owned migrations, loads synthetic fixtures, then runs `go vet ./...` and `go test -p 1 ./... -count=1` in the Go container. The full Go suite is serialized because the integration tests share the isolated test database. Never run two runners on that database at once.

A plain build is also performed by the API Dockerfile:

```sh
docker compose build api
```

## Frontend Vue and Nuxt

From `frontend/` with the lockfile dependencies installed:

```sh
npm run test -- --maxWorkers=2
npm run type-check
npm run build-only
npm run nuxt:typecheck
npm run nuxt:build
npx oxlint .
npx eslint . --no-cache
```

The bounded worker count avoids process-start timeouts in constrained local environments. SSR smoke and multilingual/i18n integration scripts use the mock API in `frontend/nuxt-storefront/tests/e2e/`; browser E2E requires Playwright/Chromium and must not be reported as passing unless actually run.

## Finalization verification — 2026-11-22

- `bash tools/parity/run_go_tests.sh` — PASS on rerun: Go vet and all packages passed against `primeclassy_testing`. One earlier run showed a transient duplicate WhatsApp queue row in an integration test; the focused test and complete rerun both passed. No production or imported-local database was used.
- `docker compose up --build --force-recreate -d api spa nuxt` — final Go API, SPA and Nuxt images built and services recreated.
- Frontend Vitest — 56 files, 435 tests passed (`--maxWorkers=2`).
- Vue type-check, Vite/PWA build, Nuxt type-check, Nuxt production build and Oxlint — PASS.
- ESLint — 0 errors, 1 pre-existing unused `eslint-disable` warning at `src-pwa/sw.js:19`.
- Nuxt SSR smoke — 56/56 PASS against the mock API.
- Nuxt SSR/i18n integration — 37/37 PASS against the mock API when the test origin matched the server origin.
- Proxy routing and rollback drill — 42/42 PASS against the mock Go API.
- HTTP smoke on the local Go domain — `/`, `/products`, `/api/v1/install/status`, `/up`: 200; unauthenticated `/api/v1/auth/me`: 401.
- Canonical parity generator — 375 routes, 375 GO, 0 PARTIAL, 0 Laravel-only; REM-11's 19 Historical POS routes remain excluded.
- The Laravel comparison harnesses were retired after their differential evidence was recorded. The matrix is a snapshot of that pre-removal evidence; no live Laravel differential was run after runtime removal.
- Database test isolation — Go tests ran only on `primeclassy_testing`. The imported `primeclassy_go_local` dump fingerprint changed from `68c82b2fa12bf250a551d94b222f5ee57dc21dd391343b3476c6ab54c07709e2` to `9190e45c16dde01f64ec84cbca79ada096460675977aef184b5c3136dacfacca` during local Go runtime verification. A row-level dump comparison found no removed rows: 11 activity-log rows, one Go migration record and five Go session rows were added; all 79 `catalog_skus` rows matched. The current fingerprint is saved outside the repository under the finalization backup directory.
- Storage integrity — all 113 files matched the preserved storage manifest after cleanup.
- Browser E2E — not run; Playwright/Chromium was unavailable in the earlier checkpoint.

## KKS focused verification — 2026-12-17

- `go test -p 1 ./internal/users ./internal/inventory ./internal/orders ./internal/dispatch ./internal/crm ./internal/api -count=1` — PASS against `primeclassy_testing` (session-cookie settings supplied for API tests). The new `TestThreeSourceInventoryReservationAndDispatchIsolation` verifies Agent Transit 1000, KKS Sub 100 and SKS Sub 50; reservations 15/10/5; KKS/SKS dispatch consumption to 90/45; replay refusal without a second stock deduction; Agent/KKS/SKS cancellation reservation release; and fixture cleanup restoring the seeded Agent reserved quantity to 3.
- `go vet ./internal/users ./internal/inventory ./internal/orders ./internal/dispatch ./internal/crm ./internal/api` — PASS.
- The tracked Coordinator reassignment integration test now keeps its test DB open through fixture cleanup and asserts its synthetic order is removed. `go test ./internal/dispatch -run TestCoordinatorCanReassignPendingShipmentBeforeDispatch -count=1` — PASS; post-run check found zero matching synthetic orders/shipments/couriers.
- `TestKorsalToKKSConversionPreservesIdentityAndProvisionsEmptySub` and `TestSubRequestApprovesAndExecutesPerItemQuantity` — PASS on `primeclassy_testing`; the conversion test creates a synthetic Agen/Korsal pair and removes it after verification.
- `TestKKSReturnReviewInspectionAndRestockAreScopedAndIdempotent` and CRM KKS ownership integration coverage — PASS as part of the scoped package run. Return inspection/restock/replay is independently covered; it was not composed into the same 1000/100/50 fixture, and no external cash transfer was made.
- Safari 27.2 WebDriver — authenticated as the synthetic seeded Agen against a temporary SPA/API stack using `primeclassy_testing`; converted a same-branch synthetic Korsal, accepted the confirmation, and verified the success message and refreshed KKS role. Test account, Sub Location, courier, test audit rows, and sessions were removed. The temporary API/SPA containers were removed.
- `UserManagementView.kksConversion.spec.ts` — 2/2 Vitest tests PASS in the isolated Node runner: same-branch Agen conversion action/reload and hidden action for a non-Agen actor.
- `git diff --check` — PASS. No full backend or frontend suite was run.

## KKS Maps verification — 2026-12-17

- Laravel source inspection (read-only, `/opt/primeccookies`): the backend reverse-geocoder defaults to Nominatim via `GEOCODE_PROVIDER` / `GEOCODE_BASE_URL`; no Google Maps configuration variable exists in the Laravel `.env`. Older compiled frontend assets contain a public Google Maps JS key, but the active Laravel source does not provide a current Maps runtime configuration. No Laravel files/configuration/data/containers were changed.
- Go/Vite source: address checkout uses Google Maps JavaScript API and `PlaceAutocompleteElement` (Places API (New)); coordinate-based reverse-geocoding is the existing Go Nominatim endpoint. Browser geolocation remains a separate secure-context permission flow. `VITE_GOOGLE_MAPS_API_KEY` and `VITE_GOOGLE_MAPS_MAP_ID` are build-time values; the SPA Dockerfile packages `frontend/dist` and does not inject runtime env. Production requires a real Map ID; the demo ID is restricted to development.
- Focused frontend verification: `npm run type-check` — PASS; focused Maps Vitest, 3 files / 5 tests — PASS; `npm run build-only` with dummy verification-only API key and Map ID — PASS. The generated temporary bundle contained the Maps JS loader, injected key placeholder, and Map ID placeholder (1 bundle each); no production key was used in this build. Existing large-chunk advisory remains.
- Safari 27.2 on `https://primeccookies.com/dashboard/checkout`: a temporary browser-only Maps probe loaded the production reference key without a `RefererNotAllowedMapError`; Google Maps JS and tile/image requests were made, but the map displayed Google's error overlay/watermark and console reported `BillingNotEnabledMapError`. Places autocomplete returned “The caller does not have permission.” This is an external Google Cloud billing/API authorization failure, not a CORS/CSP failure. No CSP or Permissions-Policy header was present on the route; browser resource entries show no CSP/CORS block. Google Cloud Console was not available, so the exact API/referrer restriction list could not be read.
- Screenshot: `/tmp/primeclassy-production-maps-probe.png` (mode 0600; no API key or customer data). The probe used a temporary DOM overlay on the live origin only; it did not create an order, customer, address, or persistent production data. It verified Google SDK behavior, not the authenticated application checkout component.
- The currently running production Go SPA image has no Maps SDK URL or Google key in its static assets. The local checked-in Vite source now handles build-time injection and disables production Maps when a real Map ID is absent. Production cannot be claimed functional until the Google project has billing enabled, Maps JavaScript API and Places API (New) authorized, and a production Map ID configured. These are Google Cloud changes outside this repository. Full Test was not run.

## Google Maps replacement — implementation-time verification before deployment — 2026-12-17

- Owner explicitly requested the NKA-DMS map pattern. PrimeClassy Go now bundles MapLibre GL JS 6.20.0 and uses the same OpenFreeMap `bright` / `dark` style endpoints. Google Maps SDK/key/Map ID code and tracked Google links were removed. No backend, database, Laravel production, or customer/order data was changed.
- Checkout retains location selection by map click and draggable marker, existing browser GPS, existing backend Nominatim reverse-geocoding/region matching, and saved latitude/longitude behavior. Pickup and permitted order-delivery views use the shared read-only MapLibre component. Store links now open OpenStreetMap coordinates. KKS sees the existing order map only under the same `orders.manage.shipment` capability and shipping-provider conditions.
- Address autocomplete formerly provided by Google Places is not part of NKA-DMS's map flow and is not included in this provider replacement. Checkout still accepts the typed street address and retains GPS, map selection, and manual region selection. No direct browser autocomplete requests were added to the public Nominatim service.
- `npm run type-check` — PASS. Focused Vitest — 4 files / 40 tests PASS (checkout picker, MapLibre map interactions, order-detail map visibility, checkout stock-source regression). `npm run build-only` — PASS; Vite reported the MapLibre route chunk at about 1.1 MB and the existing >500 KB advisory.
- Safari 27.2 against the existing DEV SPA origin loaded the OpenFreeMap style, Jakarta vector map, sprites, and Noto Sans `.pbf` glyph resources. Browser map reported `load`; no JavaScript/MapLibre errors were recorded. Screenshot: `/tmp/primeclassy-maplibre-dev.png`. The check used a temporary generic-coordinate browser probe in the local SPA container; the probe and copied test assets were removed afterward. Component interactions are covered by Vitest; no order or customer records were created.
- At that earlier implementation checkpoint, production was not mutated and the KKS release had not deployed. The later direct Owner order, integrated fixture, deployment and Safari production-origin verification are recorded in the following section. The Laravel reference app remains read-only. Full Test was not run.

## Owner KKS completion and deployment — 2026-12-17

- Added `TestThreeSourceInventoryReservationAndDispatchIsolation` in `internal/api`: on the isolated real MariaDB test DB it composes Agent Transit 1000 / KKS Sub 100 / SKS Sub 50, reserves 15/10/5, dispatches KKS and SKS against their own Sub locations, rejects replay, releases cancellation reservations, and continues the same KKS shipment/order through return review, synthetic refund payout-ledger completion, Warehouse inspection, KKS Sub restock and replay. Final KKS physical quantity is 91 (100 − 10 dispatched + 1 returned), one return movement exists, and cleanup removes the fixture and restores the seeded Agent commitment. No real cash transfer is simulated.
- After the final fixture change: `GO_ENV_FILE=/src/.env APP_ENV=testing DB_DATABASE=primeclassy_testing go test -p 1 ./internal/api -run TestThreeSourceInventoryReservationAndDispatchIsolation -count=1` — PASS. The combined scoped `go vet` and Go test run for `internal/users`, `internal/inventory`, `internal/orders`, `internal/dispatch`, `internal/crm`, and `internal/api` also passed; Full Test was not run.
- In a Node 24 container with the checked-in lockfile: `npm ci`, `npm run type-check`, five focused KKS/Maps/checkout/order specs — 42/42 PASS, and `npm run build-only` — PASS. Vite retains its >500 KB advisory for the 1.09 MB MapLibre route chunk.
- DEV existing stack was rebuilt/recreated for API, worker and SPA. `/`, `/up`, `/healthz`, checkout shell and the MapLibre JS asset returned 200; API and worker are running. DEV has 12 roles, KKS role present, no KKS account created, and Go migration `004_korsal_kurir_sub_role.sql` recorded.
- Production backup `/opt/primeclassy-go/backups/PRIMECLASSY-KKS-FINAL/production-20261217T001617Z.sql.gz` — gzip integrity PASS, SHA-256 `5d971b3e0c5601dd01cc43c88795003e24db4345817be2701a10fc87e3a8323d`. Isolated restore contained 131 tables; roles/users/orders/shipments/commissions/returns were `12/269/841/841/2969/0`; KKS role id 12 with 0 assigned users; migrations 001–004 present. The temporary restore schema was removed and its absence verified.
- Production API/worker image digest `sha256:418b64fe40dbd38c50988d2c4eeac8bcc5762e75d3bf8ed39f18dfe479039a13`; SPA digest `sha256:19f140c2e4e68ebf81ffcf5b32908de30c9150a2cd3b771b3b6a717ada96ee5a`. Rollback compose copy is `/opt/primeclassy-go/private/compose.yaml.pre-kks-final-20261217T001951Z.bak`. Prior `kks-001` images remain present. API, worker and SPA were recreated without changing Nuxt, database volume, storage, gateway or Laravel.
- Post-deploy live counts remained `12/269/841/841/2969/0` for roles/users/orders/shipments/commissions/returns. KKS role id 12 remains available with 0 assigned users; no account was automatically converted. Migrations 001–004 remain recorded. Production `/`, `/up`, `/api/v1/settings`, `/dashboard/checkout` returned 200; unauthenticated `/api/v1/auth/me` returned 401. API health is `status=ok`; API/worker/SPA restart counts are zero and their recent error/panic count is zero.
- Safari 27.2 browser verification on `https://primeccookies.com`: MapLibre 6.20.0 rendered a canvas to `idle`; OpenFreeMap bright style, TileJSON and a vector `.pbf` request returned 200 (182,854 bytes); the production SPA's MapLibre worker asset loaded; no MapLibre errors, console errors or CSP violations. Screenshot: `/tmp/primeclassy-production-maplibre.png`. The browser probe attached only temporary DOM and created no production record or transaction.
- The live Laravel app, database, config and containers were not changed. One Nuxt OOM log entry at `2026-12-16T23:25:38Z` predates this rollout; Nuxt remained up and returned 200 at the internal gateway, and was not changed. Full Test was not run.

## Full backend and frontend verification — 2026-12-17

- `bash tools/parity/run_go_tests.sh` — PASS: isolated fixture setup, `go vet ./...`, and serialized `go test -p 1 ./... -count=1`; all Go packages passed against `primeclassy_testing`. The fixture now includes the KKS role and a second synthetic Agen required by existing integration tests. The runner explicitly passes `GO_ENV_FILE=/src/.env` to tests that open MariaDB; no DEV or production DB was used.
- Frontend in Node 24 with the checked-in lockfile: `npm ci` and `npm rebuild esbuild` (npm's install-script approval warning); `npm run test -- --maxWorkers=2` — 65 files / 490 tests PASS; `npm run type-check` — PASS; `npm run build-only` — PASS; `npm run nuxt:typecheck` — PASS; `npm run nuxt:build` — PASS.
- `npx oxlint .` — PASS, 434 source files / 0 errors / 0 warnings. ESLint now ignores generated `src/**/*.vue.js` and `src/**/*.ts.js`, matching the existing `.gitignore`; `npx eslint . --no-cache` — 0 errors and one pre-existing unused-disable warning at `src-pwa/sw.js:19`.
- Built Nuxt SSR smoke script against its local mock API — PASS. `i18n-ssr.mjs` — 37/37 PASS, including language isolation, SEO/canonical/hreflang, pagination and store-locator privacy. `proxy-routing.mjs` — 42/42 PASS, including same-origin routing and Nuxt rollback to the SPA.
- Build advisories remain: Vite reports the MapLibre route chunk above 500 kB; Nuxt reports a removable dependency comment annotation. Neither caused a build failure. Browser Playwright E2E was not run; no Playwright/Chromium image or package is installed in this environment.

## Payment payoff and MapLibre picker — 2026-12-18

- Focused frontend Vitest: `OrderDetailView.spec.ts`, `OrderPaymentTools.spec.ts`, `MapLibreMapView.spec.ts`, and `AddressMapPicker.spec.ts` — 40/40 PASS. The new payoff tests cover Sales, Korsal and KKS submission with proof required, transfer amount plus proof submission, and disabled submit without proof.
- `npm run type-check` — PASS.
- `npm run build-only` — PASS; Vite reports the existing MapLibre route chunk above 500 kB.
- Manual transfer payoff for Sales/Korsal now takes the remaining amount and proof image together, creating the pending installment and submitting its proof for Keuangan review. A proof upload failure leaves the installment retryable and refreshes the order; the installment endpoint replays a matching pending request for the same actor and amount. KKS is recognized in the on-behalf UI and payer choice. Rejected transfer proofs can be submitted again by authorized actors. Server verification remains required before payment status changes.
- The interactive MapLibre picker now uses OpenFreeMap Liberty for the colorful street style, with red location pin, compass/zoom and browser geolocation control. Dark mode continues to use OpenFreeMap Dark. Provider documentation lists Liberty as a supported style: [OpenFreeMap Quick Start](https://openfreemap.org/quick_start/).
- No production source, config, database, or container was changed for this new request; production verification remains pending deployment authorization.

## Order cancellation retry and authorization — 2026-12-18

- Order cancellation now returns the existing cancelled order for an authorized retry, so a lost response does not become a false 422 or repeat stock, notification, or financial effects. The cancellation route includes Admin, matching the branch-scoped `OrderPolicy::cancel` implementation and `orders.cancel` capability. The UI hides cancellation for roles excluded from that route and trims/limits the required reason to 255 characters.
- `TestOrderServiceCancellationRetryReturnsExistingCancellation` — PASS on `primeclassy_testing`; confirms retry succeeds and preserves the original cancellation reason. `go test -p 1 ./internal/api ./internal/orders -count=1` — PASS; `go vet ./internal/api ./internal/orders` — PASS.
- `OrderDetailView.spec.ts` — 42/42 PASS, including cancellation visibility by role, trimmed reason submission, and blank-reason blocking.
- Frontend `npm run type-check` — PASS; `npm run build-only` — PASS. The existing >500 kB MapLibre chunk advisory remains. No production source, config, database, or container has been changed.

## KKS delivery and Excel courier reconciliation — 2026-12-17

- `go test -p 1 ./internal/dispatch -run TestCoordinatorCanReassignPendingShipmentBeforeDispatch -count=1` — PASS against `primeclassy_testing`. The integration now verifies KKS is listed and assigned, sees the assigned order, is rejected without delivery proof, then successfully delivers with a generated proof image; order/item become `terkirim`, shipment becomes `delivered`, and exactly one proof row is stored. Test fixture and media root are cleaned afterward.
- API routes `PATCH /api/v1/shipments/{shipment}/status` and `PATCH /api/v1/shipments/{shipment}/items/{orderItem}/status` admit `korsal-kurir-sub`; service authorization remains tied to the active assigned courier and same-branch ownership. KKS delivery requires photo proof.
- Production source `status-transaksi.xlsx` reconciliation changed 19 Sales roles to SKS and 6 Korsal roles to KKS; pending shipment courier assignments were reconciled where the Excel courier maps unambiguously to an existing profile or an explicitly provisioned external profile. The approved direct production SQL ran transactionally after a fresh backup. No order state, payment, or stock rows were altered. KKS Sub locations were created empty.
- Remaining source conflicts were left unchanged: one already-delivered shipment disagrees with the workbook; 8 invoice rows have multiple courier names; 8 shipment/profile matches remain ambiguous; 193 of 639 distinct workbook invoices with a courier are absent from current production. Some categories overlap. No identity or historical order mapping was guessed.
- Backup before broad reconciliation: `/opt/primeclassy-go/backups/PRIMECLASSY-STATUS-TRANSAKSI/production-pre-reconcile-20261217T063540Z.sql.gz`, SHA-256 `b5093c492c6ba3b8087eb69862e05632e7d2fcfabb718810fc68fa25aefc24f6`; gzip integrity and isolated restore passed (131 tables). Temporary restore schema was removed.
- Production deployment uses image `primeclassy-go-api:kks-delivery-20261217-r1`, digest `sha256:6003c421401b681436c154e9ac35aec05da70363caa6f5902c17b27d53e3e0a3`. Final checks: API healthy; worker runs `/app/worker`; restart counts zero; `/`, `/up`, `/api/v1/settings` return 200 and unauthenticated `/api/v1/auth/me` returns 401; recent API error/panic/fatal tail empty. The Laravel production app was not changed.
- This test-only strengthening does not change deployed runtime source; runtime support is in `b2dec1e` (`Allow KKS to deliver assigned shipments`), already pushed and deployed. No secrets, customer names, or workbook contents are recorded here.

## Integrated remediation — 2026-12-21

Authoritative record: [PRIMECLASSY-INTEGRATED-REMEDIATION-REPORT-20261221.md](PRIMECLASSY-INTEGRATED-REMEDIATION-REPORT-20261221.md) (section I). Summary of the evidence harness:

- `bash tools/parity/run_go_tests.sh --no-seed` — PASS (exit 0, 32 packages, `go vet` clean) at `20eeff0`; frontend `vue-tsc --build` 0 errors, vitest 68 files / 518 tests, `npm run build-only` OK; Nuxt `nuxt:typecheck` and `nuxt:build` OK.
- New real-database suites: `inventory/concurrency_acceptance_test.go` (variation, Sub Location, consume retry, consume-vs-release), `dispatch/admin_deliver_race_integration_test.go` (two Admins), `dispatch/admin_deliver_commission_integration_test.go` (both event orders), `orders/stock_source_policy_integration_test.go` (SKS/KKS Agent-or-own-Sub), `inventory/stockcards_legacy_test.go`, `api/payment_actions_integration_test.go`. Integration tests close their DB inside `t.Cleanup`, never with `defer`, so fixtures are removed.
- Browser acceptance (Playwright Chromium 1.55 in `mcr.microsoft.com/playwright`, `--network container:<nginx>` so `localhost` is a secure context for the service worker) runs against a TEMPORARY stack: current API image on `primeclassy_testing` + the DEV SPA container behind a throw-away nginx. The `@imp010.test` fixture users have a known test hash only for the duration of a session; restore `$2y$10$NC8qJYD6…` (see `tools/parity/seed_test_fixtures.sql`) before running Go tests, otherwise login tests fail.
- Note: `docker exec … sh -c '… dbname' -e "SQL"` does NOT pass `-e` to mariadb (it becomes `$0`); feed SQL on stdin.
