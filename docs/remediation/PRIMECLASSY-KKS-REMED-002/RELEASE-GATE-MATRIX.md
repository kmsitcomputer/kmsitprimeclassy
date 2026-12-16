# KKS REMED-002 Release Gate Matrix

| Gate | Result | Evidence / remaining work |
|---|---|---|
| Role mapping, conversion API/service, same-branch authorization | PASS | Commits `113d96f`, `3af2010`; scoped tests |
| Cross-Agent and cross-Korsal object scope | PASS | User/order query fixes and regression tests |
| Additive migration | PASS | Migration 004 applied in DEV; recorded in Go migration table |
| Scoped backend tests | PASS | Users/auth/inventory/orders/reporting/API/CRM/courier packages on `primeclassy_testing`; after baseline merge dispatch/orders unit and dispatch DB integration tests passed |
| Conversion persistence integration | PASS | Real DB integration test in existing API container, `primeclassy_testing` |
| Frontend static validation/build | PASS | `npm run type-check`, `npm run build-only`, plus 4 focused Vitest files / 56 tests PASS after merge |
| DEV deploy and health smoke | PASS | API `/healthz`, `/up`, SPA HTTP 200, worker running |
| DEV database backup/restore drill | PASS | Isolated restore; 131 tables, 11 roles, 580 orders; temp DB removed |
| Production backup/restore drill | PARTIAL | Valid gzip restore, 131 tables; snapshot/live sampled counts differ because samples were not simultaneous |
| Authenticated browser conversion flow | NOT RUN | Only unauthenticated DEV login page rendered |
| Three-source inventory reconciliation | NOT RUN | No complete Warehouse/Agent/Sub scope accounting evidence |
| Returns/reservation/reversal independent repro | NOT RUN | Required evidence not produced |
| Final worker compatibility verification | NOT RUN | Existing worker was healthy, but final source compatibility evidence incomplete |
| Production deployment | BLOCKED | Required gates above remain open; production not mutated |
| Full test suite | NOT RUN BY INSTRUCTION | Owner explicitly excluded Full Test |

Gate reconciliation: see `ACCEPTANCE-GATE-RECONCILIATION.md` (R01–R40 plus exact limitation on unavailable original 50 gate definitions).

DEV resynchronization after `60f736d` merge completed from main HEAD `ff63f9a`: API database readiness and `/up` passed, SPA returned 200, and API/worker/SPA had zero restarts at inspection. See `FINAL-REPORT.md` for image digests and the preserved working-tree build-context note.
