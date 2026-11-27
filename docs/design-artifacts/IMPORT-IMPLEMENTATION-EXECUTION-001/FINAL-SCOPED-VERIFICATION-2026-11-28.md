# Final scoped verification — 2026-11-28 follow-up

This addendum supersedes the 2026-11-27 document only for the 2026-11-28 Google Sheets UAT, retention policy, and current API runtime. Earlier scoped backend, frontend, worker, browser, visual, parser, canonical transaction and security evidence remains applicable where its source/build was unchanged. Current tracker: 54 PASS, 0 In progress, 0 Pending.

## Safari UAT: Google Sheets source

Using the authenticated Super Admin session in the built-in macOS Safari against `http://primeclassy-go-local.kmsit.localhost/dashboard/orders/import`, the Owner-authorized UAT created a dedicated synthetic four-sheet Google spreadsheet, granted the configured service identity Viewer access, and registered a branch-266 namespace/source grant through the existing UI. The spreadsheet used the approved Indonesian locale (`in_ID`) and `Asia/Jakarta` timezone.

The first capture attempt exposed two implementation defects: Google currently returns `in_ID` for Indonesian locale (the reader only accepted `id_ID`), and the API omitted the guidance range while still requiring metadata for all four approved sheets. The reader now accepts both locale aliases and requests all four authorized bounded ranges, including guidance. Focused regressions cover both aliases and exact range selection.

After rebuilding and recreating only the local API container, Safari submitted capture and received HTTP 201 (`source_captured`, batch #3); Import Center opened Mapping Studio. The source was intentionally blank (0 order rows / 0 detail rows / 0 payment rows). No preview confirmation, canonical order, payment, inventory mutation, or source transaction import was performed. Browser evidence: `screenshots/current/20261128-google-sheets-capture-mapping.png`. The capture and grant are local UAT data only, not live production activation.

## Scoped code verification

Command run after the fix:

```sh
cd backend
go test ./internal/transactionimport -run '^(TestGoogleReaderAcceptsGoogleSheetsIndonesianLocale|TestGoogleReadObservationUsesExactRanges)$' -count=1
go vet ./internal/transactionimport
```

Result: PASS. The regression accepts `id_ID` and the Google API's `in_ID`; its reader request requires the guidance, orders, lines, and payments A1 ranges. No full application test suite ran. Previously passed Import, canonical orders, API, worker and frontend scoped evidence is recorded in the 2026-11-27 verification and the checkpoint tracker.

## Retention decision

Owner authorized a 10-calendar-year period from capture for source evidence classified as supporting transaction bookkeeping. The classification and privacy/hold/cleanup conditions are documented in `docs/05-BUSINESS-RULES.md` and `../IMPORT-IMPLEMENTATION-PLAN-001/references/architecture/DATA-RETENTION-RECONCILIATION.md`, with PP 50/2022 Article 11(1) and UU 27/2022 references. No retention cleanup, purge, or deletion was executed. This decision does not authorize production access or cleanup.

## Local runtime after fix

Local API image was rebuilt/recreated after the Google reader change; health endpoint returned HTTP 200. Current runtime identities:

- API image `sha256:a15d395a6da7cd2a1e444f32056bd0326748ec8022463cd239d4feb4b2780b4a`; `/app/api` SHA-256 `2aef2c700536e70ace3131488a82c43bf556c3cc7f174b311341bf8ca53a8109`.
- Worker image `sha256:49502959d661f9f82e63ad4247cc0449a68ea9c40294a80515c53d3eacd73815`; `/app/worker` SHA-256 `0cafb0e7f72d319644c39c748a7f934f8128817f0e183cd06aec72089dc123be` (source unchanged in this follow-up).
- SPA image `sha256:3fe7b71272fd25d35299786b6a7d135d2c754a12482596cc20fc8951191c5bee` (frontend source unchanged in this follow-up).

The vhost-served SPA entry JS/CSS, Import JS/CSS, shared client JS and `/sw.js` were each byte-compared with `frontend/dist`; every file matched. SHA-256: `index-D2Xb-B1f.js` `9d298ece845c8db088a2c3ae4ba5f70ca80d519883e5435cf0fc5fb3db2eb466`; `client-qnhvz-zV.js` `9b114bdec15033e2bdef0c0a0e7336b4a2d4aff35d35f217ac5cae5481991001`; `index-BuuCQBT_.css` `28993bbc30682af280f298c7c75cbc336cbbc0b613b98976473832974c8f515b`; `TransactionImportView-5_-uiG5p.js` `80ceb3f7422b492998f057e1a4d85610a67f04532308f575749c5e594b5bab90`; `TransactionImportView-CVyXwdR6.css` `1e3d67a4576654971a69beb0eeb0682665301f7bf94b525f7fcf84ad7ea1dce9`; `sw.js` `6eca3435bc33f8c67e8d7beae5615fdb4f13993cb8b2c6976d5d0c66c6b67da8`.

## Final boundaries

The 54 existing acceptance rows are reconciled as 54 PASS, 0 In progress, 0 Pending. This includes local synthetic Google source-capture readiness, Owner-approved retention schedule, and Owner-authorized Safari UAT; it does not claim production activation, production data testing, retention deletion, or production deployment. Automated tests remain isolated from `primeclassy_go_local`. No Git push or full application suite was run.
