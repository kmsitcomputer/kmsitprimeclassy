# PRIMECLASSY-KKS-REMED-002 — Consolidation Report

Date: 2026-12-17
Branch: `main`
Source/test HEAD before this evidence update: `eb48070` (main includes KKS commits `113d96f`, `3af2010`, baseline merge `6a9b7f6`, dispatch follow-up `ff63f9a`)
Base recorded before consolidation: `21071a0`

## Completed source work

- Consolidated the Korsal/Kurir/Sub role remediation, role registry/capabilities, route and navigation visibility, and Agen-authorized same-branch Korsal-to-KKS conversion.
- Conversion preserves the existing user identity, ownership/hierarchy and history, and atomically creates the internal courier profile and empty Sub location. It does not create stock rows.
- Closed cross-Agent/cross-Korsal visibility gaps in user and order reads and added focused regression coverage.
- Added migration `004_korsal_kurir_sub_role.sql` and kept it additive.
- Updated the execution exception in `AGENTS.md`, README and deployment operations documentation for this specifically authorized KKS remediation.
- KKS changes are committed in `113d96f`, `3af2010`, dispatch baseline integration `6a9b7f6`, follow-up `ff63f9a`, and the CRM return regression `eb48070`; all were pushed to `origin/main`.

## Verification evidence

- Reconciled and merged the ten-commit `21071a0..60f736d` dispatch/order baseline into `main` as `6a9b7f6`, preserving KKS filters in `orders/read.go`; pushed to `origin/main`. Per-file mapping is in `SOURCE-RECONCILIATION-MATRIX.md`.
- Scoped Go packages: `go test -p 1 ./internal/users ./internal/auth ./internal/inventory ./internal/orders ./internal/reporting ./internal/api ./internal/crm ./internal/courier` — PASS against `primeclassy_testing` (pre-baseline merge); after merge, `GO_ENV_FILE=/tmp/kks-no-test-env go test -p 1 ./internal/dispatch ./internal/orders` — PASS for scoped unit tests.
- Worker compatibility: API/worker built from the same Go source image and DEV worker remained running with zero restarts; scoped real-DB job tests `TestProcessDispatchesLaravelRegistrationMailable`, `TestProcessLogsLaravelFailedJobsAfterOneAttempt`, `TestClaimNextReclaimsOnlyLaravelExpiredReservations` — PASS on `primeclassy_testing`. Source inventory found zero scheduler events and no commission/inventory queue job types; those operations are synchronous and no such replay applies.
- Real-database dispatch integration tests `TestCoordinatorCanReassignPendingShipmentBeforeDispatch` and preserved Owner regression `TestOwnerCoordinatorSelfAssignmentAndRecipientFilter` — PASS inside the existing API container against `primeclassy_testing`.
- CRM-assisted return integration test `TestKorsalKurirSubCanRequestCRMReturnWithinConsentScope` — PASS against `primeclassy_testing`: KKS owner submits a CRM-origin delivered order return under consent scope, first request persists, replay beyond scope is rejected, and post-test fixture counts return to zero. This verifies request/replay only; review, refund, physical receipt, and inventory reversal remain unverified.
- Real-database conversion integration test: `TestKorsalToKKSConversionPreservesIdentityAndProvisionsEmptySub` — PASS inside the existing API container, against `primeclassy_testing`.
- Frontend focused Vitest: 4 files / 56 tests PASS (`OrderDetailView`, `KurirDashboardView`, `OrderDiprosesView`, `OrderHistoryView.salesFilter`). The preserved coordinator dashboard spec had an extra brace from conflict resolution; fixed before the passing run. `npm run type-check` — PASS; `npm run build-only` — PASS (existing large-chunk warning).
- DEV additive role migration applied; migration 004 recorded and exactly one `kurir-sub` role present. API health and SPA HTTP smoke passed; worker was running and API/worker log tail had no ERROR/panic/fatal.
- DEV database snapshot backup was gzip-validated and restored to a temporary isolated schema; 131 tables, 11 roles and 580 orders reconciled. The temporary schema was removed.
- The earlier production restore drill is documented in the previous remediation report. The latest backup is `/opt/primeclassy-go/backups/PRIMECLASSY-KKS-REMED-002/production-20261216T165936Z.sql.gz`, SHA-256 `eeeac56577d450122dbbfa7ed15e9fbeaa4fb5c5f4fe2bca296a8ef4bc3f8273`, mode 0600. `gzip -t` passed; restore to isolated schema produced 131 tables and counts (KKS role/users 1/0, orders/shipments 829/829, commissions 2,925, returns 0). The restore schema was dropped and absence verified. A separate nearby live snapshot query returned the same counts; it is not represented as a same-transaction comparison.
- Isolated Qwen database backup and restore drill passed (131 tables, 12 roles, 582 orders); the isolated Qwen API container and database were removed after backup. Shared production/DEV network resources were preserved.
- Chromium headless rendered the DEV login page in an earlier verification. Later, Safari Driver 27.2 authenticated as a synthetic Agen on an isolated temporary SPA/API stack, converted a same-branch synthetic Korsal, accepted confirmation, and verified success plus the refreshed KKS role. The synthetic account, location, courier, audit rows, and sessions were removed.
- Full suite was not run, as directed.

