# VERIFICATION-001 — DEV

Baseline (read-only): 580 orders / 1,018 items / quantity 1,309; item active quantity 0; 1,018 ODL-36 markers; 580 pending shipments; request lines 1,309 requested / 1,309 remaining / 0 accepted. Invoice Rp75,680,000; paid Rp29,369,000; outstanding Rp46,611,000.

Post-normalization controls: 1,018 items / original quantity 1,309 / active quantity 1,309; invoice Rp75,680,000 / paid Rp29,369,000 / outstanding Rp46,611,000 unchanged; stock requests 1,309 requested / 1,309 remaining / 0 accepted; 580 shipments still pending; 1,018 ODL-36 markers and 1,018 normalization audit rows.

Deployment: API `hist-life-remed-002` is healthy; SPA `hist-life-remed-001` is running. `http://primeclassy-go-local.kmsit.localhost/up`, `/login`, and the deployed order-detail chunk returned HTTP 200. The API image retained the active WhatsApp device-selection behavior from the prior runtime.

Validation: `GO_ENV_FILE=/tmp/pc-hist-remed-testing.env go test -count=1 -run TestCoordinatorCanReassignPendingShipmentBeforeDispatch ./internal/dispatch` passed against `primeclassy_testing`; frontend `npm run type-check`, `npm run build-only`, and `npx vitest run src/views/__tests__/OrderDetailView.spec.ts` passed (33 tests). `git diff --check` passed.
