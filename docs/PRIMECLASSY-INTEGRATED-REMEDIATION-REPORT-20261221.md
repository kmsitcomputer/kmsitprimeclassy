# PrimeClassy Go — Integrated Remediation Report (2026-12-21)

Status (actual): **implemented, pushed to `origin/main`, deployed to DEV and to production (first deploy `e60f9ac`, second
`20eeff0`, third — api/worker only — `08600d9`, all 2026-12-21).** Overall remediation: see section J (final completion,
round 2) which is authoritative for status and supersedes I.5 and the acceptance notes in section F. Sections I.1–I.4 stay as
the work log of round 1; section G is the production record of the first deploy.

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

### I.5 Overall status (superseded by section J)
**OPEN (as of round 1).** Closed with evidence: items above marked PASS. Still open: the NOT RUN / BLOCKED / PARTIAL cells (notably end-to-end inventory lifecycle variants, order-level concurrency with adjustment/opname, full-master region sync in a browser, authenticated production acceptance, Pelias). Not claimed CLOSED.


## J. Final completion — round 2 (2026-12-21, same remediation, no new IMP/REMED/worktree)

Baseline verified at the start: `main` == `origin/main` == `1748f66`; production API/worker on `remed2-20eeff0`; DEV healthy.
Status words: PASS / FAIL / PARTIAL / BLOCKED / NOT RUN.

### J.1 Defects found this round (each with a real-database regression and its own commit)
| # | Defect | Root cause | Fix |
|---|---|---|---|
| 5 | **Checkout vs Factory-Plan opname could overcommit a target** (reproduced on iteration 0: reserved 14 > transit 12 + plan 0, both transactions "succeeded") | `ApproveOpname` (plan reconciliation) took the warehouse row first and read `quantity_reserved` with a plain `SELECT` (REPEATABLE READ snapshot) — it neither used the canonical first lock (Agent commitment row) nor a locking read | Plan path now locks the commitment row first (`lockCommitment`) and uses that locked value. `6e018d9` |
| 6 | Same class in **Transit→Sub transfer approval** (reserved 10 > transit 2 + plan 4) | `lockAgentCapacityForTransitToSub` locked the commitment row then read `reserved` with a plain snapshot read | New locking read `reservedLockedTx` (FOR UPDATE). `6e018d9` |
| 7 | Same class in the **plan stock request** (`factory_plan` change) | plan bucket locked before the commitment row, plain `reserved` read | commitment row first + locked value. `6e018d9` |

Tests: `inventory/checkout_vs_mutation_test.go` — `TestCheckoutVsPlanOpnameNeverOvercommits` (40 real races), `TestCheckoutVsTransitToSubTransferNeverOvercommits` (30), `TestCheckoutVsLegacyAdjustSerialises` (30; on-hand always 15, ledger == counters), `TestTwoLegacyAdjustmentsNeverGoNegative` (20), `TestReserveWaitsForOpnameThenSeesNewQuantity` (deterministic: the reservation blocks on the held Transit row and then decides on the committed quantity). No deadlock in any iteration. Existing opname/transfer/stock-request suites still pass.
Observed behaviours kept as-is (not changed — existing parity/business rules): a *physical* opname or a legacy `AdjustStock` may lower on-hand below already-reserved units (physical truth; only the non-negative floor is enforced); recorded here for the Owner, not "fixed".
Test-quality fix: a new test of mine left cancellation rows that blocked its own cleanup in a full run (`8495e02`).

