# IMPORT-TD-001 — Business Workflow-Driven Technical Design

**Version:** 0.3 · **Status:** PROPOSED · **Architecture Lock:** PENDING · **Design Lock:** PENDING · **Implementation Authorization:** NOT GRANTED

**Date:** 2026-11-24 · **Scope:** New transactions from XLSX and Google Sheets. CSV is not committed scope. Historical import/migration is excluded.

## 1. Authority, evidence and objective

This proposal follows owner decisions BR-001–BR-017, `docs/05-BUSINESS-RULES.md`, `docs/02-SYSTEM-ARCHITECTURE.md`, active Go services/schema, and targeted read-only schema verification performed for v0.3. RECON-001/002 reports are not in this workspace; their conclusions are treated as supplied context, not independently re-verified. Source inspection is not runtime testing. Labels: **VERIFIED-SOURCE**, **VERIFIED-DB**, **VERIFIED-DOC**, **VERIFIED-CROSS**, **OWNER-VERIFIED**, **PROPOSED**, **INFERRED**, **UNVERIFIED**, **CONFLICT**.

Import is a new input path into the canonical order domain. It must not create parallel orders, payments, stock, shipments, or commissions. Import-specific persistence is limited to source identity, snapshot, validation, mapping, progress, idempotency, error/recovery, reconciliation, and audit.

## 2. Proposed architecture

```mermaid
flowchart LR
  X[XLSX adapter] --> N[Normalized source model]
  G[Configured Google Sheets adapter] --> N
  N --> V[Identity, catalog, price, stock and target validation]
  V --> P[Persisted preview; no domain writes]
  P --> C[Authorized confirmation]
  C --> W[Durable per-transaction coordinator]
  W --> O[orders.Service Create / CreateAssisted]
  O --> I[Canonical reservation, snapshots, shipment grouping, invoice, commission]
  W --> H[Existing payment, stock request, dispatch and verification workflows]
  I --> R[Reconciliation, audit and result]
  H --> R
```

The adapters produce the same normalized model. Preview is read-only against business domains; it may persist import staging and validation records. Confirmation freezes source and preview fingerprints. Each invoice runs independently. Existing services own their transactions and locks. The coordinator records outcomes, pauses for authorized human workflows, and reconciles after uncertain commits. No global atomicity is claimed.

## 3. Canonical service integration contract (TD-01)

| Concern | Existing boundary / evidence | Import use | Limitation / design addition |
|---|---|---|---|
| Quote/catalog | `checkout.Quoter` in `backend/internal/checkout/quote.go` (`Quote`, `ResolveLine`, `UnitPriceAndWeight`, `ResolveDestination`, voucher methods) | Preview and canonical server resolution | Preview is advisory; re-resolve at apply. Client totals/SKU labels are not authoritative. |
| Standard order | `orders.Service.Create` in `backend/internal/orders/create.go:248` | Canonical command for account-linked buyer | Requires authenticated actor context, idempotency and canonical service validation. |
| Assisted CRM order | `CreateAssisted` at `create.go:313` | Canonical command when buyer is CRM identity | Sets `KonsumenID=0`, CRM identity retained, Sub source prohibited; existing consumer list scope does not expose these orders. |
| Inventory | `resolveStockSource` in `orders/support.go:107`; reservation service | Order creation reserves actual Agent/Sub stock under canonical locks | Never accept stock bucket/location as authority; shortages may block order. |
| Payment | `orders/payment.go`, PaymentService | Invoke existing proof/verification/COD/DP/installment operations only when authorized and evidence exists | PaymentService solely owns paid/remaining/status. Import cannot mark paid from source declaration. |
| Warehouse and shipment | `inventory/stockrequests.go`; `dispatch/shipments.go` | Existing request/fulfillment/dispatch transitions | Approval, fulfillment, assignment, delivery proof are separate actor-bound operations. |
| Invoice and reports | `orders/support.go:305` allocator; initial snapshot writers | Normal order creation creates canonical number/snapshot | Source invoice/date are external metadata; do not alter sequence or immutable initial snapshot. |
| Commission and audit | Order creation/dispatch lifecycle; activity/audit writers | Let canonical lifecycle produce its own effects | No direct commission insertion or duplicate event replay. |

