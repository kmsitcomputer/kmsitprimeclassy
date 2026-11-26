# IMPORT-TD-001 — API, Source Adapters and Frontend Specification

**Version:** 0.3 · **Status:** APPROVED / LOCKED FOR IMPLEMENTATION · **Architecture Lock:** APPROVED · **Formal Design Lock:** APPROVED · **Implementation Authorization:** GRANTED for the unified IMPORT-IMP-001…007 round by the later Owner Approval and Lock Record (`docs/design-artifacts/IMPORT-IMPLEMENTATION-PLAN-001/OWNER-APPROVAL-AND-LOCK-RECORD.md`). Runtime acceptance, Owner UAT, external Google activation, and production deployment are separate and are not granted by this status.

## 1. Source adapters

Both adapters create one normalized source model; source type must not change business rules. XLSX and Google Sheets are approved source classes. CSV is not mandatory and is excluded from this proposal unless separately approved.

### XLSX

Accept `.xlsx` only. Validate extension and file signature; reject encrypted, malformed or unsupported workbooks, macros/active content, duplicate/ambiguous headers, formulas in data cells, external links where unsafe, and excessive ZIP expansion. Never execute formulas. Preserve identifiers/SKU/phone as strings including leading zero. Detect workbook date system and require unambiguous locale/timezone for dates and currency. Select worksheet explicitly; show header mapping and row-level errors. Proposed initial limits: 10 MiB per workbook, 5,000 source rows, 100 columns, bounded cell/string lengths, one active parse per actor and bounded global parser pool. These conservative caps are proposals, not benchmark-derived; adjust only after representative resource profiling.

### Google Sheets

Use only existing configured OAuth/API client and authorized spreadsheet identity. **Export permission does not establish read-source permission**; implementation must verify client scopes, token handling, owner/Agent authorization, and API quota. Accept spreadsheet ID plus worksheet ID/name, not arbitrary URLs. Read a bounded snapshot and record spreadsheet, worksheet, revision when available, values fingerprint and capture time. Re-read revision/fingerprint at confirmation; changed source invalidates preview. Handle revoked access, quota, timeout and transient errors with capped retry/backoff. Never alter the source sheet or target export sheet.

## 2. Normalized workflow field contract

Detailed reference crosswalk is in `IMPORT-TD-001-IMPORT-DATA-CONTRACT.md`. Internal batch IDs, actor, source fingerprint, version and idempotency keys are system metadata, not manual worksheet fields. Mapping accepts explicit aliases, not fuzzy identity resolution. Account/product resolution uses authorized stable references; unresolved or ambiguous identity blocks confirmation.

## 3. Proposed API surface

Runtime base is `/api/v1/agent/transaction-imports`; current Go route envelope/middleware follows the active API conventions. Every operation enforces session/CSRF as applicable, existing role authorization, Agent scoping, and audit. Mutations require `Idempotency-Key` plus expected batch/preview version. All IDs are opaque and scoped.

