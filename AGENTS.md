# AGENTS.md — Prime Classy AI / Developer Governance

Operating contract for every AI coding/review agent and every human developer working in this repository. Keep it practical; the system itself is described in the authoritative docs below.

## 1. Authoritative documentation (read before changing anything)

| Doc | Purpose |
|---|---|
| [README.md](README.md) | Entry point: stack, layout, setup, commands, indeks dokumen kanonis |
| [docs/01-PROJECT-OVERVIEW.md](docs/01-PROJECT-OVERVIEW.md) | Identitas sistem, stack, struktur repo, status implementasi |
| [docs/05-BUSINESS-RULES.md](docs/05-BUSINESS-RULES.md) | Locked business invariants and the authority matrix |
| [docs/02-SYSTEM-ARCHITECTURE.md](docs/02-SYSTEM-ARCHITECTURE.md) | Technical architecture, services, locking, idempotency |
| [docs/13-DEPLOYMENT-OPERATIONS.md](docs/13-DEPLOYMENT-OPERATIONS.md) | DEV / TEST / PRODUCTION runbook |
| [docs/14-TESTING-STATUS.md](docs/14-TESTING-STATUS.md) | Test harness, lock, agent testing policy |

Historical specs, checkpoints, audits and reports were removed from the working tree on purpose. **Git history is the archive** (`git log -- docs/`). Do not resurrect a historical decision just because an old file said so.

## 0. ACTIVE MANDATES — IMP-010 and IMPORT-IMP-001…007

**Owner decision, final and standing:** IMP-010 finalizes PrimeClassy as a Go-only backend with the Vue/Nuxt
frontend, preserving the existing features, business rules, security controls and integrations. The active Go
source and verified API contract govern the final repository. Historical Laravel source in Git history or the
external backup is archival reference only and is not a runtime dependency. REM-11’s 19 Historical POS/report-registry
routes are explicitly excluded.

**Owner decision, final and standing for transaction import:** IMPORT-IMP-001 through IMPORT-IMP-007 and their
54 checkpoints are one unified, continuous implementation scope. Checkpoints are acceptance/evidence tracking,
not coding gates. Implement across IMPs in dependency-aware order; do not wait for checkpoint PASS, IMP completion,
separate review, or inter-IMP approval before continuing. Perform integration and scoped verification across the
completed scope, remediate technical findings in the same assignment, and provide one final implementation report
and the specified review ZIP when deliverables are actually complete. This changes execution workflow only; it
does not alter approved requirements, business rules, architecture/template/mockup locks, test isolation, owner-
controlled testing, user-acceptance boundaries, feature activation controls, or production/deployment safety.

**Owner decision, 2026-12-17 — KKS completion and deployment:** The direct Owner order in the current session
authorizes finishing the Korsal Kurir Sub (KKS) implementation, deploying it to the existing DEV and production
stacks, and shipping the already-committed MapLibre/OpenFreeMap replacement together. This order supersedes the
older KKS administrative gate matrix, unavailable original acceptance definitions, document-count requirements,
and prior “BLOCKED” disposition. Do not stop for those documentary gates. Preserve and test real technical,
authorization, inventory, financial-ledger, backup/restore, rollback, and data-reconciliation safeguards. Do not
invent business rules, create production test data, or mutate Laravel production. Full Test remains Owner-only.

What this mandate changes:

- **No administrative stop-gates.** Do not pause for review checkpoints, stage gates, "package assignment",
  reviewer sign-off, or re-confirmation of a technical choice. A finding is fixed directly, with a test and a
  commit, and work continues.
- For IMPORT-IMP-001…007, checkpoints and IMP boundaries are not administrative execution gates; retain them as
  coverage and acceptance tracking only. Do not create seven separate implementation rounds or 54 gated tasks.
- **No asking the Owner to choose between implementation options.** Read the reference implementation and do what
  it does. Escalate only for (a) an action outside the authorisations below, or (b) a business decision that
  genuinely cannot be derived from the existing system.
- **Testing is scoped during migration.** Run the tests covering each changed area. A full regression sweep is
  required only at final acceptance, not after every change.
- **Reviewed-by-doing.** The agent performs its own diff review (AGENTS.md §6) on every change. Independence is
  not a gate that blocks progress.