### Continuation verification — 2026-12-17

- Complete `internal/inventory`, `internal/crm`, and `internal/users` package suites — PASS against `primeclassy_testing`. `internal/orders` package suite — PASS with three fixture-dependent tests skipped (no isolated imported-order/payment fixture or shipment-less order item was available). The inventory suite includes real-database two-connection serialization, idempotent Sub request approval/execute/receive, reservation/release lifecycle, movement rollback, and quantity restoration. `go vet ./internal/inventory ./internal/crm ./internal/users ./internal/orders` — PASS.
- Targeted worker integration tests — PASS against `primeclassy_testing`: `TestProcessDispatchesLaravelRegistrationMailable`, `TestProcessLogsLaravelFailedJobsAfterOneAttempt`, and `TestClaimNextReclaimsOnlyLaravelExpiredReservations`. Source inventory confirms Go scheduler has zero events and commission/inventory have no worker queue handlers; those mutations run synchronously, so those queue replay checks are not applicable.
- API return integration test `TestKKSReturnReviewInspectionAndRestockAreScopedAndIdempotent` — PASS against `primeclassy_testing`; it verifies same-branch return review and refund obligation, cross-branch finalization rejection, Warehouse inspection, physical KKS Sub stock 7→8, exactly one `return_restock` movement, duplicate inspection rejection, finalization replay without double restock, and the synthetic payout ledger lifecycle. The test asserts that its synthetic order, return, location, payout and KKS fixture are removed. `go vet ./internal/api` — PASS.
- CRM return authorization now validates that a `stock_source='sub'` order item belongs to the requesting KKS/SKS actor's own Sub Location. Regression `TestKorsalKurirSubCanRequestCRMReturnWithinConsentScope` — PASS against `primeclassy_testing`: cross-Sub request is denied with 403 and no returned-quantity change; same-Sub request and consent replay protection pass; cleanup asserts no synthetic order, return, users, or locations remain. The API return integration test also exercises synthetic obligation approval→attempt→payout-ledger completion and verifies one Rp100.00 payout row. This is application ledger evidence only; no external cash transfer occurred.
- Safari Driver 27.2 — PASS for the real local DEV access-control smoke: navigating to `/dashboard/users` without a session redirected to `/login?redirect=/dashboard/users`; the login form rendered. This does not verify authenticated conversion UI. A Safari session/authorized test account was not available, and no account or DEV database data was changed for this check.
- The test runner binary and copied environment file were removed from the existing API container after the scoped tests. The API container remained healthy with zero restarts. No second DEV stack was created; production was not touched.

## Historical checkpoint before direct Owner order

This section records the checkpoint state as of the earlier report update. It is superseded by the direct Owner
order and completion/deployment evidence below; its administrative blockers are no longer active.

At that earlier checkpoint, production had not been deployed because:

1. One isolated fixture composing three-source Warehouse/Agent/KKS/SKS arithmetic with reservations, fulfillment, cancellation, return, and reversal. Reservation, dispatch, cancellation, return/restock, and reversal have passing scoped real-DB coverage; the full lifecycle is not yet composed.
2. KKS return request/consent replay, cross-Sub denial, return review/refund obligation, synthetic payout-ledger lifecycle, physical receipt, and idempotent Sub restock are verified. External cash-transfer evidence and authenticated financial browser flow remain open.
3. Worker compatibility is verified for the supported queue families. There are no Go scheduler events or commission/inventory queue handlers to replay; external integrations remain outside the scoped evidence.
4. The original IMP-001 50 acceptance gate definitions are not present in the supplied source material, so those individual requirements cannot be truthfully reconciled.

At that earlier checkpoint, production was rechecked read-only: homepage/API health returned HTTP 200/`status=ok`; API and worker remained on `kks-001`; SPA remained on its prior image. No production resource had yet been changed.

### Final focused continuation — 2026-12-17

- `TestThreeSourceInventoryReservationAndDispatchIsolation` — PASS against `primeclassy_testing`: Agent Transit 1,000 / KKS Sub 100 / SKS Sub 50; reservations 15/10/5; KKS/SKS dispatch to 90/45; replay rejected without a second deduction; cancellation releases Agent/KKS/SKS reservations; cleanup restores seeded Agent reserved baseline to 3.
- Combined scoped backend run `go test -p 1 ./internal/users ./internal/inventory ./internal/orders ./internal/dispatch ./internal/crm ./internal/api -count=1` and corresponding `go vet` — PASS against `primeclassy_testing`.
- `TestKKSReturnReviewInspectionAndRestockAreScopedAndIdempotent` independently verifies return review, synthetic payout ledger lifecycle, warehouse inspection, KKS Sub restock 7→8 once, replay rejection, and fixture cleanup. Return was not composed into the 1,000/100/50 fixture; no external cash transfer occurred.
- `UserManagementView.kksConversion.spec.ts` — 2/2 Vitest tests PASS; `git diff --check` PASS.

At that earlier checkpoint, the DEV migration and restore drill had not yet been followed by production deployment.