| Method / proposed route | Purpose and authorization | Request / response | Idempotency, effects, errors |
|---|---|---|---|
| GET `/template-metadata` | Existing authorized import actors | Supported workflow field sets, version, examples, only actor-authorized active namespaces | Read-only; no fixed 45-column assertion |
| GET `/namespaces/manage` | Super Admin (global) or Agen (own branch) | Managed namespace summaries; Super Admin also receives active Agen branch targets | Scoped read; Admin denied |
| POST `/namespaces` | Super Admin or Agen | Display label, immutable source identity, unique-reference assertion; Super Admin supplies target Agen ID | Server validates target or derives Agen own branch; XLSX-only; opaque ID generated server-side; audited |
| PATCH `/namespaces/{namespace}` | Super Admin only | Expected config version, display label or status | Immutable ID/source identity/scope; stale version 409; audited |
| POST `/sources/xlsx` | Upload-authorized actor | Multipart workbook → `source_id`, fingerprint, worksheet list | Snapshot only; 413/415/422/429; audit source metadata |
| POST `/sources/google-sheets` | Actor with authorized source access | Spreadsheet ID + worksheet reference → snapshot ref/fingerprint | Read-only source; 403/404/409 changed/429; no arbitrary fetch |
| GET `/sources/{id}` | Same actor/Agent | Source metadata, headers, revision | Scoped read; no raw credential/source dump |
| POST `/batches` | Order-creation actor | Source ID, mapping version/options → batch ID/version | Import-store write only; replay key; 409 duplicate identity |
| POST `/batches/{id}/validate` | Batch owner/Agent authorized | Expected fingerprint/version → diagnostics and counts | Preview/staging writes only; no domain effect |
| GET `/batches/{id}/preview` | Same Agent/role financial view | Cursor/filter → grouped transactions, quotes, stock estimates, target reachability | Scoped read; PII/financial fields filtered by resource policy |
| POST `/batches/{id}/resolutions` | Authorized batch operator | Entity selection, field, reason, expected version | New preview version; audit; 409 stale/ambiguous |
| POST `/batches/{id}/items/{item}/evidence` | Actor authorized to attach evidence | Private upload/reference, evidence type, fingerprint | Evidence staging only, not verification; duplicate fingerprint returns existing |
| POST `/batches/{id}/confirm` | Canonical order-creation authority | Preview version/fingerprint + idempotency key | Atomically confirm/enqueue; domain worker may then create; stale preview 409 |
| GET `/batches/{id}` | Same Agent/role | Batch and paged item summaries | Read-only; hide unauthorized financial data |
| GET `/batches/{id}/items/{item}` | Same scope | Canonical order link, steps, safe errors | Read-only; no cross-Agent oracle |
| POST `/batches/{id}/resume` | Batch operator with order authority | Item IDs, expected version, reason | Retry only eligible safe steps; audit; no Finance/warehouse privilege |
| POST `/batches/{id}/reconcile` | Same scope; sensitive values role-filtered | Item IDs/version | Read-only domain reconciliation + import checkpoint; no blind replay |
| GET `/batches/{id}/report` | Same scope | CSV/XLSX result format | Read-only; formula-injection escaping; no secrets |
| GET `/history` | Authorized role | Filters/cursor | Agent-scoped summaries; access audit per existing policy |

Stable errors: `validation_failed`, `source_changed`, `duplicate_source_identity`, `source_identity_conflict`, `entity_ambiguous`, `agent_scope_violation`, `financial_mismatch`, `stock_changed`, `target_state_unreachable`, `evidence_required`, `permission_denied`, `idempotency_conflict`, `batch_not_retryable`, `reconciliation_required`, `rate_limited`. Do not return SQL, private paths, tokens, or existence of another Agent's records.

## 4. Frontend flow and RBAC

Owner decision 2026-11-26: Import Center exposes a role-aware namespace manager. Super Admin creates/manages for active Agen branches; Agen creates only for its own branch, and cannot manage or enumerate other branches; Admin retains use-only access on the assigned branch. Excel namespace creation does not depend on Google activation.

Proposed placement: **Pesanan → Import Transaksi**, dedicated route `/dashboard/orders/import` and child pages for new import, batch detail/progress, and history/result. Add a role-filtered navigation entry adjacent to existing order management; exact menu registration follows current route/menu conventions during implementation. Do not place import inside Google Sheets settings or replace/alter `GoogleSheetsView.vue`, its 48-column export, or sync settings. Role visibility is convenience; API policy remains authoritative.

Pages: (1) Import home with source choice and recent batches; (2) source setup/upload and worksheet/header mapping; (3) resolution and validation with row/item diagnostics; (4) preview grouped by transaction with quote, stock and target effects; (5) durable batch progress with per-item pending/failed/awaiting-actor states; (6) detail/result with canonical order link, safe errors, reconciliation and downloadable escaped report; (7) history filtered by authorized Agent scope. Flow: source select → upload/connect → map → resolve account/customer/product → validate price, stock, evidence and target reachability → preview → correct/revalidate → confirm → monitor → view canonical order → resume permitted import steps or hand off pending operational action → reconcile/download result.

Preview must show source rows/transaction groups/items; valid/invalid/duplicate counts; unresolved identities; canonical quote and differences; stock source/available estimate/reservation estimate; payment evidence/verification requirements; target state reachability; shipment grouping; warnings. It must not create an order, payment, reservation or movement.

