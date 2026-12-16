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
| Authenticated browser conversion flow | PASS | Safari Driver 27.2 authenticated as a synthetic Agen on an isolated temporary SPA/API stack, converted a same-branch synthetic Korsal, confirmed success and refreshed KKS role; synthetic account/location/courier/audit/session data cleaned |
| Three-source inventory reservation/dispatch/cancellation | PASS, COMPOSITE ACCEPTANCE PARTIAL | `TestThreeSourceInventoryReservationAndDispatchIsolation` verifies Agent Transit 1,000 / KKS Sub 100 / SKS Sub 50, reserves 15/10/5, dispatches KKS/SKS to 90/45, rejects replay, releases all three source reservations on cancellation and restores fixture state. Return inspection/restock/replay and cancellation reversal pass in independent real-DB tests; they are not yet composed into this same fixture |
| KKS CRM-assisted return request/replay and cross-Sub scope | PASS | Synthetic `primeclassy_testing` DB CRM integration verifies same-Sub KKS request, foreign-Sub denial without changing returned quantity, consent replay rejection and fixture cleanup |
| Return review/refund obligation, payout ledger, physical receipt and idempotent Sub restock | PARTIAL | Real-DB API test verifies review, refund obligation approval→attempt→payout ledger, wrong-branch denial, Warehouse inspection, Sub stock 7→8, one movement, duplicate inspection rejection and finalization replay. No real cash transfer was performed; authenticated financial browser and external payout evidence remain open |
| Final worker compatibility verification | PASS | Worker/API share source image and DEV worker is healthy. Three supported queue integration tests pass. Go scheduler has zero registered events; commission/inventory have no worker queue handlers and run synchronously |
| Production deployment | BLOCKED | One-fixture end-to-end return/reversal composition, external payout evidence, unavailable original gate definitions and complete acceptance package remain open; production not mutated |
| Full test suite | NOT RUN BY INSTRUCTION | Owner explicitly excluded Full Test |

Gate reconciliation: see `ACCEPTANCE-GATE-RECONCILIATION.md` (R01–R40 plus exact limitation on unavailable original 50 gate definitions).

DEV resynchronization after `60f736d` merge completed from main HEAD `ff63f9a`: API database readiness and `/up` passed, SPA returned 200, and API/worker/SPA had zero restarts at inspection. See `FINAL-REPORT.md` for image digests and the preserved working-tree build-context note.
