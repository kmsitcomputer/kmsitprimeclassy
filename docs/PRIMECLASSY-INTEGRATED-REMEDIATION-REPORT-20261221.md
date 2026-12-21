# PrimeClassy Go — Integrated Remediation Report (2026-12-21)

Status (actual): **implemented, pushed to `origin/main` (`20eeff0` + report), deployed to DEV and to production
(api/worker/spa; first deploy `e60f9ac`, second deploy `20eeff0`, both 2026-12-21).** Overall remediation: see section I
(final-completion work log, authoritative for status) — it supersedes the earlier acceptance notes in section F. Section G is
the production record (updated for the second deploy).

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

## G. Production (deployed 2026-12-21 ~11:59 WIB, Owner-authorized)
- Pushed `main` (no force) at `e60f9ac`. Schema unchanged (no migrations); Nuxt unchanged.
- Backup before deploy on the VPS: `/opt/primeclassy-go/backups/PRIMECLASSY-INTEGRATED-REMED-20261221T045611Z/`
  (db.sql.gz sha256 `83fd390e…`, storage.tgz `3dcc425c…`, previous compose/api.env, image ids, aggregates).
- Isolated restore into a network-less MariaDB: 131 tables, migrations 172 / orders 1107 / users 270 /
  payment_transactions 1260 / stock_movements 4520 / commissions 4570 — identical to production; verifier container removed.
- Images built from `e60f9ac` (amd64), transferred as `private/remed-images-e60f9ac.tar.gz` (sha256 `e3ad47b0…`, verified).
  api+worker `primeclassy-go-api:remed-e60f9ac`, spa `primeclassy-go-spa:remed-e60f9ac`; compose backup in `private/`.
- Production `.env`/uploads untouched; Pelias NOT enabled (Photon stays); Laravel `/opt/primeccookies` untouched.
- Post-deploy (read-only): api healthy, worker started, `/`, `/login`, `/up`, `/api/v1/products`, Nuxt `/products` = 200;
  new SPA bundle served; `POST /orders/{id}/admin-mark-delivered` unauthenticated = 401; no error logs;
  row counts unchanged. No test orders/payments were created in production.
- Rollback: restore `private/compose.yaml.pre-remed-*.bak` (previous images `commission-rule-c9d2827` /
  `orders-filters-a9e9642` are still on the VPS) and `docker compose up -d --no-deps api worker spa`. No DB rollback is
  needed (no schema change); if data ever needs restoring, reconcile first, never blind-restore.
- Not verified in production: authenticated role flows (no production test accounts were used by design).


## I. Final-completion work log (2026-12-21, continuation of the same remediation)

Legend: PASS / FAIL / SKIP / NOT RUN / BLOCKED. Test DB = `primeclassy_testing` only; browser runs used a TEMPORARY stack
(current API image + the DEV SPA container behind an nginx, torn down afterwards) with synthetic `@imp010.test` users whose
fixture password hashes were restored after each session.

### I.1 Defects found by this acceptance round and fixed (each with a regression test and its own commit)
| # | Defect | Fix | Commit |
|---|---|---|---|
| 1 | **KKS could not see the payment card or any proof-upload form** on order detail (`korsal-kurir-sub` missing from the frontend financial-role list although the API returned the data and `payment_actions` allowed upload). Also KKS lacked the Sales filter on the order list. | `OrderDetailView.vue` `seesFinancials`, `OrderHistoryView.vue` `showSalesFilter`; vitest regression (fails without the fix) | b966f44 |
| 2 | `payment_actions` hid the retry form after a rejected proof (rejection leaves the transaction/order `failed`, but the DTO only accepted `pending`) — a regression introduced by my own first `payment_actions` version. | open set = not paid/cancelled/refunded (same set as `latestSubmittableManualTransaction`); test case added | 74dcf2b |
| 3 | Warehouse **stock card** showed Transit 0 / Sellable 0 for a legacy-only product (catalog/checkout/stock list showed 22). | `applyLegacyProjection` uses the canonical `calculate` for targets with no warehouse row; warehouse-authoritative cards untouched; test `TestStockCardsAgreeWithCanonicalSellableForLegacyOnlyTargets` | 6e3bae4 |
| 4 | My own new integration tests closed the DB before `t.Cleanup` ran, leaving fixtures behind. | `t.Cleanup(db.Close)` | 1ae1b52, 70e47b8 |