What this mandate does NOT change — these remain absolute:

- Production deployment remains prohibited by default. The current direct Owner order authorizes DEV and production
  deployment for KKS completion and the MapLibre/OpenFreeMap change, subject to current backup, restore,
  verification, rollback and reconciliation safeguards. The Owner's 2026-12-17 KKS Maps addendum authorizes read-only inspection
  of Laravel production at `/opt/primeccookies` and browser/network checks on `https://primeccookies.com`; it does
  not authorize Laravel source/config/database/container mutation. The Owner's later explicit request authorizes
  replacing Google Maps with the NKA-DMS MapLibre/OpenFreeMap pattern as part of the existing KKS Maps scope. The
  verified Vite change may accompany that same KKS deployment after DEV verification and the backup/restore/rollback
  preflight in §9–10 pass. It does not authorize Laravel production mutation or an unrelated deployment. No
  destructive operation outside the isolated test environment (§9, §10).
- Production data stays authoritative; never migrate, wipe or backfill production (§9).
- The locked business rules in [docs/05-BUSINESS-RULES.md](docs/05-BUSINESS-RULES.md) are implemented, never
  redefined. Verified Laravel compatibility behavior was the migration specification; the Go contract now governs.
- Security is never weakened to make a response easier to match (§6).

**Sequencing rule:** parity and required Go worker/service verification precede source/runtime cleanup. The final
route matrix target is 375 GO routes; REM-11 remains excluded. Keep the active repository Go-only and do not
reintroduce Laravel source, Composer dependencies, PHP runtime services or old deployment tooling.

### Import Transaksi actor decision (Owner, 2026-11-25)

Only `super_admin`, `agen`, and `admin` may use Import Transaksi (XLSX or Google Sheets). Scope follows existing RBAC: Super Admin on authorized branches, Agent on own branch, Admin on assigned branch. This supersedes prior Import Transaksi role language only; it does not alter ordinary checkout, payment verification, or any unrelated module permission. Enforce at frontend visibility, routes, service authorization, workers, and all API object scopes.

## 2. Authority order

When sources disagree, use this order:

1. The IMP-010 mandate above, and explicit Human decisions.
2. The authoritative docs above (once consistent with source).
3. The active Go source, database schema, verified API contract and observed local runtime behaviour. Historical
   Laravel source in Git history/backups may be consulted only to confirm compatibility contracts.
4. Anything in Git history.

**Source reality wins over stale documentation.** If you find the docs wrong, fix the docs in the same change (or flag it) — never "fix" source to match an outdated sentence. If you find source that contradicts a locked business rule in `docs/05-BUSINESS-RULES.md`, stop and report it instead of silently choosing.

## 3. Roles in the workflow

- **Architect / documentation owner** — owns locked business rules, package scope, orchestration and the Markdown docs; decides whether a finding is in scope.
- **Implementer** — implements an authorized package; follows this file, the docs and the active checkpoint.
- **Independent reviewer + direct fixer** — reviews the completed diff against its baseline. A real in-scope finding is fixed directly (with tests and a commit) — no review → handoff → remediation loops for ordinary findings.
- **Specialist verifier (optional)** — focused concurrency / security / database / diff verification when materially useful. Not a mandatory gate unless the Human asks.

## 4. RECON ONCE and the anti-loop rule

- At the start of a session: read this file and the relevant authoritative docs; run `git status`, `git branch --show-current`, `git rev-parse HEAD`; inspect only the source/tests you need and build a file map **once**.
- Do not re-read the whole repository. Re-open only files needed by the current change or a newly discovered dependency.
- A finding that has already been independently reproduced is not re-debated: inspect the concrete path → implement a bounded fix → add a regression → run the focused test → mark it addressed → move on. Do not repeatedly refactor working code.
- Migrate the assigned area completely; do not invent features Laravel does not have. Within an area, port
  everything the reference does — a half-ported domain is not "in scope".

## 5. Scope discipline

