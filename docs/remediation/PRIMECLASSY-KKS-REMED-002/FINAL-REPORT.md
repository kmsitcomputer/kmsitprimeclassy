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

## Remaining release gates / blockers

Production was **not deployed** because these conditions in the owner order remain incomplete:

1. One isolated fixture composing three-source Warehouse/Agent/KKS/SKS arithmetic with reservations, fulfillment, cancellation, return, and reversal. Reservation, dispatch, cancellation, return/restock, and reversal have passing scoped real-DB coverage; the full lifecycle is not yet composed.
2. KKS return request/consent replay, cross-Sub denial, return review/refund obligation, synthetic payout-ledger lifecycle, physical receipt, and idempotent Sub restock are verified. External cash-transfer evidence and authenticated financial browser flow remain open.
3. Worker compatibility is verified for the supported queue families. There are no Go scheduler events or commission/inventory queue handlers to replay; external integrations remain outside the scoped evidence.
4. The original IMP-001 50 acceptance gate definitions are not present in the supplied source material, so those individual requirements cannot be truthfully reconciled.

Production was rechecked read-only on 2026-12-17: homepage/API health returned HTTP 200/`status=ok`; API and worker remained `primeclassy-go-api:kks-001` digest `46bfcb18f4df5fae94f94a80c1fb108eaf8a52fff2ae3df92498b9f9c378cd17`; SPA remained `primeclassy-go-spa:kks-001` digest `6eb674eb3e666009b9fa25abca29cabb38c6f6712ef069ad29645e254bf5f0da`; all restart counts were zero. Image metadata did not expose a source revision. No production resource was changed by this assignment.

### Final focused continuation — 2026-12-17

- `TestThreeSourceInventoryReservationAndDispatchIsolation` — PASS against `primeclassy_testing`: Agent Transit 1,000 / KKS Sub 100 / SKS Sub 50; reservations 15/10/5; KKS/SKS dispatch to 90/45; replay rejected without a second deduction; cancellation releases Agent/KKS/SKS reservations; cleanup restores seeded Agent reserved baseline to 3.
- Combined scoped backend run `go test -p 1 ./internal/users ./internal/inventory ./internal/orders ./internal/dispatch ./internal/crm ./internal/api -count=1` and corresponding `go vet` — PASS against `primeclassy_testing`.
- `TestKKSReturnReviewInspectionAndRestockAreScopedAndIdempotent` independently verifies return review, synthetic payout ledger lifecycle, warehouse inspection, KKS Sub restock 7→8 once, replay rejection, and fixture cleanup. Return was not composed into the 1,000/100/50 fixture; no external cash transfer occurred.
- `UserManagementView.kksConversion.spec.ts` — 2/2 Vitest tests PASS; `git diff --check` PASS.

Do not treat the DEV migration or the production restore drill as production deployment approval evidence. Production remains unchanged by this assignment.

## Source consolidation

The Qwen KKS feature commits are on `main` (`113d96f`, `3af2010`). The ten commits from `21071a0` through `60f736d` were merged as `6a9b7f6`; the `orders/read.go` resolution retained KKS role scope. Relevant Owner dispatch UI changes were committed in `ff63f9a`. Per-file evidence is in `SOURCE-RECONCILIATION-MATRIX.md`. Unrelated Owner untracked files remain preserved and uncommitted; their pre-work backup is outside the repository.