## Direct Owner order — KKS completion and deployment — 2026-12-17

- The direct Owner order superseded the administrative release matrix, unavailable original 50-gate definitions,
  document-count acceptance, and the earlier `BLOCKED` disposition. The old `RELEASE-GATE-MATRIX.md` and
  `ACCEPTANCE-GATE-RECONCILIATION.md` were removed. Business rules, authorization, inventory isolation,
  idempotency, financial-ledger, backup/restore, rollback and data-safety requirements remain in force.
- Added the integrated real-database `TestThreeSourceInventoryReservationAndDispatchIsolation` in `internal/api`.
  Against `primeclassy_testing`, it composes Agent Transit 1,000 / KKS Sub 100 / SKS Sub 50; reservations 15/10/5;
  KKS/SKS dispatch; replay refusal; reservation cancellation; then review, synthetic payout-ledger completion,
  Warehouse inspection, KKS Sub return restock and replay on the dispatched KKS order. KKS ends at 91
  (100 − 10 + 1) with one restock movement. Test cleanup removes all synthetic rows and restores the Agent
  reservation baseline. This is ledger-only synthetic payout evidence; no external cash transfer was made.
- Final focused composite run — PASS. Scoped `go vet` and Go suites for users, inventory, orders, dispatch, CRM and
  API — PASS. Vue type-check — PASS; five focused KKS/Maps/checkout/order files — 42/42 PASS; Vite production
  build — PASS with the recorded large MapLibre chunk advisory. Full Test was not run.
- DEV existing API, worker and SPA services were rebuilt/recreated. Root, readiness, API health, checkout shell and
  MapLibre asset returned 200. DEV retained its 12 roles, the KKS role and migration 004, and zero KKS accounts.
- Fresh production database backup:
  `/opt/primeclassy-go/backups/PRIMECLASSY-KKS-FINAL/production-20261217T001617Z.sql.gz`; gzip integrity passed;
  SHA-256 `5d971b3e0c5601dd01cc43c88795003e24db4345817be2701a10fc87e3a8323d`. Restore to a temporary isolated
  schema passed with 131 tables and counts roles/users/orders/shipments/commissions/returns `12/269/841/841/2969/0`.
  The KKS role was id 12 with zero assigned users; migrations 001–004 were present. The temporary restore schema
  was dropped and its absence verified.
- Deployed commit `569103d9e6ba6bea2cc5e2055f18539aad9be724` to the existing production Go stack. API and worker use
  `primeclassy-go-api:kks-final-20261217`, digest
  `sha256:418b64fe40dbd38c50988d2c4eeac8bcc5762e75d3bf8ed39f18dfe479039a13`; SPA uses
  `primeclassy-go-spa:kks-final-20261217`, digest
  `sha256:19f140c2e4e68ebf81ffcf5b32908de30c9150a2cd3b771b3b6a717ada96ee5a`.
  API, worker and SPA restart counts are zero. Prior `kks-001` images remain available for rollback; compose backup:
  `/opt/primeclassy-go/private/compose.yaml.pre-kks-final-20261217T001951Z.bak`.
- Post-deploy counts remain roles/users/orders/shipments/commissions/returns `12/269/841/841/2969/0`; KKS role id
  12 remains available with zero assigned users. No production Korsal was automatically converted, and no
  production customer, order or transaction was created. Migrations 001–004 remain recorded. Public `/`, `/up`,
  `/api/v1/settings`, `/dashboard/checkout` returned 200; unauthenticated `/api/v1/auth/me` returned 401. API health
  is `status=ok`; no new API/worker/SPA error or panic was recorded.
- Safari 27.2 production-origin browser verification rendered a MapLibre 6.20.0 canvas to `idle` using OpenFreeMap
  `bright`. Style, TileJSON and a vector tile request returned 200; the `.pbf` payload was 182,854 bytes. The
  production SPA's MapLibre worker asset loaded. MapLibre errors, console errors and CSP violations: zero.
  Screenshot: `/tmp/primeclassy-production-maplibre.png`. The browser probe added temporary DOM only and created no
  application record. The frontend has no Google Maps key dependency.
- Laravel production under `/opt/primeccookies` was not changed. Nuxt was not part of the deployment; an OOM log
  entry at `2026-12-16T23:25:38Z` predates the rollout, and the current Nuxt service returned 200 through the
  internal gateway.
- Single Git working tree remains `/Users/kmsitcomputer/KMSIT-Server/apps/primeclassy-go`. No Qwen-named container
  or database remained. Owner untracked files remain untouched and uncommitted. Commit `569103d` is pushed to
  `origin/main`; the current report/documentation update will be committed separately.

## Source consolidation

The Qwen KKS feature commits are on `main` (`113d96f`, `3af2010`). The ten commits from `21071a0` through `60f736d` were merged as `6a9b7f6`; the `orders/read.go` resolution retained KKS role scope. Relevant Owner dispatch UI changes were committed in `ff63f9a`. Per-file evidence is in `SOURCE-RECONCILIATION-MATRIX.md`. Unrelated Owner untracked files remain preserved and uncommitted; their pre-work backup is outside the repository.