| Capability | Existing authority constraint |
|---|---|
| Upload, parse, preview, resolve, confirm | Only roles already authorized to create corresponding canonical order/CRM order; derive exact route policy at implementation |
| Monitor/history/result | Agent and existing role resource scope |
| Resume/reconcile | Order-creation actor, restricted to import-owned safe steps |
| Payment proof submit/verify | Existing payment/proof and Finance authorization; import privilege does not grant verification |
| Stock request approval/warehouse fulfillment | Existing Admin exception / Gudang / Koordinator workflow; import cannot approve or fulfill |
| Courier assignment/delivery verify | Existing dispatch roles and assigned courier policy; import cannot assign or verify |
| Financial detail | Existing resource visibility rules, not import roles |

On refresh, reload durable state. On confirm timeout, query the same idempotency key; do not mint a new key automatically. Distinguish order-created/awaiting-action from target-reached. Error reports escape formula-leading cells and omit excess PII.

## 5. API/UX acceptance contract

Every preview is tied to source fingerprint, normalized payload, mapping version and current quote/ownership observations. Confirmation rejects stale source, price, stock or hierarchy versions and requires a fresh preview. Every domain link is canonical. Role-specific views match ordinary transaction visibility; CRM linking does not duplicate orders. Upload and parse are bounded, rate-limited and audited. Existing export/sync contract is unchanged.

## 6. v0.3 — Template and UI mockup production handoff (CLOSE-05)

This handoff describes how to create design artifacts in the next authorized stage. It does not create an XLSX, live Sheet, HTML mockup, application, route, or approval.

### Excel production checklist

- Proposed filename `PrimeClassy_Import_Transaksi_v0.3.xlsx`; version visible on `Petunjuk`; sheets/order: `Petunjuk`, `Pesanan`, `Items`, `PaymentEvents`; exact headers/order in `IMPORT-TD-001-IMPORT-DATA-CONTRACT.md` §8; row 1 headers, row 2 first input row.
- Required/optional/conditional indicators appear in Indonesian display labels/legend only. Keep machine headers exact and unadorned. `Petunjuk` includes key/join instructions, ISO date examples, live method/status list, and explicit limits (one order date/address/mode/source at creation; payment declaration is not verified; no direct courier/stock/status mutation).
- Suggested column sizing and formatting are in Data Contract §8: freeze headers, filters on each data sheet, text cells for references/SKU/phone/IDs, ISO dates, IDR numeric formats, positive integer quantities, wrapped notes/address, and no formulas/macros.
- Data validations are usability hints: `buyer_type`, event type and statuses use allowlists from current metadata; payment methods are fetched for the authorized Agent; do not embed account, CRM, SKU, price, stock, region, or voucher catalogs as authoritative static dropdowns. Prefer UI resolution for master references; if workbook supports optional aliases, backend must still resolve and validate.
- Protect headers/instructions and non-input regions only; protection is not authorization. Preserve blank values and leading zeros. Parser enforces bounded sizes, rejects formulas/active content, duplicate headers, ambiguous join keys and oversize input. Backend remains authoritative.
- Blank operational workbook and separate example workbook are recommended; keep artifact count proposed pending visual/template review. Synthetic values use no real names, phones, addresses, credentials, evidence or live IDs.

### Google Sheets production checklist

Use the same sheet names/order, exact technical headers, positions, field semantics, and blank/example separation as XLSX. Proposed name `PrimeClassy — Import Transaksi — v0.3`; row 1 headers, row 2 data. Formatting/dropdowns follow Excel rules but are not the validation authority. Protect instruction/header ranges where supported; user permissions and backend authorization govern access. Source selection is by authorized spreadsheet identity/ID and worksheet ID/name, never arbitrary URL fetch. Require the configured Google read scope and user authorization. On import, capture read-only snapshot, source revision if available, normalized values fingerprint and timestamp; recheck revision/fingerprint at confirm, and invalidate preview if changed. Never write outcomes to source or alter the existing export sheet. This prevents export→import feedback loops; the 48-column export stays unchanged, including Z/AF/AG protected manual fields and blank repeated order aggregates.

### Screen inventory and visual handoff

Use current dashboard shell, typography, brand palette, card/table patterns and existing shared controls. Relevant references: `frontend/src/assets/dashboard-internal.css` (dashboard palette/status/responsive patterns), `frontend/src/components/ui/AppButton.vue`, existing dashboard order/report and Google Sheets views, and router conventions in `frontend/src/router/routeDefs.ts`. Do not redesign global navigation/branding. `/dashboard/orders/import` is a proposed route; tabs/actions are preferred over eight separate routes.