- Do not opportunistically redesign unrelated modules; do not implement future ideas unless required to make the active change correct.
- Preserve backward compatibility unless the Human explicitly changes it.
- A real but out-of-scope finding is recorded as technical debt with concrete evidence (file, behaviour), not silently fixed.
- Never special-case a single production order/user/ID when the real issue is a domain rule.
- **Bounded defect handling:** a concrete runtime defect found during UAT is fixed in source (never only in a built artifact), with the smallest change, a regression/verification, and its own commit. It does not authorize roadmap recon or new features.
- The IMP-010 mandate (§0) authorized migration and final local consolidation. New features beyond the verified
  PrimeClassy contract still require an explicit Human change request.

## 6. Diff-first review

Review the diff against the stated baseline, not just the last commit. At least check: authorization / IDOR / role scope; financial-data exposure; inventory source and lock ordering; delivery/fulfilment state transitions; idempotency (including replay after state changes); invoice grouping vs Order-level payment truth; historical-data compatibility; migration safety; API ↔ frontend contract; report scoping; realistic failure and concurrency paths; accidental future-scope leakage. Passing tests alone never makes a change production-ready.

## 7. Testing requirements

- Every behaviour change gets the smallest meaningful regression test. Use real-database tests for persistence, locking, policy, migration and concurrency behaviour — do not replace a DB/lock defect with mocks.
- The 375-route IMP-010 matrix and differential evidence were verified before removal of the Laravel runtime. For
  post-consolidation changes, use Go contract/regression tests and compare response plus database effects against
  the checked-in verified contract fixtures; PHP/Laravel is not a runtime test dependency.
- Run focused tests while iterating, then the **scoped backend tests for every changed area** (0 failures) plus the
  relevant differential harness before committing. Frontend changes: `npm run type-check` and
  `npm run build-only`. Then `git diff --check`. During IMP-010 this is a per-unit gate, not a per-package review
  gate (§0); the full sweep happens at final acceptance.
- **The full backend suite (Full Test) is not a review or release requirement** (Owner decision, 2026-11-02). The Owner may run it at their discretion; scoped tests covering every changed area are the required evidence.
- Distinguish pre-existing noise (e.g. the CLI "OPcache already loaded" / `mbstring` warnings) from new failures. Record exact commands and results in the checkpoint.
- Current Go/frontend test commands, test database lock policy and latest evidence are in [docs/14-TESTING-STATUS.md](docs/14-TESTING-STATUS.md). Never run two runners on one database.
- Tests run only against a database whose name contains `_test`/`_testing` (`primeclassy_testing`); the bootstrap refuses anything else. Never point tests at DEV or production data.

## 8. Context compaction / checkpoint protocol

Before context pressure, auto-compact, model switch or hand-off, write a checkpoint (a temporary `docs/*-CHECKPOINT.md` on the working branch, removed or folded into the authoritative docs when the work closes) containing: objective and active phase; branch and HEAD; locked decisions; files read / modified; migrations; progress; commands + exact results; open findings and risks; production state; constraints; **EXACT NEXT ACTION**. This is continuity bookkeeping only, never an execution gate. After resuming, read it and continue from EXACT NEXT ACTION — do not restart RECON or repeat finished work.

## 9. Database and production-data safety

Production data is authoritative.

- Prefer additive migrations. Use expand → migrate/backfill → verify → constrain/contract for schema/data transitions. Make data migrations idempotent or safely retryable.
- **Never** run `migrate:fresh`, `db:wipe`, truncate, blanket delete or any destructive reset on production. Never disable FK checks to force a migration.
- Never silently remap historical identities, referrals, ownership, financial records or inventory. Never guess an owner/user mapping.
- Destructive schema/data changes need explicit Human approval before execution.
- Audit row counts, FK/orphans, business invariants and historical defaults before and after a migration. Back up the production database and relevant runtime data **before** any production migration — a backup is not optional.
- DEV cleanup tools (for example `primeclassy:reset-dev-transactions`) are not production procedures.

## 10. Production deployment safety

