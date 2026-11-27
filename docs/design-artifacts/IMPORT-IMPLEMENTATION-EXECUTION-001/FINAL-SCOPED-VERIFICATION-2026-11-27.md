> Historical snapshot dated 2026-11-27. Its Google activation and retention “pending” statements are superseded by the authorized 2026-11-28 UAT and Owner decision in [the 2026-11-28 verification addendum](FINAL-SCOPED-VERIFICATION-2026-11-28.md). Other evidence remains historical evidence for the tests and builds run on that date.

# Import Transaksi — final scoped verification

**Date:** 2026-11-27
**Baseline:** `main` at `62852ccf5b56fc810c33c14711e12bf296bb0730` before this implementation commit.
**Database boundary:** all automated database tests used the isolated synthetic `transaction_import_testing` schema in `pc-import-final-testdb`. No automated test used `primeclassy_go_local` or production data.

## Final acceptance evidence

- `docker run ... golang:1.26 ... go vet ./internal/transactionimport ./internal/orders && go test ./internal/transactionimport -count=1` — PASS. Container had the repository `backend/` mounted at `/src`, approved template fixtures mounted at `/docs`, `GO_ENV_FILE=/tmp/no-app-env`, and a temporary database credential granted only on `transaction_import_testing`. The test runner removed that credential on exit. This covers the Import persistence, worker, parser, normalization, mapping, namespace, resolution and recovery package tests.
- `go test ./internal/orders -run '^TestImportedCancellationRefundProjection$' -count=1` — PASS against the same isolated schema. It checks unpaid and underpaid cancellation projections, overpayment refund obligation, and idempotent repeated finalization in a rollback transaction.
- `npm run type-check` — PASS (Node 24 container).
- `npm run test -- --maxWorkers=2 src/views/dashboard/__tests__/TransactionImportView.spec.ts` — PASS, 18/18. Includes History pagination/filter reset, keyboard worksheet tabs, preview/detail state separation, and namespace controls.
- `npm run build-only` — PASS; PWA build wrote 168 precache entries, version `33d8f4f229ba746e`. The standard bundle-size notice for the existing RichTextEditor chunk remains informational.
- Authenticated Playwright 1.54.1 + axe-core 4.10.3 on the disposable Import API/DB: Overview, Source, Namespace Manager, Mapping, Preview, Smart Resolution, History, and Batch Detail each had 0 WCAG 2.1 A/AA axe violations and no page errors. Tab reached every visible focusable element in each state: 30/30, 26/26, 123/123, 32/32, 30/30, 35/35, 35/35, and 30/30 respectively. Mapping worksheet ArrowRight moved focus and `aria-selected` to the next tab.
- Responsive browser measurements for each of those screens at 1152, 960, 720, 390 and 195 CSS px showed `documentElement.scrollWidth === innerWidth` and no page-level overflow. The History data table retains intentional local horizontal scrolling; its region now has an accessible label and keyboard focus.
- Visual review compared the authenticated current captures under `screenshots/current/20261127-live-*` with the approved Overview, Mapping, Preview, History and Smart Resolution captures under `screenshots/current/20261127-formal-mockup-*`. Workflow hierarchy, mapping state, preview list/detail, resolution queue/detail, and report filters/history are implemented in the existing dashboard shell required by the approved frontend contract. Dynamic values reflect persisted scoped data; prototype-only demo labels and counts were not copied into the application.
- Scoped canonical target evidence includes canonical creation and transition guards, office dispatch/expedition handoff tests, canonical cancellation and stock return evidence, refund projection and idempotency above, and Import target/payment reconciliation regressions. Import never directly writes order/payment/shipment states. A source cancellation target with declared payment events is now an actor handoff so Finance can process the events before canonical cancellation; unit regression verifies no premature cancellation.
- The earlier scoped test invocation that omitted `GO_ENV_FILE` was rejected by the existing database guard because the container default resolved to `primeclassy_go_local`. It did not open or mutate that database. The final package run explicitly disabled that fallback and used only the isolated `_testing` DSN.

## Local runtime after final rebuild

- `http://primeclassy-go-local.kmsit.localhost/up` — HTTP 200, `Application up`.
- `/dashboard/orders/import` — HTTP 200 and SPA entry returned.
- Rebuilt/recreated `api`, `worker`, and `spa` with `docker compose --profile async up -d --build --force-recreate api worker spa`; all three containers started, API healthy.
- Image IDs: API `sha256:dc828a073757f94eabb1043dc1a5373fda5fce127a0276fe2df692839b294b29`; Worker `sha256:49502959d661f9f82e63ad4247cc0449a68ea9c40294a80515c53d3eacd73815`; SPA `sha256:c124a102702c588795fb566989bc8cf54a57e3273266b046e61fa9432c83d345`.
- Running binary SHA-256: API `67aeb356844a0dc75020123db638e92577a4e634789603dadefa969b6d5d9f81`; Worker `0cafb0e7f72d319644c39c748a7f934f8128817f0e183cd06aec72089dc123be`; migration binary `2a5be4156905094ebca9a534aa91874851d654c135dcc1c20ea5a356959f7e01`.
- The vhost-served files and `frontend/dist` are byte-identical: feature JS `/assets/TransactionImportView-DaAwQ4Pz.js` (`d147fc00d0db3766118f7a72c1ff68473a0aaf857caabfc743c330bc68142df1`), feature CSS `/assets/TransactionImportView-DBQegZpn.css` (`63c116d7c9412a86509aff2818bb541ce833d995e4f2afc960869c86682cca4f`), entry JS `/assets/index-L2n-WhJs.js` (`df8d8032b907c5fbabf70aaf55b1e75eb464fe7d090bdca30a41d74a1fda1f43`), and `/sw.js` (`7c618826658eec0efb66bc2e7ef41ef7afe5a0acfd41863e52b74fcda1a291b2`).

## Boundary and remaining Owner actions

The 51 agent-owned technical checkpoints are PASS. The only three Pending checkpoints remain Owner-controlled: live Google credential/ACL activation, retention-policy approval, and Owner UAT. No live Google activation, retention cleanup, production deployment, Git push, or full application test suite was performed. The local build is available for Owner UAT at the URL above.