### I.2 Results by work item
| Item | Status | Evidence |
|---|---|---|
| Baseline | PASS | `main` == `origin/main`; production API/worker/SPA on the deployed tags; Laravel untouched |
| Owner decision SKS/KKS Agent **or** own Sub | PASS | `TestStockSourcePolicyForSubOwners` (orders): SKS/KKS own Sub OK (location derived from ownership), Agent stock OK, default Agent; regular Sales and Sales under a KKS refused Sub (403); KKS on a subordinate Sales' customer 403; foreign `sub_location_id` 403; no Sub Location 422 (no silent fallback); `sub_location_id` with Agent source 422; garbage source 422. Commit 20eeff0 |
| Inventory lifecycle | PARTIAL | Existing real-DB tests: `TestThreeSourceInventoryReservationAndDispatchIsolation` (Agent 1000/KKS 100/SKS 50: reserve, dispatch-consume, replay refusal, cancel release, KKS return restock), subconsume/adjust/reserve suites, admin_deliver lifecycle. **NOT RUN as separate end-to-end scenarios:** quantity change/reschedule/Koordinator receipt per source, Factory-Plan-on lifecycle, historical-marker lifecycle, variation lifecycle through the full chain |
| Concurrency | PASS (scope below) | Real independent transactions released together, DB rows asserted: Agent product oversell (10+10 of 16 → 1) and exact capacity (8+8 → 2) [existing]; **new** `concurrency_acceptance_test.go`: variation 5+5 of 9 → 1 and 5+4 → 2; same Sub Location 6+6 of 10 → 1 (loser `InsufficientStockError`), 5+5 → 2, same item reserved twice → 1 row; 3 concurrent `ConsumeSubReservation` → debit once, 1 movement; consume vs release ×5 → exactly one outcome and stock matches; **new** two Admins `AdminMarkOrderDelivered` ×3 runs → one success, one Sub debit, one movement, one audit row. **NOT RUN:** checkout vs stock adjustment/opname, fulfilment vs cancel at order level, worker retry |
| Cross-surface stock consistency (browser) | PARTIAL / FINDING FIXED | Legacy product 3 across manage catalog / public catalog / stock list: 22 = 25−3 everywhere; warehouse card disagreed (defect 3, fixed + test). Stock adjust is refused 403 in warehouse-authoritative mode by design, so before/after mutation could not be driven through the browser. **NOT RUN:** Transit input approval flow, opname, Sub stock page, reports, dashboard cards before/after fulfilment/cancel/return |
| COD new vs historical | PASS | Pairs (new vs `historical_origin='ODL36'`) × scenarios (unpaid Diproses; partial with an open pending tx older than a settled one; paid Terkirim) × roles (admin, konsumen, agen): API fields `status/payment_status/paid/remaining/total/payment_summary/payment_actions/payment_method/payment_transaction` and the rendered payment card text identical (0 mismatches, `cmp.js`). Not covered: rejected/confirmed COD proof pairs, imported orders with real batches |
| Proof upload by role (browser, real file) | PASS (after defect 1/2 fixes) | Sales (CRM), Sales (account konsumen), SKS (CRM), Agen: transfer proof POST 200 and persisted as `pending` with the actor as submitter; Korsal COD proof POST 200; KKS: form absent before fix, present and uploading after fix (row `pending`, submitter KKS). Server verdict flips to `can_submit_proof=false` afterwards. Reject → retry works (SKS, 200). Negatives: paid/cancelled order → no form; other-Agent, unattributed Korsal/KKS, Sales on another's CRM → 404; Sales/SKS cannot verify (403); Keuangan reject/approve 200; invalid file type 422. Repeated upload on a pending proof replaces the single verification row (one row, no duplicate processing). Finance as uploader and network-failure retry: NOT RUN. Fixture note: orders with `payment_status='paid'` but no paid_amount still show remaining 100 in the summary (fixture artefact) |
| Admin shipping | PARTIAL | Go: gate tests (candidates/assign/reschedule, branch scope), lifecycle test (statuses, one ledger row, historical date, audit, replay/wrong branch/bad date refusals), two-Admin race (new). Browser: "Catat terkirim" 200 → Terkirim. **NOT RUN:** multi-item/partial shipment, courier replacement UI, non-self_sub shipment path in browser |
| Order list filter/page/scroll | PASS | Admin `?status=terkirim&page=2`: detail → browser Back restores query and scroll (350 → 350) on desktop (1280×700) and mobile (390×700); refresh keeps query/rows; scroll keys are per-user and cleared on logout. The first desktop attempt reading 0 was a harness artefact (Playwright scrolled the sticky-overlapped link into view before clicking; re-run clicking a fully visible row restored 350). **NOT RUN:** each individual filter combination, Gudang/Diproses views, Forward, logout → other user leak check (covered by unit tests only) |
| Commission | PASS | `TestAdminDeliveryCommissionBothEventOrders` (new, via the Admin delivery path): pay→deliver and deliver→pay both approve exactly once; delivered-unpaid and paid-undelivered stay pending; replay no-op; amount unchanged. Existing `TestCommissionApprovedOnlyWhenDeliveredAndSettled` covers the state matrix. Cancellation/return/refund interaction: NOT RUN beyond existing suites |
| KKS / checkout regression | PASS (scope) | Go three-source + KKS return suites pass in the Full Test; four self-order controls: `api_test.go` toggle tests + `TestSelfOrderSettingKeyUsesRoleAndRelationship` pass (ON/OFF on the testing DB). Browser KKS conversion UI: NOT RUN |
| MapLibre / address (browser) | PASS (scope) | Konsumen checkout, 1280 and 390: canvas renders; Photon autocomplete 8 suggestions, selection executed; map click and marker drag each issue one reverse-geocode request with the new coordinates (drag moved the marker); "Gunakan Lokasi Saya" with permission granted (simulated geolocation −6.9175,107.6191) sends the coordinates, with permission denied shows the message; button position unchanged. Region dropdown **sync not shown**: the testing DB master has a single chain (Jawa Barat/Kota Bandung/Sukajadi/Sukawarna), reverse geocode returned `matched:false` and the UI left the selects for manual choice (correct non-forcing behaviour). Sync against the full 38-province master in a browser is **BLOCKED**: the only DB with that master is DEV and writing a synthetic user into DEV was declined by the environment; backend chain resolution is proven by `TestGeocodeLocateResolvesProvinceFromUniqueMasterChain`. Real-device GPS: NOT RUN (browser simulation only) |
| Nuxt | PASS (build) | `npm run nuxt:typecheck` exit 0; `npm run nuxt:build` "Build complete"; Nuxt source unchanged so production Nuxt was not redeployed. SSR/API-compat smoke against the live API: NOT RUN |
| PWA | PASS | `localhost` (secure context): manifest valid, 4 icons 200, service worker activated and controlling, precache 174 entries, **no** `/api`,`/sanctum`,`/storage`,`/config.js`,`/up` in Cache Storage, offline navigation falls back to the shell. Navigations are network-first and there is no auto skipWaiting, so an old worker cannot pin an old shell while online; production serves the new shell version (`sw.js` SHELL_VERSION `8720252b5f6b0d7d`). Real install prompt / old-worker upgrade in a device browser: NOT RUN |
| Pelias | PoC DONE · benchmark DONE · activation NOT DONE (does not meet the quality bar) | section I.3 |
| Full Test (final) | PASS | `bash tools/parity/run_go_tests.sh --no-seed` → exit 0, 32 packages `ok`, `go vet` clean; `vue-tsc --build` 0 errors; vitest 68 files / 518 tests; `npm run build-only` OK; `git diff --check` clean |
| DEV | PASS | api/worker rebuilt from final code, healthy |
| Git | PASS | `main` pushed (no force) through `20eeff0` |