- Production is not a playground and is not a Git working tree unless explicitly verified.
- **Never copy the DEV `.env`, DEV credentials or DEV uploads to production.** Preserve production `.env`, uploads, private credentials, sessions, logs, runtime caches and installed-lock state.
- **No production mutation (deploy, migrate, cache, data) without explicit Human authorization for that step.** The
  Owner's `PRIMECLASSY-KORSAL-KURIR-SUB-REMED-002` is current explicit authorization for this KKS scope only; each
  action must still meet the applicable preflight, backup, restore, and rollback requirements. The 2026-12-17 KKS
  Maps addendum authorizes read-only inspection of production Laravel and browser/network verification on the live
  domain. The later Google-to-MapLibre/OpenFreeMap request changes the provider within that same scoped KKS Maps
  deployment; the Vite implementation must pass DEV verification and the existing backup/restore/rollback
  preflight. Production Laravel remains read-only. Approval does not carry over to unrelated work.
- Use dry-runs / whitelists when production holds local/runtime differences. Keep maintenance mode on during incompatible code/schema transition windows. Verify migrations Pending before and Ran after. Reconcile data before bringing the app fully live.
- **Production remains outside this local Go-only worktree.** Do not change the live VPS, its current routing bridge,
  DNS, database or storage during ordinary repository cleanup. The scoped KKS deployment authorized by REMED-002
  is permitted after current preflight. This repository no longer contains the Laravel bridge or a production sync
  script; any other production cutover requires a separate explicit mandate and current preflight. Production
  Laravel inspection and live browser/network checks are read-only; Laravel code, configuration, database and
  containers must not be changed. The Google-to-MapLibre/OpenFreeMap implementation may ship only in the same
  scoped KKS deployment after its required DEV verification and production preflight.

## 11. Concurrency and inventory invariants

Any path touching Agent or Sub inventory must preserve the established lock and source invariants (details in [docs/02-SYSTEM-ARCHITECTURE.md](docs/02-SYSTEM-ARCHITECTURE.md)):

- Sub domain order: `WarehouseSubLocation` parent → Sub `WarehouseStock` targets → Sub reservation rows.
- Multi-target Agent capacity uses the shared canonical target ordering (`StockService::canonicalReservationTargets`). Do not introduce a second ordering vocabulary.
- Stock-request paths take Order → Stock Request → inventory. Status/sum reconciliation under a lock uses locking reads, not plain `sum()` (REPEATABLE READ snapshot).
- Never trust a client-provided stock source or location; server-side domain resolution is canonical.
- Do not "fix" a deadlock with sleeps or by swallowing 1213; fix the ordering and add a deterministic two-connection regression.

## 12. Preserved package invariants

Packages A, B and C are implemented; A and B are closed in production. Their invariants in [docs/05-BUSINESS-RULES.md](docs/05-BUSINESS-RULES.md) (12 roles after ODL-KKS-001, Sub ownership and stock source, reservation lifecycle, self-delivery, delivery verification, Order-level payment truth, operational vs financial projections, SC-03 Admin-only add-line) must not change without Human business approval.

## 13. Review and remediation workflow

**During IMP-010 this section does not block progress** (see §0). The practical loop is:

1. Implement the change; run the scoped validation for the touched area (focused tests; frontend type-check/build
   when the frontend changed).
2. Self-review diff-first against §6 and fix findings directly, with a regression test and a commit.
3. Continue to the next unit. Do not hand off to a reviewer or wait for assignment.

The independent-reviewer and stage-gate steps below apply to new feature packages delivered **after** IMP-010
completes, not to the migration itself:

1. The implementer finishes the package, runs the scoped validation (focused tests for every changed area, frontend type-check/build) and records the baseline and HEAD.
2. An independent reviewer reviews diff-first and reports evidence-backed findings (BLOCKER / MAJOR / MINOR).
3. The Human assigns findings for one coordinated remediation pass; the remediation agent fixes only those findings, adds regressions, re-runs the focused and scoped suites, commits, and stops.
4. A specialist verifier may re-check the remediation. The reviewer does not review its own remediation.
5. Manual DEV UAT → Human Stage Gate → only then production preflight, backup, deployment, migration, reconciliation, smoke test.

## 14. Git discipline

- One coherent branch per package; commit logical units with descriptive messages; do not rewrite published history without Human approval.
- Before final review the working tree must be clean and the baseline/HEAD identified.
- Never commit secrets, `.env`, credentials, database dumps or runtime files. Back-ups live outside the repository.
- Do not merge `main`, push, deploy or touch production unless the Human asked for that step.
