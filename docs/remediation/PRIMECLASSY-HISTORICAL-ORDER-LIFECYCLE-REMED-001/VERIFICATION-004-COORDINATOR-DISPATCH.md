# VERIFICATION-004 — Coordinator Dispatch

Production logs before the fix showed `GET /api/v1/shipments/247/eligible-couriers` failing with HTTP 500 because a historical order had `konsumen_id = NULL` and the handler scanned that nullable column into `int64`. The query now scans it into `sql.NullInt64` and skips customer/referral-only eligibility checks when absent. No order/customer data was updated.

The isolated integration regression creates a `diproses` order with `konsumen_id = NULL` and an assigned pending shipment. It verifies the branch courier roster loads, the assigned shipment appears in the Koordinator Dispatch queue, the same assigned row is excluded from Admin's unassigned queue, and coordinator reassignment still succeeds. Command: `GO_ENV_FILE=/tmp/pc-hist-remed-testing.env go test -count=1 -run TestCoordinatorCanReassignPendingShipmentBeforeDispatch ./internal/dispatch` — PASS.

Frontend validation from the isolated release worktree: `npm run type-check` — PASS; `npm run build-only` — PASS; `npx vitest run src/views/dashboard/__tests__/KurirDashboardView.spec.ts src/views/__tests__/OrderDetailView.spec.ts` — PASS, 37/37 tests.

Deployment: DEV and production API/SPA images `coord-dispatch-001` are running. DEV and production `/up` and `/login` returned HTTP 200. The production Dispatch and Kurir dashboard chunks returned HTTP 200 and contained the new courier display/reassignment strings. The previous production 500 was observed before deployment; no post-deployment authenticated eligible-courier request was present in the API log at final check, so runtime endpoint confirmation relies on the isolated integration test and deployed SPA/API image health.