### I.3 Pelias (investigation, proof of concept, benchmark, decision)
**Status: adapter implemented earlier (unchanged); a local Pelias PoC was built and benchmarked; Pelias was NOT activated anywhere
(DEV or production) because it does not meet the quality bar. Photon stays the live search provider, Nominatim stays the reverse
geocoder. Pelias is NOT claimed PASS.**

**Endpoint options investigated.** (a) Public/hosted Pelias: the geocode.earth API answers `401` without a key (paid; no
subscription taken — needs Owner approval); the Pelias project's own demo is not acceptable as a production endpoint. (b)
Self-hosted Pelias via the official `pelias/docker` compose — the only free, controllable route, so a PoC was run on the local KMSIT
Mac (36 CPUs / 31 GB for Docker), completely separate from the PrimeClassy compose (own project `peliasid`, own network, ports bound to
127.0.0.1, data in `~/pelias-poc`, outside the repo). Production VPS (≈12 GB RAM, 4.6 GB available) was not touched and is **not**
a suitable host without a capacity decision.

**PoC scope (Java island only).** OSM Geofabrik `java-latest.osm.pbf` (900 MB) → 350k venue/address docs + 129k street segments
(polylines) + Who's-On-First `ID` admin (regions/localities/neighbourhoods) = ~730k docs. NOT loaded: OpenAddresses (no Indonesian
coverage configured), placeholder (its sqlite prepare was stopped after ≈20 min as it was not needed for autocomplete), interpolation,
GeoNames. Bandung-centred focus point. Dataset coverage is therefore **regional (Java), OSM-quality** — not a national service; the
single non-Java query (Kuta, Bali) is out of coverage by construction.