| Screen | Purpose and layout hierarchy | Inputs/table/components and actions | States, responsive/accessibility, role visibility |
|---|---|---|---|
| 01 Import overview | Dashboard page title + New Import primary action; KPI summary strip (draft, processing, attention); recent batch table | Search/date/status filters; columns source, created by/date, transactions, progress, status, action; secondary Template and Riwayat tabs | Loading skeleton; empty CTA; API error retry; pending/attention badge with text+icon; mobile cards. Show only Agent/role scoped batch summaries |
| 02 Source selection | Two equal cards XLSX and Google Sheets; instruction callout | Choose file or connect/select authorized spreadsheet; links to instructions/example download | No credentials displayed; cancelled/revoked/quota errors; keyboard-selectable cards; expose only authorized source options |
| 03 Upload and mapping | Source summary + worksheet selector + mapping grid | File/worksheet, detected template/version, source header, target field, sample value, required/optional, confidence; actions Auto-map, clear, validate | Invalid/duplicate/missing header inline errors; low-confidence mapping never auto-accepted; mobile maps to stacked field rows; labels and errors associated programmatically |
| 04 Smart resolution | Grouped transaction list left/upper; selected transaction detail/resolution panel | Buyer type/account and CRM resolution (show existing `linked_konsumen_id` read-only; no link/unlink action), SKU/product/variation resolution, conditional address and event evidence attachment; source vs resolved comparison; actor-scope labels | Ambiguous/not-found/stale states explicit, no phone-only match; loading state; PII masked according to role; evidence placeholder cannot be marked verified |
| 05 Validation and preview | Batch summary then per-transaction accordion/table | Columns source ref, buyer, item count, canonical total, stock target/estimate, payment state, shipment grouping, target reachability, diagnostics; filters valid/warning/error/duplicate | Preview has prominent “Belum membuat transaksi”; estimate disclaimer; changed stock/price warning forces re-preview; accessible table caption/sort and row error links |
| 06 Confirmation | Review summary with separate eligible, blocked, duplicate and awaiting-action counts | Expected canonical subtotal, discount, shipping quote/admin fee, total; reservation quantity by server target; unchanged physical quantity; pending finance/fulfillment handoff; confirm eligible button | Require explicit confirmation of count/effects; disable on stale fingerprint/version; never label declaration as paid; warn that completed orders are not rolled back by later row failures |
| 07 Import progress | Batch progress bar + per-item step timeline | Item/source ref, canonical order link (when visible), import state, canonical order state separately, step/attempt, pending role/action, safe error; authorized Resume/Reconcile | `order_created/awaiting_*` is distinct from `target_reached`; pending approval/verification/fulfillment is amber text, not failure; retryable vs terminal conflict labeled; poll/reload durable state; no finance leakage |
| 08 Batch result/detail | Final totals and reconciliation panel, then order/item result table | Canonical order links, imported/replayed/pending/failed counts, source-vs-canonical comparisons, downloadable escaped result; actions Retry eligible, Reconcile, Back to history | Empty/no-eligible state; partial success explicit; unknown commit shows reconciliation required and hides retry until reconciled; role-scoped PII/financial columns; keyboard focus returns to initiating control |

Design system requirements: semantic headings and table captions; keyboard operation; visible focus; non-color status labels; announce async progress; touch targets; responsive tables become labeled cards on narrow view; preserve dashboard's existing dark-wine canvas/brand surface, current typography and shared button components. Access to upload/confirm follows corresponding existing Create/CreateAssisted authority; monitoring/history follow existing resource scope; Finance, warehouse, dispatch actions remain on their current screens and permissions. Do not expose batches/items/evidence across Agent boundaries.

### State language (mandatory)

Use distinct labels: **Pratinjau (belum tersimpan sebagai transaksi)**; **Estimasi reservasi** vs **Reservasi tercatat**; **Stok fisik belum berkurang** vs **Pemenuhan fisik tercatat**; **Pembayaran dinyatakan sumber** vs **Menunggu verifikasi** vs **Terverifikasi oleh alur resmi**; **Pesanan dibuat** vs **Target tercapai**; **Menunggu persetujuan/Finance/Gudang/Dispatch** vs **Gagal**; **Duplikat identik—pesanan yang sama** vs **Konflik—payload berubah**. Never show green success solely because source parsed or canonical order was created while target remains pending.
