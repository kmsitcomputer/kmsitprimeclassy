# KKS REMED-002 Release Gate Matrix

| Gate | Result | Evidence / remaining work |
|---|---|---|
| Role mapping, conversion API/service, same-branch authorization | PASS | Commits `113d96f`, `3af2010`; scoped tests |
| Cross-Agent and cross-Korsal object scope | PASS | User/order query fixes and regression tests |
| Additive migration | PASS | Migration 004 applied in DEV; recorded in Go migration table |
| Scoped backend tests | PASS | Re-run against `primeclassy_testing`: complete `internal/inventory`, `internal/crm`, and `internal/users` package suites; `internal/orders` passed with three fixture-dependent skips; scoped `go vet` for all four packages; and three targeted worker queue integration tests |
| Conversion persistence integration | PASS | Real DB integration test in existing API container, `primeclassy_testing` |
| Frontend static validation/build | PASS | `npm run type-check`, `npm run build-only`, plus 4 focused Vitest files / 56 tests PASS after merge |
| DEV deploy and health smoke | PASS | API `/healthz`, `/up`, SPA HTTP 200, worker running |
| DEV database backup/restore drill | PASS | Isolated restore; 131 tables, 11 roles, 580 orders; temp DB removed |
| Production backup/restore drill | PASS | Fresh checksum/gzip-validated backup restored to isolated schema with 131 tables; schema removed afterward |
| Authenticated browser conversion flow | PARTIAL | Safari Driver 27.2 opened real local DEV `/dashboard/users`; anonymous navigation redirected to `/login?redirect=/dashboard/users` and rendered login. Authenticated role conversion was not run because no test credentials/session are available; no DEV account or database was altered |
| Three-source inventory reconciliation | NOT RUN | No complete Warehouse/Agent/Sub scope accounting evidence |
| KKS CRM-assisted return request/replay and cross-Sub scope | PASS | Synthetic `primeclassy_testing` DB CRM integration verifies same-Sub KKS request, foreign-Sub denial without changing returned quantity, consent replay rejection and fixture cleanup |
| Return review/refund obligation, payout ledger, physical receipt and idempotent Sub restock | PARTIAL | Real-DB API test verifies review, refund obligation approval→attempt→payout ledger, wrong-branch denial, Warehouse inspection, Sub stock 7→8, one movement, duplicate inspection rejection and finalization replay. No real cash transfer was performed; authenticated financial browser and external payout evidence remain open |
| Final worker compatibility verification | PASS | Worker/API share source image and DEV worker is healthy. Three supported queue integration tests pass. Go scheduler has zero registered events; commission/inventory have no worker queue handlers and run synchronously |
| Production deployment | BLOCKED | Combined three-source stock accounting, authenticated conversion/browser flow, external payout evidence, and unavailable original gate definitions remain open; production not mutated |
| Full test suite | NOT RUN BY INSTRUCTION | Owner explicitly excluded Full Test |

Gate reconciliation: see `ACCEPTANCE-GATE-RECONCILIATION.md` (R01–R40 plus exact limitation on unavailable original 50 gate definitions).

DEV resynchronization after `60f736d` merge completed from main HEAD `ff63f9a`: API database readiness and `/up` passed, SPA returned 200, and API/worker/SPA had zero restarts at inspection. See `FINAL-REPORT.md` for image digests and the preserved working-tree build-context note.