**Resources observed.** Importer ≈ 3.2 cores / 1.8 GB RAM; Elasticsearch ≈ 1–2 cores / 1.8 GB RAM; libpostal ≈ 1.9 GB RAM; pip service
≈ 0.4 GB; API ≈ 0.1 GB → ≈ 6 GB RAM while importing and ≈ 4.3 GB idle. Disk: WOF 1.0 GB + PBF 0.9 GB + ES 245 MB (+ placeholder 224 MB
partial) ≈ 2.5 GB for Java. Import wall-clock: OSM ≈ 15 min, polylines ≈ 7 min, WOF ≈ 5 min (fast host). Whole Indonesia would need the
~3× larger national PBF and a proportionally larger ES; monthly re-import and ES/JVM maintenance are ongoing costs.

**Benchmark** (`tools/geocode-bench`, 106 public-place queries: Kota/Kab. Bandung, Bandung Barat, Cimahi, Sumedang, Jakarta, other Java
cities; categories landmark/building/main street/alley/housing/shop/admin/abbreviation/typo; identical location bias, Indonesia filter,
5 results; Pelias queries get the backend's abbreviation expansion, Photon raw text as in production; success = a result within the
per-query tolerance of an approximate reference coordinate):

| metric | Pelias PoC (Java) | Photon (public) |
|---|---|---|
| any result | 74 % | 97 % |
| top-1 within tolerance | 70 % | 92 % |
| top-5 within tolerance | 72 % | 93 % |
| top-1 label contains expected city | 62 % | 95 % |
| median / p95 latency | 30 ms / 52 ms | 925 ms / 1151 ms |
| errors | 0 | 0 |