Each import transaction must pass actor ID, authenticated role, branch scope, buyer/CRM identity, lines, delivery data, payment method, and a stable domain idempotency key through the canonical command. Do not call internal SQL row writers from an adapter. Order creation runs a bounded DB transaction, including order/item, reservation, totals, shipment grouping and initial effects; later payment, warehouse and dispatch actions are separate boundaries.

## 4. Ownership and CRM visibility (TD-02)

The 11-role vocabulary is fixed by `docs/05-BUSINESS-RULES.md` and `backend/internal/auth/permissions.go`. Import permission is not a new role or business authority. Account resolution is by stable IDs/referral identifiers already supported by authorized services; names are display-only. Every match must belong to the acting Agent's permitted scope. No automatic account creation or phone-only linking.

CRM-specific design is in `IMPORT-TD-001-DOMAIN-RECONCILIATION.md`: locked OD-03/OD-04 require OTP-bound same-Agent linking, audit, and future-authorization-only changes; source enforces link scope and order consumer reads use `konsumen_id`. However, targeted source review found the Go CRM link OTP issuer/verifier chain incomplete for a successful link (Domain §7); do not claim the feature is currently operable or bypass OTP. Import can read a persisted link and explicitly select account-origin `Create` or assisted `CreateAssisted`; no history bridge or dual buyer identity is proposed.

## 5. Inventory, payment and Option B (TD-03–05)

Inventory follows the current formulas and locks in `docs/05-BUSINESS-RULES.md` and `docs/02-SYSTEM-ARCHITECTURE.md`. Agent stock is reserved at order creation; Agent physical movement follows Stock Request, Gudang handover and Koordinator Kurir receipt. Sub stock is reserved per order item and consumed on its authorized shipment progression. Preview shows estimates only; apply rechecks and locks actual targets. Details and transition table are in `IMPORT-TD-001-DOMAIN-RECONCILIATION.md`.

Payment source values are reconciliation declarations, never financial writes. Genuine evidence must be privately stored and linked through existing proof mechanisms; verification belongs to authorized Finance/other existing policy actors. COD, bank transfer and DP are active in the RECON snapshot; gateways observed inactive. Option B maps source states to canonical targets, validates reachability, executes only service transitions, and reports waiting/human steps separately from canonical status. Full target-state matrix is in `IMPORT-TD-001-ORCHESTRATION-AND-RECOVERY.md`.

## 6. Source identity, dates and persistence (TD-06–08, TD-12)

PrimeClassy `order_no` remains generated by the global locked sequence `D-MMYY#####` (`backend/internal/orders/support.go:305–345`). External identity is scoped by `(agent_id, source_system, normalized_source_invoice)` when an invoice exists, otherwise by a required stable source transaction reference. Source document/worksheet remains provenance, not part of uniqueness, so copying an invoice to another file/tab cannot bypass duplicate detection. A content fingerprint distinguishes exact replay from changed-payload conflict. Row number is a locator only.

**FIX-03 recommendation: Alternative A, source date as provenance only.** Targeted schema shows no canonical `business_date` or `source_transaction_date` column. Go reporting consumes `orders.created_at` for transaction/report date (`reporting.go:168–220`, `reports.go`, `reports2.go:490–500`); Sheets exports `o.created_at` (`google_sheets_worksheet.go:16,56–70`) and filters business periods in Asia/Jakarta (`:102–130`). Commission dates use `commissions.earned_at`; delivery filters use `order_items.requested_delivery_date`; actual delivery uses verification/shipment event timestamps. Therefore `created_at` remains canonical order/report date. Store source transaction date only in protected import provenance, with raw declaration, parsed date and stated timezone. Never backdate system times or shift existing report periods. A source date months earlier does not make a new canonical order historical by itself; importing a previously completed order/payment/fulfillment as though those events occurred is historical migration and must be rejected. The data contract and examples specify date mismatches.