### J.2 Results by work item
| Item (mandate §) | Status | Evidence |
|---|---|---|
| Baseline (§2) | PASS | as above |
| Inventory lifecycle matrix (§3) | **PARTIAL** | Covered by real-DB tests (cite): three-source isolation (Agent / KKS / SKS: reserve, dispatch consume, replay, cancel release, KKS return restock); Sub consume/idempotency; cancellation restores each stock class once; historical consume/restore (no double deduction); Admin deliver lifecycle; stock-source policy (SKS/KKS Agent or own Sub; regular Sales and Sales under a KKS refused Sub). **NOT RUN** as one scripted end-to-end matrix (input → adjustment → opname → checkout → … → return for every product/variation × source × Factory-Plan × historical cell): the cells above are covered piecewise, not as a single cross-product run. |
| Concurrency (§4) | PASS (scope) | Checkout vs plan opname (**bug found/fixed**), vs Transit→Sub transfer (**bug found/fixed**), vs legacy adjustment, adjustment vs adjustment, reservation vs physical opname (lock-wait proof), same variation, same Sub Location, consume ×3, consume vs release, two-Admin deliver, **cancel vs Admin deliver in both start orders** (exclusive: Terkirim ⇒ Sub debited once / reservation consumed; Dibatalkan ⇒ stock 10, reservation released; never an active orphan). **NOT RUN:** checkout vs a *physical* opname's decrement under pressure (only the lock-wait proof), quantity-change vs fulfilment, worker-retry races. |
| HTTP 403 in Gudang mode (§5) | PASS (root cause) | **Correct rejection by locked design, not a bug.** `POST /stock/adjust` is `403` for everyone while `WAREHOUSE_STOCK_AUTHORITATIVE` is on (the default); documented in `handlers_inventory_mut.go` and verified against the reference. The legitimate paths are Gudang stock-addition request → Admin approve, Gudang opname → Admin approve, transfers. No permission was widened. |
| Cross-surface stock (§5) | PARTIAL → PASS for the exercised paths | Browser session, testing DB, variation 2: legitimate Transit input (+5, Gudang request → Admin approve) then a physical opname (count 11): after each mutation the **public catalog, stock list, warehouse stock card and warehouse-stock rows agree** (9 → 14 → 11; reserved 0; sellable = transit). Earlier round: legacy product 3 = 22 on all surfaces. **NOT RUN:** Shipping, Sub page, inventory reports, dashboard, fulfilment/cancel/return before-after on the pages. |
| Region master + sync (§6) | PASS (backend) / PARTIAL (browser) | The 4 reference tables (38 / 514 / 7,265 / 83,202 rows, no personal data) were read from DEV with a read-only dump and loaded into the testing DB (`INSERT IGNORE`; nothing written to DEV or production). Browser (1280×900, geolocation stubbed to real coordinates): Sukajadi → Jawa Barat / **Kota Bandung** / Sukajadi / Pasteur; Soreang → Jawa Barat / **Kabupaten Bandung** / Soreang / Pamekaran; Lembang and Kebayoran → `matched:false`. `TestGeocodeLocateAgainstFullRegionMaster` seeds the exact official rows it needs and proves: bare "Bandung" + district resolves to the right regency; **ambiguous Kota/Kabupaten (village Cipedes) is not guessed**; province contradicting regency → no match; village unknown to the master → no match; returned ids are always one canonical chain. Master data: 17 (village, district, regency) duplicates and 291 district names shared across regencies exist, hence the exact-single-match rule. **Behaviour to know:** on `matched:false` the frontend clears a previously auto-filled region (so a stale region never contradicts moved coordinates) and shows the manual-selection message; for Lembang OSM returns suburb "DUSUN 1" (no kelurahan) so a district-level partial prefill is possible but was **not** implemented (it would be a new behaviour — recommended follow-up, Owner decision). **NOT RUN:** saved-address edit flow and mobile run against the full master; the testing DB was restored to its 1-row fixture afterwards (the full master stays in DEV). |
| Pelias after enrichment (§7.1) | **PARTIAL / NOT activated** | No further enrichment was done: the PoC dataset (Java OSM + polylines + WOF-ID) is unchanged. Placeholder/OpenAddresses/GeoNames/BPS-boundary ingestion was not attempted, so kecamatan/kelurahan coverage is still absent. Conclusion unchanged: Pelias is not usable as primary. |
| Photon self-hosted (§7.2) | **PASS (PoC)** | Official Indonesia extract `photon-db-id-250720` (md5 verified) + Photon 0.7.4 in a separate container outside the Compose project. **Resources (measured):** ~1.0 GB RSS after 106 queries (heap capped 3 GB), 902 MB disk, whole of Indonesia (Pelias PoC: ~4 GB RAM across 4 containers, 2.4 GB disk, Java only). **Caveat:** the extract is dated **2025-07-20** (about 5 months old); there is no update pipeline yet. |
| Benchmark (§7.3) | PASS (as a measurement) | 106 queries, same machine, `tools/geocode-bench/results-2026-12-21-threeway.json`: see J.3 |
| Production geocoding provider (§7.4) | **Photon public stays primary** | Reason below. No infrastructure installed on the production VPS; Pelias not enabled anywhere. |
| Public-Photon mitigation (§8) | PASS (review) | Already present: debounce, minimum 3 characters, stale-response discard, server-side proxy (no browser→Photon), 10-minute cache (256 entries), `Throttle(30/min)` on the endpoint, request timeouts, failure → empty list so manual address + map pin still work. No load test was run against the public service. Not present: aborting the in-flight HTTP request (stale responses are discarded instead). |
| Full Test (§11) | PASS | `bash tools/parity/run_go_tests.sh --no-seed` on `8495e02`/HEAD content: exit 0, **32 packages ok**, `go vet` clean; frontend `vue-tsc --build` exit 0, vitest **68 files / 518 tests**, `build-only` OK, `git diff --check` clean. (A first run failed in `dispatch` because of my own test's cleanup — fixed and re-run green; nothing was weakened.) Nuxt source unchanged this round (not re-run). |
| Browser acceptance desktop/mobile | PARTIAL | This round: desktop region sync + cross-surface stock. Mobile/regression runs of round 1 were not repeated (no frontend change). |
| DEV deploy (§12) | PASS | DEV backup `~/primeclassy-dev-backups/primeclassy_go_local-pre-remed3-…sql.gz`; api/worker rebuilt via the DEV Compose; healthy; SPA/Nuxt unchanged. |
| Git (§13) | PASS | `main` pushed (no force) through `08600d9`; untracked Owner files untouched; no dataset/credential in Git. |
| Production backup + restore verification (§14) | PASS | `/opt/primeclassy-go/backups/PRIMECLASSY-INTEGRATED-REMED3-20261221T090433Z/` (db.sql.gz sha256 `98b250a9…`, storage.tgz `3dcc425c…`, compose/env copies mode 600, image list, aggregates). **Isolated restore** (network-less MariaDB, removed afterwards) matched live: migrations 172, orders 1109, users 270, payment_transactions 1262, stock_movements 4523, commissions 4576, warehouse sums `shipping:165,transit:4413`, max order id 1718. Production had received real business activity since deploy 2 (orders 1107→1109, +2 payments, +3 movements, +6 commissions) — expected, not an error. |
| Production deploy (§14) | PASS | Image `primeclassy-go-api:remed3-08600d9` (api + worker only; tar sha256 `995d91d6…`; contains only the three binaries). SPA (`remed2-20eeff0`), Nuxt, DB, Redis, `.env`, media, Laravel untouched; no migration. Rollback: restore `private/compose.yaml.pre-remed3-*.bak` (`remed2-20eeff0` is still on the VPS) and `docker compose -p primeclassy-go-prod up -d --no-deps api worker`. |
| Production verification (§15) | PASS (non-authenticated) | `/`, `/login`, `/up`, `/api/v1/products`, `/products`, `/sw.js`, `/manifest.webmanifest`, `/config.js` = 200; unauthenticated `admin-mark-delivered` = 401; api container reports `remed3-08600d9`, healthy; API error/panic count 0; worker started; `failed_jobs` 0; Redis PONG; TLS valid to 2027-03-12. **Post-deploy aggregates are identical to the pre-deploy snapshot** (migrations 172, orders 1109, users 270, payments 1262, movements 4523, commissions 4576, reserved product 694 / variation 487, warehouse `shipping:165,transit:4413`, active Sub reservations none, max order id 1718). |
| Production authenticated acceptance (§10) | **BLOCKED** | No account was provided or authorised for this purpose, and none was created, reset or borrowed. **What is needed from the Owner:** either (a) a legitimate account per role to be used read-only (Admin, Sales, Korsal, SKS, KKS, Agen), or (b) the Owner/Admin runs, on production: KKS opens an own-customer order → payment card + upload form visible; Sales/SKS uploads a transfer proof on an order they own and (after a Keuangan rejection) retries; Admin opens a Diproses self-delivery order → courier candidates + "Catat terkirim"; list filter + Back keeps page/scroll. Business-mutating checks on production need the Owner's specific consent for a specific real order. |

### J.3 Geocoding benchmark (106 queries, one machine, 2026-12-21)
| Engine | success | top-1 | top-5 | top-1 contains expected city | median / p95 latency |
|---|---|---|---|---|---|
| Pelias PoC (Java only, local) | 74% | 70% | 72% | 62% | 46 / 89 ms |
| **Photon self-hosted (Indonesia, Jul-2025 data, local)** | **98%** | 88% | **92%** | 89% | 35 / 210 ms |
| Photon public (internet) | 97% | 91% | 93% | 91% | 829 / 1088 ms |

Admin-region queries (21): Pelias 14/21, Photon local 20/21, Photon public 21/21. Latency is comparable only between the two local engines; the public row is accuracy-only. Ground truth is still the hand-entered approximate coordinates in `queries.tsv` (not an independent survey), 106 queries is a small sample, and the self-hosted extract is five months old — read the differences of a few points as noise, the gap to Pelias as real.

**Provider decision.** Pelias: not viable as primary with the PoC dataset. **Self-hosted Photon is the technically better candidate**: accuracy within noise of the public service, ~1 GB RAM / ~0.9 GB disk, sub-50 ms median, no dependency on a public rate-limited instance. It is **not activated** because (1) it needs somewhere to run — the production VPS has ~4.5 GB free RAM of 11 GB and hosts the database and gateway, so installing it there needs an explicit capacity decision and authorisation (not taken); (2) the free extract is stale and has no refresh job — someone must own a monthly refresh; (3) a code precondition: `searchPhoton` only accepts an `https://` `GEOCODE_SEARCH_BASE_URL`, so a private `http://` Photon needs a TLS front or a deliberate relaxation for operator-configured private hosts (not done — it would be a behaviour change). Switching is otherwise an environment change only (`GEOCODE_SEARCH_BASE_URL`).
**Owner decisions needed:** where to host (the PoC suggests ≈ 2 vCPU / 3–4 GB RAM / 10 GB disk), who owns the refresh, and whether to relax the `https` rule for a private Photon.

### J.4 Remaining limitations (honest list)
- Single scripted end-to-end inventory lifecycle matrix: **NOT RUN** (covered piecewise, J.2).
- Checkout vs a physical-opname decrement under repeated pressure, quantity-change vs fulfilment, worker-retry races: **NOT RUN**.
- Cross-surface stock on Shipping/Sub/reports/dashboard and fulfilment/cancel/return before-after: **NOT RUN**.
- Region sync: saved-address edit flow and mobile against the full master: **NOT RUN**; district-level partial prefill: not implemented (Owner decision).
- Pelias dataset enrichment (OpenAddresses/GeoNames/boundaries): **NOT RUN**; Pelias remains not activated.
- Authenticated production acceptance: **BLOCKED** on an Owner-provided account or Owner-run checks (J.2).
- Real-device GPS, real PWA install / old-worker upgrade, Nuxt SSR/API-compat smoke against the live API: **NOT RUN**.

### J.5 Overall status
**Not CLOSED — PARTIAL.** Everything that could be completed technically without an account, infrastructure or a business decision was completed, tested and deployed; three real inventory race defects were found and fixed with regressions; production runs the final code and is verified non-authenticated with unchanged data aggregates. The items in J.4 and the Owner decisions in J.2/J.3 remain.

### J.6 Addendum — district-level region prefill (Owner approved) and fourth production deploy (`23042d4`)
- **Change** (`ba9b566`, cleanup `23042d4`): when OSM has no kelurahan, reverse-geocoding now falls back to an **exact, unique** district match inside the matched regency (district / town labels); ambiguous or province-contradicting input still returns no match. The checkout applies province → regency → district, leaves the kelurahan empty and shows a message asking the user to pick it. Supersedes the "not implemented" notes in J.2/J.4 for this item. `TestGeocodeLocateAgainstFullRegionMaster` extended (Lembang district-level, "nothing matches" → no match). **Browser (full master, DEV build):** Lembang → Jawa Barat / Kabupaten Bandung Barat / Lembang / kelurahan to choose; Kota Bandung, Kabupaten Bandung unchanged; Kebayoran still `matched:false` (OSM supplies no usable labels). PASS.
- Generated `.js` siblings from `vue-tsc --build` were committed by mistake in `ba9b566` and removed in `23042d4` (no force push).
- **Tests:** Full Test exit 0 (32 packages ok, vet clean); vue-tsc 0 errors, vitest 68 files / 518 tests; `git diff --check` clean.
- **Production:** fresh backup `…PRIMECLASSY-INTEGRATED-REMED4-20261221T101845Z` (db.sql.gz sha256 `9795864c…`), isolated restore diffed identical to live aggregates; images `primeclassy-go-api:remed4-23042d4` (api + worker) and `primeclassy-go-spa:remed4-23042d4` (tar sha256 `c6b61a1b…`); Nuxt, DB, Redis, `.env`, media, Laravel untouched; no migration. Post-deploy: all public endpoints 200, unauthenticated `admin-mark-delivered` 401, error count 0, worker started, Redis PONG, **aggregates identical to the pre-deploy snapshot**, `sw.js` SHELL_VERSION `fc5b82ad7095f406` (new SPA live). Rollback: `private/compose.yaml.pre-remed4-*.bak` (`remed3-08600d9` api / `remed2-20eeff0` spa remain on the VPS).
- Overall status unchanged: **PARTIAL** (J.5); authenticated production acceptance still BLOCKED on an Owner account / Owner-run checks.

### J.7 Addendum — self-hosted Photon installed on production (Owner-authorised, `9f3a335`)
- **Authorisation:** direct Owner instruction ("pasang di production photonya"), after the capacity analysis in J.3 (VPS 11 GB RAM, ~5 GB available, 4 CPU, 64 GB disk free).
- **Install:** separate Compose project in `/opt/photon` (package in `tools/photon-selfhost/`), container `photon` (eclipse-temurin 21 + Photon 0.7.4, extract `photon-db-id-250720`, md5 `0e027552…` verified), **hard-capped 2 GB RAM / 2 CPU**, `restart: unless-stopped`, healthcheck, joined to `primeclassy-go-prod-net` only so the API reaches `http://photon:2322`; not published on the host's public interface beyond the loopback check port used for health. Measured on production: 375 MB → ~750 MB RSS after warm-up, 902 MB disk; the API from the prod network gets answers in ~44 ms.
- **Code (`9f3a335`):** `GEOCODE_SEARCH_BASE_URL` may be plain `http://` only for operator-configured private hosts (loopback, RFC1918/ULA/link-local, `localhost`, dot-less service names, `.internal/.local/.lan`); public `http://` and credentials-in-URL stay refused; a private Photon is not subject to the public-Nominatim 1 req/s pacing; if it is down or returns nothing the API **falls back to the public Photon** (`GEOCODE_SEARCH_FALLBACK=off` disables). Tests: `TestGeocodeBaseAllowed`, `TestPrivatePhotonIsUsedAndPublicIsTheFallback`; Full Test exit 0 (32 packages ok), `git diff --check` clean.
- **Production change set:** `private/api.env` += `GEOCODE_SEARCH_BASE_URL=http://photon:2322` (previous env saved as `api.env.pre-remed5.bak`, mode 600); api + worker image `primeclassy-go-api:remed5-9f3a335` (tar sha256 `a465a300…`); SPA stays `remed4-23042d4`. Fresh backup `…PRIMECLASSY-INTEGRATED-REMED5-20261221T114356Z` (db sha256 `03bc7c43…`), isolated restore identical to live (production had 2 new real orders since the previous deploy — expected). No migration; DB/Redis/media/Laravel untouched.
- **Verified:** public endpoints 200; address search via the production API returns results in ~0.36–0.53 s total (including internet round trip; no 1 s pacing, i.e. served by the private Photon); API error count 0; worker started; `failed_jobs` 0; post-deploy aggregates identical to the pre-deploy snapshot; Redis PONG; Photon healthy.
- **Rollback:** remove `GEOCODE_SEARCH_BASE_URL` from `api.env` (or restore the `.bak`) and recreate api — public Photon is used again; `docker compose -p photon down` in `/opt/photon` frees the memory; compose backup `private/compose.yaml.pre-remed5-*.bak` returns the previous image tag.
- **Limitations kept honest:** the extract is dated 2025-07-20; `refresh.sh` exists and was written but **has not been scheduled or exercised** (no cron installed — someone must run it monthly or add a cron; its rollback path is untested). Accuracy numbers are from the local benchmark (J.3), not re-measured on production. Production memory headroom is now ~5.2 GB available with Photon at ~0.75 GB.
- Pelias remains not used anywhere. Overall status unchanged: **PARTIAL** (authenticated production acceptance BLOCKED; items in J.4).

## K. Universal Payment Proof (Owner decision 2026-12-21) — root cause, fix, acceptance, deploy `6d758d8`

### K.1 Root cause (why earlier PASS did not hold on production)
`paymentActions` (my round-1 code, `068f685`) refused the form when `orders.remaining_amount <= 0`. **Go-created orders store `remaining_amount = 0` and `paid_amount = 0` until the first money event** (documented in `orders/payment.go`; confirmed on production: all 14 newest orders — COD and transfer — have a pending transaction, `remaining_amount = 0.00`, `total_amount > 0`). The owed amount is `total − paid` (as `collectibleReceivable` already does). My fixtures set `remaining_amount = 100`, so the browser and Go tests passed on synthetic data that real checkout never produces. Read-only production count: **415** open unpaid bank-transfer/COD orders had exactly this shape. Nothing in the PWA cache or revision skew was involved (production ran the `remed2→remed5` images and the SPA already honoured `payment_actions`).

### K.2 Changes
- `paymentActions` now: owed = `total − paid`; offers a proof against an open payment (new or after rejection); also when the order owes money but has no open transaction yet (bank transfer/COD only); and **`can_attach_evidence`** for a payment already recorded as paid that has no proof file.
- `EnsureOpenPaymentTransaction` (service, called by the proof endpoints before storing): under the order lock, creates one pending `payment` transaction for the owed amount only if none is open — idempotent (3 calls → 1 row), records no money, changes no status; audited.
- `AttachPaymentEvidence` (historical/imported/old payments): private-disk file + `media` row (`payment_evidence`), no change to amount, order/transaction status, verification rows, ledger or commission; refused a second time, for non-paid transactions, for non-images, and for unauthorised actors. **No new route** (the 375-route matrix is locked): upload = `POST /orders/{id}/payment/proof` with `evidence=1`; file = `GET /orders/{id}?payment_evidence_id=…` (same people as the order's other proofs; wrong order/media pair → 404).
- Frontend: evidence section (list + form) in order detail, COD proof link, i18n in 4 locales. No redesign.
- Authority unchanged: upload ≠ verification; only Keuangan/Super Admin verify (Sales/SKS/KKS verify → 403 verified).

### K.3 Tests
Go: `TestPaymentActionsMatchTheUploadPolicy` now uses the **production shape** (remaining 0) incl. COD; new `TestUniversalPaymentProofCreationAndEvidence` (no-transaction COD → exactly one pending tx and no money; paid-without-proof → evidence only for the right people, nothing financial changes, second attach refused, non-image refused). Frontend: 8 new cases (COD form without any transaction for 6 roles; evidence form shown/hidden by the server verdict). Full Test: exit 0, 32 packages ok, `go vet` clean; `vue-tsc` 0 errors; vitest 68 files / **526** tests; `git diff --check` clean.

### K.4 Browser acceptance — real orders created through `POST /orders` (testing DB, temporary stack)
Order shape verified identical to production (`remaining 0`, one pending transaction). For each role, **own and on-behalf orders, transfer and COD** (konsumen: transfer only — COD is not available to that actor by the locked rule), **desktop 1280×900 and mobile 390×844**: form shown, real PNG uploaded through the UI, POST 200, verification/COD-proof row `pending` on the order's single transaction, submitter = actor, `submitted_on_behalf` correct, order `pending_verification`/`unpaid`, **no money recorded, no transaction duplicated, no commission changed**. 38 orders in the final run: 20 transfer + 18 COD proofs, 0 paid, 1 transaction per order, no horizontal overflow. Roles: konsumen, Sales, SKS, Agen, Korsal, KKS (Admin/Super Admin cannot create orders; they keep their existing upload/view authority).
- Rejection + re-upload: transfer (Keuangan reject → form back → re-upload → same transaction, one verification row `pending`) and COD (Keuangan reject → re-upload → one proof row `pending`).
- Historical shape (paid transaction, no proof): Sales (desktop), Korsal and KKS (mobile) saw only the evidence form, uploaded, the file is listed/openable by the owner, the form disappears; DB: order/transaction paid with unchanged amounts, 1 transaction, 0 verification, 0 COD proof, evidence row on private disk, commissions untouched.
- DP → pelunasan: DP order, proof (UI), Keuangan verifies (10,000 paid, remaining 24,500), settlement requested, Sales uploads proof for the pelunasan transaction, verified → `paid` 34,500 / remaining 0.
- Negatives: other konsumen 404/403; unrelated SKS 403 (evidence file 404, verify 403); other Agent 404; second evidence 422; evidence on an unpaid order 422; non-image 422; media/order mismatch 404; Sales/SKS/KKS verify 403.
- Not covered: imported-batch orders with real import events (the import path has its own transaction-id flow and was not altered), installment recording (already carries its own proof), Admin/Super Admin browser sessions, real-device camera capture.
- The testing DB was restored afterwards (all test orders and dependent rows removed by FK order, synthetic users removed, stock fixture reset, fixture hashes restored).

### K.5 Production (Owner-authorised deploy)
Fresh backup `…PRIMECLASSY-INTEGRATED-REMED6-20261221T130257Z` (db sha256 `a4935e08…`, storage `784028d5…`), isolated restore aggregates **identical** to live (incl. paid-payment sum, verifications, COD proofs). Images `primeclassy-go-api:remed6-6d758d8` (api + worker) and `primeclassy-go-spa:remed6-6d758d8` (tar sha256 `80ec1901…`); Photon, Nuxt, DB, Redis, `.env`, media, Laravel untouched; no migration. Post-deploy: all public endpoints 200, unauthenticated proof upload 401, API error count 0, worker started, `failed_jobs` unchanged, Redis PONG, new SW shell `c8cb0a191ce7c11c`. Aggregates vs the pre-deploy snapshot differ only by **one real order placed during the deploy window** (orders +1, transactions +1, movements +1, commissions +2, reserved +7); paid-payment sum, verifications and COD proofs unchanged. Read-only: 415 open bank/COD orders had the hiding shape; 409 paid manual/COD transactions have no proof file and are now eligible for evidence. Rollback: `private/compose.yaml.pre-remed6-*.bak` (previous tags remain on the VPS).
**Production acceptance with a real account: BLOCKED** (no authorised account; no production order/payment was created). The Owner can verify in 2 minutes: open any open COD/transfer order of the new batch as its Sales/Korsal/KKS/SKS/Agen/Konsumen → the upload form is present; open an old paid order without proof → "Bukti pembayaran" section with an attach form.

## L. Urgent payment verification & evidence remediation (Owner finding on production `6d758d8`)

### L.1 Investigation (evidence, read-only)
- Production API/gateway logs after `6d758d8`: no 5xx on any payment route; Keuangan opened transfer proofs (`GET /payment-proofs/101,102` → 200); real users uploaded 40+ COD proofs and one evidence (all 200). No `payment/verify` or COD-confirm call was logged after the deploy, i.e. nothing reached the server for the failing click.
- Isolated replay (throw-away MariaDB restored from a fresh production dump + the production image `remed6-6d758d8`, internal network without internet, destroyed afterwards): logged in as the production Keuangan account of the replica and ran the **real** service paths on real production data: 57 pending COD proof confirmations, 5 pending transfer verifications, the stored evidence file, and "Tandai lunas" on 60 open COD orders → **all HTTP 200**, orders became `paid`, no 4xx/5xx. The server-side verification chain therefore accepts every real production shape; **I could not reproduce a server-side verification error** (stated honestly; see L.5).
- **Root cause found — evidence cannot be opened (regression of `6d758d8`):** the evidence list returns `/api/v1/orders/{id}?payment_evidence_id={media}`, but the shared viewer (`toApiRelativePath` in `frontend/src/api/protectedFile.ts`) accepts only `/api/v1/payment-proofs/{id}` and threw `unknown` for it, so the "Lihat bukti" button always showed an error. My K acceptance fetched evidence over the API and never clicked the viewer — that is why it was missed.
- Secondary finding: after a transfer rejection the uploader saw the re-upload form but **not the rejection reason** (the reason sat in a branch hidden while the form is shown).

### L.2 Fixes
- `toApiRelativePath` accepts exactly the evidence form (`/orders/{id}?payment_evidence_id={digits}`) and nothing else (+ unit tests for accept/reject forms).
- Transfer re-upload form now shows "Bukti sebelumnya ditolak: <alasan>" (same wording as COD).
- No RBAC change, no new route, private storage unchanged, no service duplicated.

### L.3 Tests
- Go `TestPaymentVerificationLifecycleIsExactlyOnce` (database): upload leaves a pending transaction and an unpaid order; **two Keuangan officers verifying at once → exactly one wins, one paid transaction, paid 100**; retry after paid refused with no change; reject → re-upload → verify = one transaction, one verification row, paid once; evidence file served to same-Agent Keuangan and Super Admin, 404 for another Agent's Keuangan.
- Vitest 527/527; `vue-tsc --build` exit 0; `go vet` clean; Full Test (`run_go_tests.sh --no-seed`) exit 0, 32 packages ok; `git diff --check` clean.

### L.4 Interactive browser acceptance (real clicks, real file chooser — not `setInputFiles`)
Real orders created through `POST /orders` (testing DB, production-shaped), 6 runs: **Chromium, Firefox, WebKit × desktop (1280×900) and mobile (390×844 touch viewport)**, 228 assertions PASS. Per run: transfer form visible → "Pilih" opens the file chooser → file name/preview shown → "Ganti file" reopens chooser → "Hapus" clears → send disabled without a file → re-pick → send enabled → request 200 → uploader sees pending state and opens own proof (image actually rendered) → Keuangan opens the proof preview (image rendered, Unduh link present) → "Setujui" → 200 → order `paid`; reject with reason → uploader sees the reason and the form → re-upload 200 → Keuangan sees the newest proof → verify 200; COD: form → chooser → send 200 → Keuangan sees COD proof link, file served `200 image/*` → confirm 200; historical paid-without-proof order: evidence form → chooser → 200 → form disappears → uploader, Keuangan and Super Admin each open the evidence viewer (image rendered). Mobile also checked the camera button (`capture`) triggers the capture input. JS errors: none from payment pages. The only console error in every run is `GET /admin/agents` 500 for Super Admin, caused by a testing-DB fixture agent with NULL email (production has no agent without email: 0 of 1) — not a payment path.
- Not covered: physical Android/iOS device and real camera hardware; installed-PWA window (service worker cache is versioned by build, unchanged); order from a real import batch; thumbnails (the product has none for payment proofs — images open in the viewer).
- COD proofs are stored on the public disk (`/storage/media/cod_payment_proof/…`, unguessable UUID names — pre-existing Laravel-compatible behaviour, not changed here; moving them private is a separate decision).

### L.5 Status
- Evidence viewing defect: **FIXED and browser-verified** (testing). Rejection-reason visibility: **FIXED**.
- "Keuangan verification error": **NOT REPRODUCED server-side** on production-shaped data (replay above) or in the browser (all three engines). If the Owner still sees an error after this release, the exact message/HTTP status and the order number are needed — the code path to blame cannot be guessed from the data.
- Authenticated production acceptance: **BLOCKED** (no authorised account); Owner check: open an order with an uploaded evidence → "Lihat bukti" must show the image.

### L.6 Production deploy `remed7-3b6d12f` (Owner-authorised)
Fresh backup `…PRIMECLASSY-INTEGRATED-REMED7-<UTC ts>` (db.sql.gz + storage.tgz + compose/env, SHA256SUMS), isolated network-less restore: 131 tables, aggregates identical to live. Image tar sha256 `bcc6b681…` verified on the VPS. Only `api`, `worker`, `spa` recreated (no migration; DB, Redis, Nuxt, Photon, `.env`, media, Laravel untouched), gateway restarted. Post-deploy: `/`, `/login`, `/up`, `/api/v1/products`, `/sw.js`, `/config.js` 200; unauthenticated proof upload 401 and unauthenticated evidence 401; API healthy, 0 errors, worker started; aggregates (orders 1122, transactions 1276, paid sum 37,417,000, verifications 100, COD proofs 60, media 178, commissions 4,636, users 270) identical to the pre-deploy snapshot; new SW shell `b6d08104f6ae2d48`. Rollback: `private/compose.yaml.pre-remed7-*.bak` (previous tags `remed6-6d758d8` remain on the VPS) + `docker compose -f deploy/compose.yaml -p primeclassy-go-prod up -d --no-deps api worker spa`.

## M. Google Sheets — native dates (Owner addition)
- Cause: every date column was produced in SQL as the text `DATE_FORMAT(...,'%d/%m/%Y')` and sent as `stringValue`, i.e. TEXT in Sheets (and as the **UTC** calendar day).
- Fix: date columns (`order_date`, `installment_1_date`, `settlement_date`, `delivery_date`, `delivered_at`, `earned_at`) are sent as Google serial numbers (`numberValue`) and every sync batch (initial / manual / automatic / full / incremental — all use `googleSheetsReplaceAt`) re-applies `userEnteredFormat.numberFormat` `{type: DATE, pattern: dd/MM/yyyy}` on the column (Owner decision: day-month-year only, no time). Instants are converted UTC → **Asia/Jakarta** calendar day (e.g. 21/12 17:30 UTC → 22/12); `delivery_date` is a calendar date and never shifted; empty stays empty (previously `'-'`). Existing TEXT cells are converted by the next sync (system columns are rewritten from source; manual columns, formulas and structure untouched).
- Other reports on the same mechanism (`courier_deliveries`, `sales_fees`, `courier_fees`, `transactions`) use the same registry; datasets without date fields are unchanged.
- Tests (Go, request-payload level against a stub Sheets API): serial values incl. WIB day boundary, `[]byte`/`time.Time`/string inputs, empty/NULL stays empty, unparsable kept, `numberValue` not `stringValue`, number-format request present with `fields=userEnteredFormat.numberFormat`.
- **Real Google Sheets acceptance (ISNUMBER/ISTEXT, sort, filter, YEAR/MONTH/SUMIFS/pivot): NOT RUN** — it needs the Owner's spreadsheet; I did not read or write the Owner's live sheets. After deploy the next automatic sync (two production configs, `COOKIES_2026` and `CAKE_2026`) rewrites the dates; check `=ISNUMBER(<tanggal cell>)`.

## N. Keuangan — bagian verifikasi pembayaran pada detail order "Diterima" (2026-12-21)

**Status: PASS untuk perubahan UI di bawah; akar masalah "bagian hilang" PARTIAL (lihat N.2).**

### N.1 Investigasi (read-only, sebelum perbaikan)
- Kode `OrderDetailView.vue`: panel Setujui/Tolak hanya muncul bila `bank_transfer_verification.status === 'pending'` dan viewer punya `finance.payment.verify`. Logika ini identik sejak commit awal (`aba3531`); tidak berubah oleh `473e2cf`/`6d758d8`/`3b6d12f`. Izin Keuangan (`finance.payment.verify`, `finance.cod.settle`) tidak berubah.
- Log produksi (user Keuangan id 18, 72 jam): Keuangan membuka berturut-turut order 1712–1722, 1495, 1509, 1731. Bentuk data (read-only SQL): order 1714/1715/1717/1719/1721 = transfer, **Diterima, belum dibayar, transaksi pending, belum ada bukti sama sekali**; 1495/1509 = DP Diterima, transaksi pending tanpa bukti; 1731 = lunas terverifikasi. Seluruh 124 order transfer + 3 order DP berstatus Diterima/unpaid di produksi tidak punya baris verifikasi. Hanya 2 order Diterima punya bukti pending (1295, 1418).
- Reproduksi browser nyata (Chromium, testing DB, order dibuat via `POST /orders`): order dengan bukti pending → Keuangan melihat Setujui/Tolak (transfer, DP, COD) = berfungsi. Order tanpa bukti → hanya form unggah, **tanpa pernyataan apa pun tentang verifikasi** → terbaca sebagai "bagian verifikasi hilang". Bila Keuangan sendiri yang mengunggah bukti lalu menekan Setujui → HTTP 403 "Anda tidak dapat memverifikasi pembayaran yang Anda ajukan atau terima sendiri" (aturan docs/05 §29: tanpa self-approval) — tombol tampak aktif tetapi pasti gagal.

### N.2 Kesimpulan dan batas
- Tidak ada regresi kode pada panel verifikasi untuk order yang memang punya bukti. Yang terbukti: (1) pada order tanpa bukti, bagian verifikasi tidak tampil sama sekali (tidak ada penjelasan); (2) tombol Setujui aktif untuk pengunggah sendiri padahal server menolak.
- **Tidak dapat dipastikan** bahwa order yang dilihat Owner adalah salah satu bentuk di atas; nomor order tidak diberikan. Jika ada order Diterima yang BERISI bukti pending namun panelnya tidak muncul, kirim nomor ordernya.
- **Ketidaksesuaian untuk Owner (tidak diputuskan sendiri):** untuk order tanpa bukti, saat ini tidak ada jalur verifikasi karena tidak ada yang diverifikasi; pencatatan tunai/cicilan oleh Keuangan hanya tersedia sejak `diproses` (docs/05 §29). Jika Owner menginginkan Keuangan dapat mencatat/memverifikasi pembayaran pada status Diterima, itu keputusan bisnis baru dan belum diubah.

### N.3 Perbaikan (UI saja; tanpa perubahan backend, status, RBAC, atau mekanisme pembayaran)
- Keuangan/Super Admin selalu melihat bagian verifikasi: bila belum ada bukti → pesan "Verifikasi pembayaran: menunggu bukti…" (`data-testid=finance-awaiting-proof`).
- Bila pengunggah/penerima = verifier sendiri → pesan penjelasan, tombol Setujui dinonaktifkan (server tetap menolak 403), Tolak tetap aktif sesuai aturan server (hanya approval yang diblokir).
- i18n id/en/zh/ar.

### N.4 Bukti uji
- Sebelum: k1/k2 (Playwright, klik nyata) — order tanpa bukti: form unggah saja; Keuangan unggah sendiri lalu Setujui → `HTTP 403`.
- Sesudah (desktop 1280 dan mobile 390): A order tanpa bukti → notice=1; B Keuangan unggah sendiri → notice=1, Setujui disabled=true, Tolak enabled → tolak HTTP 200; C bukti dari Sales → Setujui enabled → HTTP 200 → `paid`. COD pending: Setujui/Tolak terlihat (k1).
- Vitest: 4 tes baru (`OrderDetailView Keuangan payment verification`); 68 file / 531 tes lulus; `vue-tsc --build` lolos; `git diff --check` bersih.

### N.5 Deploy produksi `remed8-428053c` (hanya SPA)
- Backup: `/opt/primeclassy-go/backups/PRIMECLASSY-INTEGRATED-REMED8-<UTC>` (db.sql.gz lengkap "Dump completed", compose.yaml.pre, SHA256SUMS). Tidak ada perubahan skema/data/backend, sehingga restore terisolasi tidak dijalankan ulang (NOT RUN, tidak relevan); agregat sebelum = sesudah (orders 1122, paid_amount 37.582.000,00).
- Image tar sha256 `d129d799b545b9d5…` diverifikasi di VPS; hanya container `spa` diganti, gateway di-restart. API, worker, DB, Redis, Nuxt, Laravel tidak disentuh.
- Pasca-deploy: `/`, `/login`, `/up`, `/api/v1/products`, `/sw.js`, `/config.js` = 200; aset berisi teks baru.
- Rollback: kembalikan tag `primeclassy-go-spa:remed7-3b6d12f` di compose lalu `docker compose -f deploy/compose.yaml -p primeclassy-go-prod up -d --no-deps spa`.
- Acceptance terautentikasi di produksi: BLOCKED (tidak ada akun yang diotorisasi Owner). Cek Owner: buka order Diterima tanpa bukti sebagai Keuangan → muncul pesan "Verifikasi pembayaran: menunggu bukti".

## O. Keuangan — detail order tanpa form upload (referensi order D-122600165, 2026-12-22)

**Status: PASS untuk perilaku UI yang diuji di browser (Chromium desktop 1280 dan mobile 390, testing DB, order dibuat via `POST /orders`). Acceptance terautentikasi di production: BLOCKED (tidak ada akun yang diotorisasi Owner).**

### O.1 Temuan (sebelum perbaikan)
- D-122600165 (production, read-only): DP Diterima, `partially_paid`; DP terverifikasi (tx 858), pelunasan pending (tx 1285) **tanpa bukti**. Keuangan melihat form unggah (galeri/foto/kirim) karena `payment_actions.can_submit_proof` = true untuk semua peran yang berwenang mengunggah (6d758d8), ditambah pesan bagian N yang menyebut panel baru muncul setelah bukti diunggah. Bukti sebelum perbaikan: bagian N.1/N.4 (k1/k2) dan temuan Owner.
- Aturan existing: Keuangan memverifikasi/menolak (docs/05 §29, §10); pengunggah (pemesan, Sales/Korsal on-behalf) tidak memverifikasi; Keuangan tidak boleh menyetujui bukti yang ia ajukan sendiri.

### O.2 Perbaikan (UI saja; backend, RBAC, status, mekanisme pembayaran tidak berubah)
- Role `keuangan`: form unggah bukti transfer, bukti COD dan bukti pembayaran (evidence) disembunyikan di halaman detail order. (Super Admin dan semua peran pemesan tidak berubah.)
- Tanpa bukti: transfer/DP → "Bukti transfer belum tersedia…" (`finance-awaiting-proof`); COD → "Bukti pembayaran COD belum tersedia…" (`finance-awaiting-cod-proof`). Teks id/en/zh/ar.
- Dengan bukti dari pemesan: tombol "Lihat bukti transfer" (penampil terproteksi) + form Setujui/Tolak seperti sebelumnya. Verifikasi tidak bergantung pada upload oleh Keuangan.

### O.3 Bukti uji (klik nyata; angka dari log k4/k5)
| Skenario (role Keuangan) | Hasil desktop | Hasil mobile |
|---|---|---|
| A transfer tanpa bukti | form 0, galeri 0, foto 0, kirim 0, notice 1; Sales tetap melihat form (1/1/1/1) | sama |
| B COD tanpa bukti | form 0, notice COD 1; "Tandai Sudah Dibayar" → PATCH payment/cod 200 → `paid` (mobile) | sama |
| C bukti dari Sales | tombol Lihat bukti 1 → dialog menampilkan gambar → Tutup → Setujui → 200 → `paid` | sama |
| D bukti dari Sales → Tolak + alasan | 200, status `failed`, tanpa form unggah untuk Keuangan | sama |
| E DP terverifikasi → pelunasan pending tanpa bukti (bentuk D-122600165) | form 0, notice 1; Sales pada order yang sama tetap punya form | sama |
- Vitest 68 file / 533 tes lulus (tes baru: Keuangan tanpa form transfer/COD/evidence, notice, penampil bukti, peran pemesan tetap punya form); `vue-tsc --build` lolos; `git diff --check` bersih.
- Tidak diuji: Firefox/WebKit untuk perubahan ini, perangkat fisik, order hasil import, akun production.
- Catatan: tanpa bukti tidak ada objek verifikasi di server, sehingga panel Setujui/Tolak tidak dapat dibuat aktif; yang ditampilkan adalah penjelasan, bukan tombol mati.

### O.4 Deploy produksi `remed9-19252ae` (hanya SPA)
- Backup `/opt/primeclassy-go/backups/PRIMECLASSY-INTEGRATED-REMED9-20261222T022509Z` (dump DB lengkap, compose.yaml.pre, SHA256SUMS). Tidak ada perubahan skema/data/backend, restore terisolasi tidak diulang (NOT RUN, tidak relevan).
- Image tar sha256 `2140b8aedd1e2991…` diverifikasi di VPS; hanya container `spa` diganti + gateway restart. Total `paid_amount` sama (37.582.000,00); jumlah order naik 1122→1126 karena order nyata pengguna.
- Pasca-deploy `/`, `/login`, `/up`, `/api/v1/products`, `/sw.js`, `/config.js` = 200; aset memuat teks baru.
- Rollback: set tag SPA ke `remed8-428053c` di compose, lalu `docker compose -f deploy/compose.yaml -p primeclassy-go-prod up -d --no-deps spa`.