By category (top-5 hits): landmark 36/40 vs 39/40; main street 13/17 vs 16/17; building 8/13 vs 10/13; **admin 14/21 vs 21/21**; shop 2/4 vs
4/4; housing 0/2 vs 2/2; alley 0/1 vs 1/1; typo 0/1 vs 1/1. A first run without the street layer scored 1/17 on main streets
(top-5 overall 60 %); importing polylines and expanding `Jl.` fixed most of that.

**Reading the result honestly.** Pelias is ~30× faster and fully under our control, but on this data it is clearly *less complete*:
Indonesian kecamatan/kelurahan are missing from WOF (admin queries), small housing/alley/shop names are sparse, and no typo tolerance
beat Photon. It does not satisfy "better or at least sufficient quality", so per the mandate **it is not activated**. Caveats: the
ground truth is my own approximate landmark coordinates (not an independent survey), 106 queries is a small sample, Photon is a shared
public instance (rate-limited, no SLA — itself a production risk), and the PoC lacked placeholder/OpenAddresses. A fairer Pelias would
need an additional Indonesian admin/address dataset.

**Owner decisions actually needed.** (1) Is a better dataset worth pursuing (e.g. Indonesian address/admin data with a clear
licence) or should Pelias be dropped? (2) If self-hosting is wanted, which host (not the 12 GB production VPS) and who maintains it?
(3) Photon public is a rate-limited shared service — accept the risk, or fund a hosted provider / own Photon instance?
No cost was incurred and nothing was enabled. PoC containers were stopped; data remains in `~/pelias-poc` (≈4 GB) until the Owner
decides.

### I.4 Production — second deployment (commit `20eeff0`)
- Fresh backup immediately before deploy: `/opt/primeclassy-go/backups/PRIMECLASSY-INTEGRATED-REMED2-20261221T063104Z/` (db.sql.gz sha256 `4bbcdd74…`, storage.tgz `3dcc425c…`); the first backup `…REMED-20261221T045611Z` is kept.
- Isolated restore (network-less MariaDB): migrations 172 / orders 1107 / users 270 / payment_transactions 1260 / stock_movements 4520 / commissions 4570 — identical to production; verifier removed.
- Images `primeclassy-go-api:remed2-20eeff0` (api+worker) and `primeclassy-go-spa:remed2-20eeff0` built from `20eeff0` (sha256 of the tarball `d8867363…`), compose backup in `private/`; gateway restarted so nginx re-resolves the recreated upstreams. No migration (schema unchanged), `.env`/media untouched, Laravel untouched, Pelias not enabled.
- Read-only verification: `/`, `/login`, `/up`, `/api/v1/products`, Nuxt `/products`, `/sw.js`, `/manifest.webmanifest` = 200; `admin-mark-delivered` unauthenticated = 401; API log error count 0; worker started; `failed_jobs` = 0; Redis PONG; TLS valid to 2027-03-12; row counts unchanged (orders 1107, users 270, commissions 4570, stock_movements 4520, payment_transactions 1260, active Sub reservations 0).
- **NOT verified in production:** authenticated role flows (no production test accounts by design — requires an Owner-provided account or Owner-run check of: KKS order detail now shows the payment card; rejected-proof retry form; Admin "Catat terkirim"; Back/filter), inventory/ledger reconciliation beyond aggregate counts. Production functional acceptance is therefore **not claimed PASS**.
- Rollback: restore `private/compose.yaml.pre-remed2-*.bak` (previous tags `remed-e60f9ac` remain on the VPS) and `docker compose up -d --no-deps api worker spa`; no DB rollback needed.

### I.5 Overall status
**OPEN.** Closed with evidence: items above marked PASS. Still open: the NOT RUN / BLOCKED / PARTIAL cells (notably end-to-end inventory lifecycle variants, order-level concurrency with adjustment/opname, full-master region sync in a browser, authenticated production acceptance, Pelias). Not claimed CLOSED.