**FIX-01 verified DB result:** `primeclassy_go_local`, MariaDB `10.11.19-MariaDB-ubu2204`, read-only transaction; `@@read_only=OFF` globally, but every data inspection ran inside `START TRANSACTION READ ONLY` and rolled back. All inspected tables are InnoDB. There are 128 base tables and zero `transaction_import%` tables. No business data was changed. Relevant existing shapes include:

- `orders`: `order_no varchar(30)` UNIQUE; nullable `konsumen_id`, `crm_customer_id`, `placed_by_user_id`; required `agent_id`; order/payment status enums; amount decimals; `created_at`, delivery estimate/actual, `invoice_issued_at`, `due_date`; unique consumer/idempotency and CRM/idempotency composites.
- `order_items`: order/product/variant/shipment FKs; stock source enum; per-item snapshots and quantity lifecycle; requested date; unique `(order_id,idempotency_key)`.
- `crm_customers`: Agent/owner FKs; nullable unique `linked_konsumen_id`; unique `(owner_user_id,phone)`. `crm_customer_link_events` is append history with unique OTP challenge; `identity_otp_challenges` stores subject, customer, actor, purpose, expiry, verified/consumed/invalidated times.
- `warehouse_stocks`: target/location generated identities and unique target/location constraints; physical `quantity`. Agent legacy stock tables are separate. Sub reservations have unique `order_item_id`, status enum and quantity. `stock_requests.order_id` and `stock_request_items.order_item_id` are unique. `stock_movements` has nonunique `(reference_type,reference_id)` index.
- `payment_transactions`: order/method FKs, type/status enums and unique `(payment_method_id,gateway_reference)`; bank transfer and COD proof each unique per payment transaction. Refund obligations/attempts/payouts have separate unique obligation/idempotency keys.
- `shipments`: order FK, optional courier/provider, status and delivery-mode enums. `order_items.shipment_id` is the relationship; no `shipment_items` table. `delivery_verifications` has unique `(verified_by,idempotency_key)`.
- `order_initial_report_items.order_item_id` is unique; invoice snapshots unique `(order_id,version)`; financial snapshots unique per order. `commissions` links order/item/beneficiary; adjustment has unique `(commission_id,return_item_id)`.
- `jobs`, `job_batches`, `failed_jobs`, and `admin_notifications` exist. Go worker handles notification queue; no import-specific worker contract was found. `sheets_destinations`, `sheets_configs`, and `sheets_sync_logs` exist with Agent/destination constraints. `activity_logs` is available for audit. There is no `permissions` table in this schema; policy is enforced in Go.

The Go migrator owns only `pc_go_sessions`, `go_migrations`, and explicit Go extensions. Checked SQL files are `001_create_pc_go_sessions.sql` and `002_sub_stock_item_approval_quantity.sql`; neither creates the canonical order/CRM/inventory schema. The active DB and Go service SQL are therefore the design compatibility baseline; historical Laravel migration listings in `docs/09-DATABASE-MODEL.md` are not a current Go migration source. No conflict was found between inspected live constraints and service paths. Targeted preflight is complete for design, not an exhaustive inventory of all 128 tables.

Final proposed additive persistence, subject to implementation authorization and migration review:

| Table (proposed) | Purpose and key fields | Keys/indexes and lifecycle |
|---|---|---|
| `transaction_import_batches` | Batch/source snapshot metadata, Agent/operator, source kind/ref, fingerprint/revision, contract/mapping/preview versions, status/counters/timestamps | `id BIGINT UNSIGNED`; `agent_id`,`created_by BIGINT UNSIGNED`; `source_kind VARCHAR(24)`; source identifiers/fingerprint; `status VARCHAR(32)`; counts `INT UNSIGNED`; timestamps `DATETIME(6)`; FK Agent/user; `(agent_id,created_at,id)`, `(status,updated_at)` |
| `transaction_import_items` | One durable source transaction identity, normalized payload/fingerprint, source locator, buyer/product resolutions, canonical order, targets, current step/lease/error/version | `id,batch_id BIGINT UNSIGNED`; `source_identity_hash BINARY(32)` UNIQUE globally (hash of Agent+source kind+invoice/ref); `payload_fingerprint BINARY(32)`; source invoice/ref `VARCHAR(191)`; locator/payload/targets/errors `JSON`; order/user/CRM IDs nullable; `status VARCHAR(40)`; attempts/version unsigned; timestamps/lease; FKs; `(batch_id,status,id)`, unique nullable `order_id` |
| `transaction_import_events` | Append-only batch occurrence/actor/action/step/outcome, safe details and replay evidence | IDs `BIGINT UNSIGNED`; `event_key BINARY(32)` UNIQUE; event/step/outcome `VARCHAR`; details `JSON`; actor/item nullable; `created_at DATETIME(6)`; FKs; `(batch_id,created_at)`, `(item_id,created_at)` |

