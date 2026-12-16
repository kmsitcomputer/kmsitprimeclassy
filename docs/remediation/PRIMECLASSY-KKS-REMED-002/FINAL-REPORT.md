# PRIMECLASSY-KKS-REMED-002 — Consolidation Report

Date: 2026-12-16
Branch: `main`
Current main after baseline integration: `6a9b7f6` (KKS implementation commits `113d96f`, `3af2010`; report commit `0c6e6de`)
Base recorded before consolidation: `21071a0`

## Completed source work

- Consolidated the Korsal/Kurir/Sub role remediation, role registry/capabilities, route and navigation visibility, and Agen-authorized same-branch Korsal-to-KKS conversion.
- Conversion preserves the existing user identity, ownership/hierarchy and history, and atomically creates the internal courier profile and empty Sub location. It does not create stock rows.
- Closed cross-Agent/cross-Korsal visibility gaps in user and order reads and added focused regression coverage.
- Added migration `004_korsal_kurir_sub_role.sql` and kept it additive.
- Updated the execution exception in `AGENTS.md`, README and deployment operations documentation for this specifically authorized KKS remediation.
- Changes are committed as `113d96f` and `3af2010`, and pushed to `origin/main`.

## Verification evidence

- Reconciled and merged the ten-commit `21071a0..60f736d` dispatch/order baseline into `main` as `6a9b7f6`, preserving KKS filters in `orders/read.go`; pushed to `origin/main`. Per-file mapping is in `SOURCE-RECONCILIATION-MATRIX.md`.
- Scoped Go packages: `go test -p 1 ./internal/users ./internal/auth ./internal/inventory ./internal/orders ./internal/reporting ./internal/api ./internal/crm ./internal/courier` — PASS against `primeclassy_testing` (pre-baseline merge); after merge, `GO_ENV_FILE=/tmp/kks-no-test-env go test -p 1 ./internal/dispatch ./internal/orders` — PASS for scoped unit tests.
- Worker compatibility: API/worker built from the same Go source image and DEV worker remained running with zero restarts; scoped real-DB job tests `TestProcessDispatchesLaravelRegistrationMailable`, `TestProcessLogsLaravelFailedJobsAfterOneAttempt`, `TestClaimNextReclaimsOnlyLaravelExpiredReservations` — PASS on `primeclassy_testing`. Broader scheduler/commission/inventory queue replay remains outside this evidence.
- Real-database dispatch integration tests `TestCoordinatorCanReassignPendingShipmentBeforeDispatch` and preserved Owner regression `TestOwnerCoordinatorSelfAssignmentAndRecipientFilter` — PASS inside the existing API container against `primeclassy_testing`.
- Real-database conversion integration test: `TestKorsalToKKSConversionPreservesIdentityAndProvisionsEmptySub` — PASS inside the existing API container, against `primeclassy_testing`.
- Frontend focused Vitest: 4 files / 56 tests PASS (`OrderDetailView`, `KurirDashboardView`, `OrderDiprosesView`, `OrderHistoryView.salesFilter`). The preserved coordinator dashboard spec had an extra brace from conflict resolution; fixed before the passing run. `npm run type-check` — PASS; `npm run build-only` — PASS (existing large-chunk warning).
- DEV additive role migration applied; migration 004 recorded and exactly one `kurir-sub` role present. API health and SPA HTTP smoke passed; worker was running and API/worker log tail had no ERROR/panic/fatal.
- DEV database snapshot backup was gzip-validated and restored to a temporary isolated schema; 131 tables, 11 roles and 580 orders reconciled. The temporary schema was removed.
- Production backup was gzip-validated and restored to a temporary isolated schema; 131 tables reconciled, then the temporary schema was removed. The dump snapshot held 824 orders / 824 shipments / 2,909 commissions; the separately sampled live production database held 826 / 826 / 2,915. This delta is consistent with snapshot timing/concurrent production writes and means the restore drill does not establish same-instant live row-count equality.
- Isolated Qwen database backup and restore drill passed (131 tables, 12 roles, 582 orders); the isolated Qwen API container and database were removed after backup. Shared production/DEV network resources were preserved.
- Chromium headless rendered the DEV login page. Authenticated browser verification of the user-management conversion flow was not performed.
- Full suite was not run, as directed.

## Remaining release gates / blockers

Production was **not deployed**. The owner order requires all mandatory gates to pass first. These remain unverified:

1. Authenticated browser verification of Agen role conversion, visible action, and resulting user-management state.
2. Inventory reconciliation across all three sources (Warehouse, Agent, Sub) for the affected scope.
3. Independent reproduced verification for returns, reservation lifecycle and reversal paths.
4. Worker compatibility evidence for the final consolidated source.
5. A same-time production snapshot/reconciliation window if exact live row-count equality is required. The backup itself is valid, but live data changed between the snapshot and count sample.

Do not treat the DEV migration or the production restore drill as production deployment approval evidence. Production remains unchanged by this assignment.

## Source consolidation caveat

The Qwen KKS feature delta was consolidated onto `main`, but the source comparison also found ten commits between `21071a0` and the Qwen KKS base `60f736d` that are not ancestors of this `main`. Those commits include dispatch/courier workflow, sales-name order filtering, reschedule capability, frontend assets, tests, and historical-order remediation files. Several overlap with Owner working-tree changes that remain dirty and untracked. They were not wholesale merged because doing so could overwrite or stage Owner changes. The original branch/history is retained for safe integration; this report does not claim those ten commits are consolidated into `main`.

## Preserved owner state and cleanup

Owner changes present before the remediation were archived outside the repository before work began and left in the working tree; no broad reset/clean was used. The Qwen worktree and stale/prunable worktree entries were removed using Git worktree commands. The isolated Qwen application container and isolated DB were removed only after a successful backup/restore drill. Confirm final status and service health after cleanup before treating the environment cleanup as closed.

## DEV resynchronization after source merge

- Build/recreate: `docker compose build api worker spa` then `docker compose up -d --no-deps --force-recreate api worker spa` from the canonical main working tree at source HEAD `ff63f9a`.
- API: `/healthz` returned `status=ok`, `database=ok`; `/up` returned 200.
- SPA: `http://primeclassy-go-local.kmsit.localhost/` returned HTTP 200.
- API, worker and SPA containers running; restart count 0 at inspection. API/worker log tail contained no ERROR/panic/fatal.
- Image digests: API `ec79f9ac60c308dcbe148d30df97fc428999c02a216a1e61246050fe967407d0`; worker `13851d128dd1c593bfeaef9f5a1083e06a6db1b493773627a4d077fac2dd48b5`; SPA `ecea9986a92f18f0307cb5cfdc3b3cbdc4f935823774dea31afa42b4e79dff6`.
- No new migration was required; DEV already recorded KKS migration 004 and the KKS role before this rebuild. No database reset/seed was run.
- DEV uses the canonical local working tree build context, which still contains Owner untracked files; those files were not staged or deleted. Container contents are therefore traceable to the main HEAD plus that preserved local build context, not a claim that the build was from a clean checkout.