Proposed column/type baseline for schema preflight (all names/types remain PROPOSED):

| Table | Proposed columns and types | Constraints and indexes |
|---|---|---|
| Batch | `id BIGINT UNSIGNED PK`, `agent_id BIGINT UNSIGNED NOT NULL`, `created_by BIGINT UNSIGNED NOT NULL`, `source_kind VARCHAR(24)`, `source_ref VARCHAR(512)`, `source_fingerprint BINARY(32)`, `source_revision VARCHAR(255) NULL`, `mapping_version VARCHAR(64)`, `preview_version BIGINT UNSIGNED`, `status VARCHAR(32)`, `row_count INT UNSIGNED`, `transaction_count INT UNSIGNED`, `created_at/updated_at DATETIME(6)`, `confirmed_at/completed_at DATETIME(6) NULL` | FKs to Agent/user; `(agent_id,created_at)`, `(status,updated_at)`, source fingerprint lookup; use status CHECK only if MariaDB/schema conventions enforce it |
| Item | `id BIGINT UNSIGNED PK`, `batch_id BIGINT UNSIGNED`, `source_identity_hash BINARY(32)`, `source_invoice VARCHAR(191) NULL`, `source_transaction_ref VARCHAR(191) NULL`, `payload_fingerprint BINARY(32)`, `source_locator JSON`, `normalized_payload JSON`, `resolved_buyer_user_id BIGINT UNSIGNED NULL`, `crm_customer_id BIGINT UNSIGNED NULL`, `order_id BIGINT UNSIGNED NULL`, `target_state JSON`, `status VARCHAR(40)`, `step_cursor VARCHAR(48) NULL`, `attempt INT UNSIGNED`, `row_version BIGINT UNSIGNED`, `lease_until DATETIME(6) NULL`, `error_code VARCHAR(64) NULL`, `error_detail JSON NULL`, timestamps | FK batch/order and resolved IDs where stable; unique `source_identity_hash` (digest includes Agent/source kind/normalized invoice-or-required transaction reference); `(batch_id,status,id)`, unique nullable `(order_id)` |
| Event | `id BIGINT UNSIGNED PK`, `batch_id BIGINT UNSIGNED`, `item_id BIGINT UNSIGNED NULL`, `event_key BINARY(32)`, `actor_user_id BIGINT UNSIGNED NULL`, `event_type VARCHAR(64)`, `step VARCHAR(48) NULL`, `outcome VARCHAR(32)`, `details JSON NULL`, `created_at DATETIME(6)` | Unique `event_key`; FKs; `(batch_id,created_at)`, `(item_id,created_at)`; append-only application policy |

Source invoice/ref identity is NOT batch-scoped: one unique digest includes Agent + source system + normalized invoice, or required stable transaction reference when no invoice exists. Exact replay from a copied file/sheet returns the original canonical mapping and adds a replay event to the new batch; changed payload conflicts. The three-table minimum is batch + globally unique transaction item + append-only event; source files live in private object storage, not another business table. `normalized_payload` may contain PII: encrypt/protect consistently with existing storage, role-scope every read, apply explicit retention/deletion, and retain only audit evidence needed for reconciliation. Worker uses item state/lease polling; do not reuse `jobs` blindly because the existing Go handler is notification-specific. Exact FK actions/retention and executable DDL require later implementation review. No migration is included.

## 7. Source adapters, API, UI and security

XLSX and configured Google Sheets adapters, normalized field model, API proposals, RBAC, errors and frontend flow are specified in `IMPORT-TD-001-API-AND-FRONTEND-SPEC.md`. No CSV commitment. Existing Google Sheets export remains unchanged.

Security: backend authorization on every action; batch Agent scope on reads and writes; revalidate identity, hierarchy, active product, price, stock, method and source version at confirm; private file/evidence storage; no formulas/macros execution; ZIP expansion and parser limits; Google access by configured credentials and IDs only; no arbitrary URL/SSRF; parameterized SQL; escaped result exports; PII minimization; secrets never logged; audit source fingerprint and decisions, not raw credentials. Never expose another Agent's existence through conflict responses.

## 8. Reliability and performance

Persist confirmation and work records atomically. Process bounded per-invoice steps with lease/version fencing if an existing worker fits; do not introduce a broker without demonstrated need. Start with conservative bounded concurrency (one active apply per Agent; small global worker pool) as a proposal, not a benchmark. Keep import locks short and do not hold them over network calls or domain transactions. Reconcile canonical effects after timeout before retry. Retry only transient adapter/read errors or idempotently verified service operations; cap attempts and surface `reconciliation_required` for unknown commit. Backpressure at queue depth, source API quotas, and DB pool saturation. Deadlock retry is bounded and relies on existing canonical lock ordering, never sleeps or swallowed database errors.

## 9. Technical design resolution register

| TD | Resolution | Status / condition |
|---|---|---|
| TD-01 Canonical integration | Use `Create`/`CreateAssisted`, quote, inventory and lifecycle services; no parallel business logic | PROPOSED; implementation signature/context preflight |
| TD-02 Ownership/CRM | Stable identity and Agent scope; preserve OD-04 no-history rule; import only resolves existing links | VERIFIED-DOC/SOURCE; CRM link operability requires separate technical reconciliation |
| TD-03 Inventory | Canonical reserve and two-stage Agent fulfillment / Sub consumption | PROPOSED; implementation lock/side-effect verification |
| TD-04 Payment | Evidence-backed existing service; no imported balance/status writes | PROPOSED |
| TD-05 Option B | Target-state coordinator with wait/reject/reconcile semantics | PROPOSED |
| TD-06 Idempotency/recovery | Durable source identity, per-item checkpoint and reconciliation | PROPOSED; schema preflight |
| TD-07 Invoice/source identity | Separate source invoice from generated `order_no` | PROPOSED |
| TD-08 Business date | Store source date as provenance; preserve canonical `orders.created_at` report semantics | VERIFIED-SOURCE; no backdating |
| TD-09 Adapters | XLSX and configured Sheets to one normalized model | PROPOSED |
| TD-10 Template | Hybrid workbook proposal: 29 Orders + 7 Items + 8 PaymentEvents columns | PROPOSED |
| TD-11 API/UI | Scoped proposed endpoints and staged UI | PROPOSED |
| TD-12 Persistence/schema | Additive import tables; targeted schema preflight complete | PROPOSED |
| TD-13 Events/export | Reuse existing effects, dedupe import progress; 48-column export unchanged | PROPOSED; queue path preflight |
| TD-14 Roadmap | Seven linear implementation units and acceptance matrix | PROPOSED |

## 10. Scope, approval and references

This v0.2 is technical design only. Architecture Lock, Design Lock and implementation authorization remain pending. Owner review is requested for architecture and template proposals, not for already locked business rules. See the six companion documents and `docs/05-BUSINESS-RULES.md`, `docs/02-SYSTEM-ARCHITECTURE.md`, `docs/04-ROLES-PERMISSIONS.md`, `docs/08-BACKEND-API.md`, `docs/09-DATABASE-MODEL.md`, `docs/10-NOTIFICATIONS.md`, `docs/12-SECURITY.md`, `docs/14-TESTING-STATUS.md`.
