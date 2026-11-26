# IMPORT-TD-001 — Workflow-Driven Import Data Contract

**Version:** 0.3 · **Status:** PROPOSED · **Architecture Lock:** PENDING · **Design Lock:** PENDING · **Implementation Authorization:** NOT GRANTED

## 1. Contract principles and classification

The prior 45 fields are a reference baseline only. This document proposes an exact reviewable contract; it is not locked until Owner approval. The 48-column Google Sheets export is a separate owner-verified contract and remains unchanged. Field classes: **REQUIRED**, **OPTIONAL**, **CONDITIONAL**, **SYSTEM-GENERATED**, **SERVER-RESOLVED**, **DERIVED**, **VALIDATION-ONLY**, **RECONCILIATION-ONLY**, **EVIDENCE-REFERENCE**, **PROHIBITED-DIRECT-INPUT**, **NOT-REQUIRED**, **NOT-APPLICABLE**.

## 2. Recommended template direction

Recommend the exact proposed three-sheet structure `Pesanan`, `Items`, and `PaymentEvents`, with staged UI resolution and confirmation. Google Sheets maps to the same normalized fields. Source amount/status fields are comparison-only; genuine evidence is privately attached through the UI and does not assert verification.

The proposal reduces repeated order fields and excludes server-owned values. It is reviewable, not locked. The multi-sheet structure supports many-to-one lines/payment events; staged UI preserves identity/evidence controls. XLSX and Google Sheets normalize identically.

## 3. Workflow field requirement register

| Field ID | Business meaning | Workflow / classification | Required condition and type | API/service / DB mapping | Validation and example |
|---|---|---|---|---|---|
| F-01 | Source system/document identity | SYSTEM-GENERATED | Every batch; opaque string | Import store, not order columns | Stable source ref + fingerprint |
| F-02 | Source invoice/reference | CONDITIONAL | Required when source provides one; string | Import identity; separate from `orders.order_no` | Scoped uniqueness; `INV-2026-42` |
| F-03 | Source transaction date | CONDITIONAL | When present; date/time + timezone declaration | Import metadata only | Never backdate `created_at`; `2026-11-24` |
| F-04 | Agent/branch | SERVER-RESOLVED | Derived from actor or authorized explicit scope | order `agent_id` | Reject cross-Agent; never trust display text |
| F-05 | Buyer type/reference | REQUIRED | Existing consumer ID/ref or CRM customer identity | `Create` / `CreateAssisted` | Exact authorized identity; no name-only match |
| F-06 | CRM customer reference | CONDITIONAL | CRM-origin buyer | `CreateAssisted`, `crm_customer_id` | Owner/Agent scope and active CRM record |
| F-07 | Sales/Korsal attribution | CONDITIONAL | When source declares seller and canonical policy allows | order attribution fields | Validate same Agent/current hierarchy |
| F-08 | Product/SKU/variation | REQUIRED | Every item; string identifier | quote resolver, product/variation IDs | Active catalog; SKU unique namespace |
| F-09 | Quantity | REQUIRED | Every item; positive bounded integer | canonical order line quantity | No fulfilled/returned quantity seeding |
| F-10 | Requested delivery date | CONDITIONAL | Delivery workflow requires it; date | item requested date / shipment grouping | Valid domain date; not actual delivery |
| F-11 | Delivery destination | CONDITIONAL | Non-pickup flow; structured address/region | canonical destination resolver/snapshots | Region hierarchy consistency |
| F-12 | Recipient name/phone/note | CONDITIONAL | Delivery requires recipient info | order/shipment snapshots | Validate and minimize PII |
| F-13 | Payment method | CONDITIONAL | Required where order API requires selection | active `payment_methods` through service | Active and eligible for delivery/role |
| F-14 | Source price/line total/order total | VALIDATION-ONLY | If source provides | quote comparison only | Backend amount authoritative |
| F-15 | Discount/voucher reference | CONDITIONAL | Only recognized canonical voucher/policy | order pricing/voucher service | Arbitrary discount is prohibited |
| F-16 | Payment event amount/date | EVIDENCE-REFERENCE | Genuine payment claimed | PaymentService/proof flow | Cannot create verified balance from values alone |
| F-17 | Payment proof | EVIDENCE-REFERENCE | Payment event requires evidence | private media/payment transaction | Hash, ownership, type and authorization |
| F-18 | Target order/payment/shipment state | CONDITIONAL | Option B source declares target | orchestrator only | Versioned enum; reachable canonical path only |
| F-19 | Courier identity | NOT-REQUIRED | Import cannot assign | dispatch service only | Existing actor workflow |
| F-20 | Stock source/location | PROHIBITED-DIRECT-INPUT | Never authoritative input | server `resolveStockSource` | Client request may only be checked/rejected |
| F-21 | Platform order/invoice number | SYSTEM-GENERATED | Always | `orders.order_no` allocator | `D-MMYY#####`; never imported |
| F-22 | Import actor/batch/idempotency | SYSTEM-GENERATED | Every operation | import persistence | Server generated/stored, not user-supplied |

## 4. Reconciliation of the 45 reference fields

The labels below preserve the reference sequence as supplied; they do not preserve fixed positions in a future template. “Manual export fields” refers only to the protected export contract and does not create matching import fields.

| # | Reference field | Original export column | Proposed workbook mapping | Disposition | Classification / reason |
|---:|---|---|---|
| 1 | No | A | No writable field; UI/server-resolved or validation-only | Remove | NOT-REQUIRED; row number is parser locator only |
| 2 | No Faktur | B | Pesanan.source_invoice_ref | Retain as metadata | CONDITIONAL source invoice; not canonical invoice |
| 3 | Tgl Order | C | Pesanan.source_transaction_date | Conditional | Source business date metadata; not `created_at` |
| 4 | Agen | D | SERVER agent scope | Server-resolve | Actor/authorized branch scope |
| 5 | Korsal | E | Pesanan.expected_korsal_ref | Conditional | Validate attribution; derive where possible |
| 6 | Sales | F | Pesanan.expected_sales_ref | Conditional | Resolve stable account identity and policy |
| 7 | No. Telp Sales | G | No writable field; UI/server-resolved or validation-only | Remove from identity | VALIDATION-ONLY if present; never unique identity |
| 8 | Konsumen | H | Pesanan.buyer_reference | Replace | REQUIRED buyer reference; name alone ambiguous |
| 9 | No. Telp Konsumen | I | UI validation hint | Conditional | Reconciliation hint only after authorized identity resolution |
| 10 | Alamat Konsumen | J | No writable field; UI/server-resolved or validation-only | Replace | Optional buyer snapshot; delivery destination is separate |
| 11 | Kode Kue | K | Items.sku | Retain/normalize | REQUIRED SKU/product reference per item |
| 12 | Jenis Kue | L | No writable field; UI/server-resolved or validation-only | Remove as authority | DERIVED catalog label; mismatch warning only |
| 13 | Kategori Kue | M | No writable field; UI/server-resolved or validation-only | Remove as authority | DERIVED catalog category |
| 14 | Harga Kue | N | Items.source_unit_price | Reconciliation only | Backend price authoritative |
| 15 | Qty | O | Items.quantity | Retain | REQUIRED new order quantity |
| 16 | Total | P | Items.source_line_total | Reconciliation only | Derived backend line total |
| 17 | Ongkir | Q | No writable field; UI/server-resolved or validation-only | Reconciliation only | Server shipping quote, not client fee |
| 18 | Diskon | R | Pesanan.voucher_code | Conditional reference | Only canonical voucher/policy can apply |
| 19 | Total Pembayaran | S | No writable field; UI/server-resolved or validation-only | Reconciliation only | Server-derived order total |
| 20 | Total Bayar | T | No writable field; UI/server-resolved or validation-only | Evidence-backed reconciliation | Cannot directly create paid amount |
| 21 | Sisa | U | No writable field; UI/server-resolved or validation-only | Derived/reconciliation | Canonical collectible/ledger values govern |
| 22 | Metode Pembayaran | V | Pesanan.payment_method | Conditional | Resolve active method and eligibility |
| 23 | Status Pembayaran (Saat Transaksi) | W | Pesanan.source_payment_status | Retain as source snapshot | Not canonical current payment state |
| 24 | Posisi Uang (Saat Transaksi) | X | No writable field; UI/server-resolved or validation-only | Remove unless reporting need proven | No direct financial effect; report contract controls |
| 25 | Update Status Pembayaran | Y | Pesanan.target_payment_status | Conditional target | Option B through PaymentService only |
| 26 | DP | AA | Pesanan.dp_amount / PaymentEvents | Evidence-required | Genuine amount/evidence and verification flow |
| 27 | Cicilan 1 | AB | PaymentEvents event | Evidence-required | Payment event, not a spreadsheet mutation |
| 28 | Tgl Cicilan 1 | AC | PaymentEvents.declared_event_date | Evidence-reference | Date validated against genuine event/evidence |
| 29 | Pelunasan | AD | PaymentEvents event | Evidence-required | PaymentService and verification |
| 30 | Tgl Pelunasan | AE | PaymentEvents.declared_event_date | Evidence-reference | Canonical paid/verified time is system-owned |
| 31 | Tgl Kirim | AH | Pesanan.delivery_date / Items.requested_delivery_date | Conditional | Requested item delivery date |
| 32 | Alamat Kirim | AI | Pesanan.address_line | Retain/resolve | Structured destination, workflow-dependent |
| 33 | Wilayah Kirim / maps | AJ | Pesanan latitude/longitude (never fetch link) | Replace | Resolve structured region; untrusted link never fetched |
| 34 | Nama Penerima | AK | Pesanan.recipient_name | Conditional | Shipment snapshot |
| 35 | No. Hp Penerima | AL | Pesanan.recipient_phone | Conditional | Shipment snapshot, string-preserved |
| 36 | Catatan | AM | Pesanan.source_order_notes | Retain as provenance only | No canonical write; source note cannot be treated as order/shipment note |
| 37 | Status Pengiriman | AN | Pesanan.target_shipment_status | Conditional target | Option B; dispatch transitions only |
| 38 | Driver | AO | No writable field; UI/server-resolved or validation-only | Remove as direct assignment | Dispatch-authorized assignment only |
| 39 | No Telp. Driver | AP | No writable field; UI/server-resolved or validation-only | Remove | Not needed; never resolve courier by phone |
| 40 | Hampers | AQ | No writable field; UI/server-resolved or validation-only | Derived | Catalog/product attribute |
| 41 | Provinsi | AR | Pesanan.province_id | Conditional | Region resolver, parent hierarchy checked |
| 42 | Kota/Kabupaten | AS | Pesanan.regency_id | Conditional | Region resolver constrained by province |
| 43 | Kecamatan | AT | Pesanan.district_id | Conditional | Region resolver constrained by regency |
| 44 | Kelurahan/Desa | AU | Pesanan.village_id | Conditional | Region resolver constrained by district |
| 45 | Status Pesanan | AV | Pesanan.target_order_status | Conditional target | Option B through legal lifecycle only |

The export-only protected fields **Z Update Posisi Uang**, **AF Keterangan Pelunasan**, and **AG Total Bayar Pelunasan** are not retained as writable manual import fields. They remain protected on the existing export and are excluded from the 45 numbered import-reference fields. Any payment evidence or reconciliation need is separately modeled above. Source initial status is preserved as provenance, never written into the immutable initial report snapshot after creation.

## 5. Alternatives and proposed structure

| Alternative | Benefits | Costs / risks | Recommendation |
|---|---|---|---|
| A — Single worksheet | Familiar, quick; straightforward Google Sheets read | Repeats order-level data; grouping errors; awkward multi-payment/shipment | Accept for simple source migration with strict grouping validation |
| B — Multi-sheet Orders + Items (+ optional Evidence references) | Clear one-to-many order/items; less repetition; extensible | More user training and cross-sheet key validation | Best workbook structure for recurring/multi-item use |
| C — Minimal source + staged resolution UI | Strong identity, evidence and role controls; low manual system data | More UI steps and resolution effort | Recommended overall; pair with B when users need editable workbook |

### Proposed exact workbook schema (44 input columns)

`Petunjuk` is an instruction-only sheet with **0 input columns**. Data sheets and counts: `Pesanan` **29**, `Items` **7**, `PaymentEvents` **8** (44 total). All rows join on `source_transaction_ref`; one order can have multiple Items and PaymentEvents rows. These are proposed headers, not a locked template.

**Pesanan (29):** `source_transaction_ref` (REQUIRED stable source transaction key); `source_invoice_ref` (OPTIONAL external invoice); `source_transaction_date` (OPTIONAL provenance date/time and timezone); `buyer_type` (REQUIRED `consumer|crm`); `buyer_reference` (REQUIRED stable authorized account/CRM reference); `expected_sales_ref` (OPTIONAL validation-only); `expected_korsal_ref` (OPTIONAL validation-only); `payment_method` (REQUIRED active method); `dp_amount` (CONDITIONAL for eligible DP; creates pending payment only); `voucher_code` (OPTIONAL canonical voucher); `shipping_method` (CONDITIONAL server-revalidated option); `delivery_date` (CONDITIONAL order's initial delivery date); `address_id` (CONDITIONAL saved consumer address); `recipient_name` (CONDITIONAL); `recipient_phone` (CONDITIONAL); `address_line` (CONDITIONAL); `province_id` (CONDITIONAL); `regency_id` (CONDITIONAL); `district_id` (CONDITIONAL); `village_id` (CONDITIONAL); `postal_code` (OPTIONAL); `latitude` (OPTIONAL); `longitude` (OPTIONAL); `source_order_notes` (OPTIONAL); `source_order_status` (OPTIONAL reconciliation-only); `source_payment_status` (OPTIONAL reconciliation-only); `target_order_status` (CONDITIONAL Option B); `target_payment_status` (CONDITIONAL Option B); `target_shipment_status` (CONDITIONAL Option B).

**Items (7):** `source_transaction_ref` (REQUIRED parent key); `source_item_ref` (REQUIRED stable line key); `sku` (REQUIRED active catalog SKU); `quantity` (REQUIRED positive integer); `requested_delivery_date` (CONDITIONAL; at initial creation must match the order-level date); `source_unit_price` (OPTIONAL validation-only); `source_line_total` (OPTIONAL reconciliation-only).

**PaymentEvents (8):** `source_transaction_ref` (REQUIRED parent key); `source_payment_ref` (REQUIRED stable event key); `event_type` (REQUIRED allowlisted `initial_payment|down_payment|installment|settlement|additional_payment|cod_collection`); `payment_method` (CONDITIONAL); `amount` (REQUIRED positive amount); `declared_event_date` (CONDITIONAL source provenance, never canonical paid time); `evidence_ref` (CONDITIONAL private UI attachment/reference); `source_event_status` (OPTIONAL reconciliation-only).

### Rules and data dictionary

The minimum common new-order input is buyer type/reference, payment method, source transaction ref, item ref, SKU, and quantity; delivery/address and payment evidence are conditional on canonical method and destination. Required values are strings except quantity (positive integer) and amount (positive decimal in IDR). Dates use unambiguous ISO 8601 with declared timezone; phone/SKU/IDs stay strings to preserve leading zeros. Names/phone are not identity keys. `address_id` is valid only for an authorized saved consumer address; CRM order address follows the assisted-order contract. Region IDs must form a valid parent chain. Unknown fields are rejected or explicitly mapped; formulas are rejected. Source amount/status fields only compare against canonical service results.

A source date earlier than import time is allowed as provenance but does not backdate `orders.created_at`, `paid_at`, verification, commission, shipment, or delivery timestamps. If source target/status asserts an already-completed historical event, reject as historical migration. Source-date mismatches warn for reconciliation; report filters continue to use canonical `orders.created_at` in Asia/Jakarta.

One order has one destination and one initial delivery date in current `Create`. Item dates must equal that date at creation. Later split dates are only through existing authorized item reschedule rules (eligible OpenRoute/online or self_sub mode, status and actor restrictions); otherwise reject. Different per-shipment destinations and direct courier assignment are unsupported. Never accept stock source/location, commission values, platform invoice number, payment verified state, or actual fulfillment as writable fields.

## 6. Synthetic example datasets

All identifiers are fictional. These normalized rows illustrate expected outcomes; they are not runtime fixtures.

### Successful consumer order

`Pesanan`: `DEMO-TX-001 | DEMO-INV-001 | 2026-11-24T10:00:00+07:00 | consumer | DEMO-CONS-01 | [blank] | [blank] | cod | [blank] | [blank] | delivery | 2026-12-02 | [blank] | Rina Demo | 081200000001 | Jl. Contoh 1 | 31 | 3171 | 317101 | 31710101 | 12345 | [blank] | [blank] | Catatan contoh | [blank] | unpaid | diproses | unpaid | pending`.

`Items`: `DEMO-TX-001 | DEMO-LINE-001 | DEMO-CAKE-01 | 2 | 2026-12-02 | [blank] | [blank]`.

Expected: preview resolves identity and canonical price/stock; confirmation calls Create; one canonical order and line, generated platform invoice, canonical reservation and shipment; COD/payment status and any Stock Request follow current rules. Import does not mark paid or fulfill stock.

### Complex multi-item, CRM, DP and later operational work

`Pesanan`: `DEMO-TX-002 | DEMO-INV-002 | 2026-11-24T11:00:00+07:00 | crm | DEMO-CRM-07 | DEMO-SALES-01 | DEMO-KORSAL-01 | down_payment | 50000 | [blank] | delivery | 2026-12-03 | [blank] | Budi Demo | 081200000002 | Jl. Sampel 2 | 31 | 3171 | 317101 | 31710102 | 12345 | [blank] | [blank] | Dua item | [blank] | unpaid | diterima | partially_paid | pending`.

`Items`: `DEMO-TX-002 | DEMO-LINE-01 | DEMO-CAKE-02 | 1 | 2026-12-03 | 125000 | 125000`; `DEMO-TX-002 | DEMO-LINE-02 | DEMO-COOKIE-01 | 2 | 2026-12-03 | 25000 | 50000`.

`PaymentEvents`: `DEMO-TX-002 | DEMO-PAY-01 | down_payment | down_payment | 50000 | 2026-11-24T11:05:00+07:00 | attach:DEMO-EVIDENCE-01 | submitted`.

Expected: CRM path uses CreateAssisted, no Sub stock, order remains CRM scoped even if later linked to a consumer; DP initializes pending transaction and only real privately attached evidence can enter existing verification workflow. Multiple items form one order. Finance and fulfillment actions remain pending for authorized roles; declared target is not forced.

### Synthetic invalid/rejection matrix

| Case | Input defect/example | Expected validation and canonical effects |
|---|---|---|
| Missing buyer | empty `buyer_reference` | Reject; no order or reservation |
| Ambiguous identity | display name only | Require stable scoped resolution; no fuzzy match |
| Cross-Agent attribution | seller belongs to another Agent | Reject without exposing foreign record |
| Unknown SKU | `DEMO-NOT-FOUND` | Reject; no order |
| Inactive SKU | retired catalog entry | Reject at preview/apply |
| Invalid quantity | 0, negative, fractional | Reject |
| Insufficient stock | quantity exceeds current sellable | Show estimate; apply recheck blocks; no partial reservation |
| Stale stock | changed after preview | Invalidate preview and revalidate |
| Price mismatch | source amount differs from quote | Reconciliation warning; canonical price governs; no tolerance/blocking threshold is invented here |
| Duplicate identity exact | same Agent/source/ref and same fingerprint | Return existing mapped order; no duplicate effects |
| Duplicate identity changed | same key, changed payload | Conflict; no overwrite/replay |
| Missing evidence | bank/DP event with no proof | Await evidence; never paid |
| False paid target | source declares paid without verified ledger | Unreachable; canonical unpaid/pending state remains |
| Illegal shipment target | `terkirim` without dispatch/proof | Await authorized workflow or reject as unreachable |
| Historical completion | source claims past delivered/verified event | Reject as excluded historical migration |
| Date mismatch | source date differs from created date | Preserve provenance and report date; reconciliation warning |
| Multi-destination shipment | different item addresses | Reject or require separately authorized source transactions |

## 7. Validation and examples policy

Reject formula cells, ambiguous dates/currency, duplicated or conflicting order identity, unresolved/ambiguous buyer/product, inactive item/method, hierarchy mismatch, impossible target transition, price/total mismatch outside allowed policy, insufficient actual stock, and invalid region hierarchy. Preview values are estimates; confirmation re-resolves all mutable facts. Synthetic examples are not fixture data and create no test or runtime behavior.

## 8. v0.3 — Final Evidence & Template Handoff

**CLOSE-01 — exact proposed field inventory (44 user-input columns).** Technical header IDs below are exactly the normalized field names already proposed in §5. `R`=REQUIRED, `O`=OPTIONAL, `C`=CONDITIONAL, `V`=VALIDATION-ONLY, `RC`=RECONCILIATION-ONLY. Blank means omit or complete in UI; never silently infer identity, price, stock, payment verification, or target state. `Konsumen` account order uses `Create`; `CRM` assisted order uses `CreateAssisted` and remains CRM-scoped.

### `Pesanan` — worksheet 1, 29 columns; headers at row 1, first input row 2

| No. | Position | Exact header / Field ID | Indonesian label | Class / required condition | Type, format, allowed values, example | Resolution, validation, canonical / DB mapping, error behavior |
|---:|:---:|---|---|---|---|---|
| 1 | A | `source_transaction_ref` | Referensi Transaksi Sumber | R; every transaction; unique within source and stable across retries | Text; `[A-Z0-9._-]`, 1–100; `SRC-001` | Parent key; duplicate/blank blocks; import item identity only, not order column |
| 2 | B | `source_invoice_ref` | No. Faktur Sumber | O; when source invoice exists | Text ≤191; `INV-001` | Provenance + identity component; no replacement of `orders.order_no`; conflict on same identity changed payload |
| 3 | C | `source_transaction_date` | Tanggal Transaksi Sumber | O; when source declares transaction date | ISO-8601 date/time with explicit offset; `2026-11-24T10:00:00+07:00` | Provenance only; mismatch warning; never maps to `orders.created_at` |
| 4 | D | `buyer_type` | Jenis Pembeli | R; every transaction | Enum `consumer|crm`; `consumer` | Resolves canonical path `Create` vs `CreateAssisted`; no fallback; unknown value blocks |
| 5 | E | `buyer_reference` | Referensi Akun / CRM | R; every transaction | Text stable ID/referral/account reference; `USR-DEMO-01` | Scoped resolver; if consumer must be active in actor's permitted scope; if CRM must be active and owned/in scope. Ambiguous/missing blocks |
| 6 | F | `expected_sales_ref` | Referensi Sales (Validasi) | O; only when source asserts Sales attribution | Text stable ID/ref; `SALES-DEMO-01` | Validation-only against canonical hierarchy; no attribution override; mismatch blocks |
| 7 | G | `expected_korsal_ref` | Referensi Korsal (Validasi) | O; only when source asserts Korsal attribution | Text stable ID/ref; `KORSAL-DEMO-01` | Validation-only; server resolves hierarchy; mismatch blocks |
| 8 | H | `payment_method` | Metode Pembayaran | R; every transaction | Text allowlist returned by template metadata; examples `cod`, `bank_transfer`, `down_payment` | Resolve active `payment_methods`; canonical Create rechecks eligibility; unsupported/inactive blocks |
| 9 | I | `dp_amount` | Nominal DP | C; required iff method=`down_payment` | Decimal IDR, >0 and < canonical total; `50000` | Create input; DB initial `dp_amount`, pending payment transaction; never `paid_amount`; invalid amount blocks |
| 10 | J | `voucher_code` | Kode Voucher | C; only when applying active supported voucher | Text; `VOUCHER-DEMO` | Canonical voucher resolution/consume; no manual discount fallback; invalid/exhausted blocks |
| 11 | K | `shipping_method` | Metode Pengiriman | C; if customer selects non-default available option | Text provider/service option from live quote; e.g. `pickup` | Quote server validates by destination/Agent; no courier assignment; unavailable blocks/reselect in UI |
| 12 | L | `delivery_date` | Tanggal Kirim Pesanan | C; required for delivery methods requiring a date | ISO `YYYY-MM-DD`; `2026-12-02` | Order-level Create date applied to initial items; no backdate; invalid blocks |
| 13 | M | `address_id` | ID Alamat Tersimpan | C; consumer buyer using an authorized saved address | Text/integer identifier; `ADDR-DEMO-01` | Consumer address resolver scoped to buyer; CRM path rejects address book per CreateAssisted; invalid blocks |
| 14 | N | `recipient_name` | Nama Penerima | C; required for delivery when not resolved from selected address | Text ≤255; `Rina Contoh` | Destination snapshot; UI may fill from selected authorized address with operator confirmation |
| 15 | O | `recipient_phone` | Telepon Penerima | C; required for delivery when not resolved from selected address | Text ≤32 preserving `+`/leading zero; `081200000001` | Snapshot only, never identity; UI may resolve from selected address; malformed blocks |
| 16 | P | `address_line` | Alamat Pengiriman | C; required for delivery unless address_id supplies it | Text ≤1000; `Jl. Contoh 1` | Checkout destination; one destination per order; no map URL fetch; missing blocks |
| 17 | Q | `province_id` | ID Provinsi | C; delivery destination needs region | Text ID; `31` | Region master; parent chain checked; may resolve from authorized saved address; invalid chain blocks |
| 18 | R | `regency_id` | ID Kota/Kabupaten | C; when province supplied | Text ID; `3171` | Must belong to province; otherwise blocks |
| 19 | S | `district_id` | ID Kecamatan | C; when regency supplied | Text ID; `317101` | Must belong to regency; otherwise blocks |
| 20 | T | `village_id` | ID Kelurahan/Desa | C; when district supplied | Text ID; `31710101` | Must belong to district; otherwise blocks |
| 21 | U | `postal_code` | Kode Pos | O; if known/required by destination policy | Text ≤16; `12345` | Snapshot metadata; UI may resolve from address; no inference from free text |
| 22 | V | `latitude` | Latitude | O; if known or required by quote | Decimal −90..90; `-6.200000` | Destination quote only; may resolve from selected saved address/approved geocoder, otherwise UI entry; invalid blocks quote |
| 23 | W | `longitude` | Longitude | O; if known or required by quote | Decimal −180..180; `106.816666` | As latitude; no arbitrary URL lookup |
| 24 | X | `source_order_notes` | Catatan Pesanan Sumber | O; if source has relevant note | Text ≤2000; `Contoh` | Import provenance only because active Create input has no order note field; sanitized text and shown for operator handoff |
| 25 | Y | `source_order_status` | Status Pesanan Sumber | O; when source status exists | Text; source vocabulary | Reconciliation-only provenance; never write canonical order status |
| 26 | Z | `source_payment_status` | Status Pembayaran Sumber | O; when source status exists | Text; source vocabulary | Reconciliation-only; never write canonical payment state |
| 27 | AA | `target_order_status` | Target Status Pesanan | C; only if Option B requested | Allowlisted canonical target; e.g. `diproses` | Orchestrator resolves legal path; unreachable rejects/awaits actor; no direct status SQL |
| 28 | AB | `target_payment_status` | Target Status Pembayaran | C; only if Option B requested | Allowlisted target `unpaid|pending_verification|partially_paid|paid` | PaymentService ledger determines state; evidence/Finance required; declaration alone never reaches target |
| 29 | AC | `target_shipment_status` | Target Status Pengiriman | C; only if Option B requested | Allowlisted shipment target `pending|in_transit|delivered` | Dispatch service/actor/evidence required; assignment/status cannot be imported directly |

### `Items` — worksheet 2, 7 columns; headers at row 1, first input row 2

| No. | Position | Exact header / Field ID | Indonesian label | Class / required condition | Type, format, allowed values, example | Resolution, validation, canonical / DB mapping, error behavior |
|---:|:---:|---|---|---|---|---|
| 1 | A | `source_transaction_ref` | Referensi Transaksi Sumber | R; every line | Text exactly matching Pesanan key; `SRC-001` | Parent FK to one Pesanan row; orphan/cross-order reference blocks batch |
| 2 | B | `source_item_ref` | Referensi Item Sumber | R; every line, unique within transaction | Text ≤100; `LINE-001` | Durable child identity; duplicate blocks; row number is locator only |
| 3 | C | `sku` | SKU Produk | R; every line | Text preserving zeros; active unique catalog SKU; `SKU-001` | Resolve product/variation via catalog; ambiguous/inactive/unknown blocks |
| 4 | D | `quantity` | Kuantitas | R; every line | Positive integer within canonical limit; `2` | `orders.Service.Create` line quantity; duplicate source line is rejected, not silently summed |
| 5 | E | `requested_delivery_date` | Tanggal Kirim Item | C; must equal Pesanan.delivery_date for initial Create | ISO date; `2026-12-02` | Current Create has one order date. Difference blocks initial import; eligible later reschedule is a separate authorized operation |
| 6 | F | `source_unit_price` | Harga Satuan Sumber | O/V; when source supplies price | Decimal IDR ≥0; `75000` | Compare with backend quote; no client-price write; tolerance policy error/warning surfaced |
| 7 | G | `source_line_total` | Total Baris Sumber | O/RC; when source supplies line total | Decimal IDR ≥0; `150000` | Compare with canonical unit price×quantity and order calculation; mismatch shown, canonical total wins |

### `PaymentEvents` — worksheet 3, 8 columns; headers at row 1, first input row 2

| No. | Position | Exact header / Field ID | Indonesian label | Class / required condition | Type, format, allowed values, example | Resolution, validation, canonical / DB mapping, error behavior |
|---:|:---:|---|---|---|---|---|
| 1 | A | `source_transaction_ref` | Referensi Transaksi Sumber | R; every payment event | Text matching Pesanan key; `SRC-001` | Parent FK to one Pesanan; orphan/cross-order event blocks |
| 2 | B | `source_payment_ref` | Referensi Pembayaran Sumber | R; every event; unique within transaction | Text ≤100; `PAY-001` | Durable event identity; duplicate blocks/replay uses prior mapping |
| 3 | C | `event_type` | Jenis Peristiwa Pembayaran | R; every event | `initial_payment|down_payment|installment|settlement|additional_payment|cod_collection` | Allowlist mapped to existing payment workflow; at most one `down_payment` event and it matches `dp_amount`; unsupported method/event rejects; COD collection is only a later authorized collection action; events are not proof of funds |
| 4 | D | `payment_method` | Metode Pembayaran Peristiwa | C; if event method differs from order or multiple eligible methods apply | Active method code | PaymentService eligibility checked against order; no silent substitution |
| 5 | E | `amount` | Nominal Pembayaran | R; every declared event | Positive decimal IDR; `50000` | Payment event submission only; one `down_payment` event must equal Pesanan.dp_amount and attach evidence to Create’s initial pending DP transaction (no second transaction); later cumulative events checked against canonical remaining; no `paid_amount` direct write |
| 6 | F | `declared_event_date` | Tanggal Peristiwa Sumber | C; when source declares date | ISO-8601 offset; `2026-11-24T11:00:00+07:00` | Provenance only; canonical submission/verification times are system-owned |
| 7 | G | `evidence_ref` | Referensi Bukti | C; mandatory for proof-requiring transfer/DP/installment/settlement | UI-issued opaque private upload token; `ATTACH-PLACEHOLDER` | Spreadsheet text alone is not evidence. UI attachment binds private media to order/transaction; missing evidence leaves awaiting action |
| 8 | H | `source_event_status` | Status Peristiwa Sumber | O/RC; if source has status | Source vocabulary string | Reconciliation only; never marks a payment verified/paid |

### Parent-child integrity and canonical relationship

```mermaid
erDiagram
  PESANAN ||--|{ ITEMS : source_transaction_ref
  PESANAN ||--o{ PAYMENT_EVENTS : source_transaction_ref
  ITEMS }o--|| CANONICAL_ORDER_ITEMS : resolves_to
  PESANAN ||--|| CANONICAL_ORDERS : creates_or_replays
  PAYMENT_EVENTS }o--o| CANONICAL_PAYMENT_TRANSACTIONS : submitted_through_authorized_flow
  CANONICAL_ORDER_ITEMS }o--|| CANONICAL_SHIPMENTS : shipment_id_after_canonical_grouping
  PAYMENT_EVENTS }o--o{ PRIVATE_EVIDENCE : UI_attachment_reference
```

`source_transaction_ref` joins every child to exactly one Pesanan key; duplicates in Pesanan, orphan rows, duplicate `(source_transaction_ref,source_item_ref)`, duplicate payment ref, conflicting parent metadata, or cross-order references reject affected transaction/batch before commit. One-to-many Items and PaymentEvents are supported. Canonical order IDs, order item IDs, payment transaction IDs, shipment IDs, stock source, shipping fee, order totals and verification states are resolved/generated by services and persisted in import mapping, not editable workbook columns.

**CLOSE-02 — supported compatibility boundary.** `Create` accepts multiple lines but one order-level `DeliveryDate`, destination, shipping option, buyer and server-resolved stock source. Creation groups items by `(requested delivery date, delivery mode, Sub owner)`; at Create all dates come from the same order-level date and mode/source are order-wide, so a normal import creates one shipment per order. The existing reschedule service can change/split eligible items later and therefore create multiple date-grouped shipments; this is not an import-time spreadsheet instruction. It is limited to allowed item/order state, reschedulable online/courier shipment, actor authorization, and existing route `PATCH /api/v1/orders/{order}/items/{item}/reschedule`. No direct per-item address, mode, stock source, courier, shipping fee, shipment identity, or proof is supported. Different destinations/modes/source buckets require separate canonical orders where business policy permits. No `Shipments` worksheet is warranted: current Create cannot apply its rows, and it would imply unsupported per-shipment inputs. The existing Items date remains a consistency check and must equal the order-level date.

| Workflow | Required input | Workbook location / grouping | Canonical path | Supported | Limitation |
|---|---|---|---|---|---|
| One/many simple products | source key, SKU, quantity | Items grouped by transaction ref | Catalog resolver + Create | Yes | Active SKU only |
| Variation product | variation's active unique SKU, quantity | Items row | Catalog resolves product+variation | Yes | Import never supplies raw variation ID as authority |
| Same SKU on distinct source lines | distinct `source_item_ref` | Separate Items rows | Separate canonical lines/reservations; totals computed per line | Yes | Duplicate refs rejected; no implicit aggregation |
| One order/multiple initial shipments | common delivery details | Order-level one date/mode/source | Canonical grouping function | One initial shipment for same order values | Multiple groups only through eligible later reschedule; no shipment sheet |
| COD | `payment_method=cod` | One Pesanan; optional COD collection event | Create + existing COD/payment path | Yes | COD status/Stock Request rules remain canonical |
| Bank transfer | method + evidence attachment if payment claimed | PaymentEvents one row per event (`initial_payment` attaches proof to Create’s initial full-transfer transaction; `down_payment` attaches proof to the initial DP transaction) | PaymentService/proof/Finance | Yes, pending steps | Amount/date declarations do not verify funds |
| DP/installments/settlement | DP amount and separate event refs/amounts | Pesanan + many PaymentEvents | Existing initiation/proof/verification path | Conditional | DP initial txn once; matching DP event is evidence for that transaction; later real events are separate; order total and ledger caps apply |
| Additional payment | event type/method/amount/proof | PaymentEvents | Existing payment service if eligible | Conditional | Not a generic balance mutation |
| Target paid/delivered | target fields and actual evidence/operations | Pesanan Option B fields | PaymentService or dispatch lifecycle | Conditional/awaiting actor | Targets can remain pending; never forced |

### Excel and Google Sheets usability handoff

Proposed filename `PrimeClassy_Import_Transaksi_v0.3.xlsx`; proposed Sheets name `PrimeClassy — Import Transaksi — v0.3`. Both are proposals pending template review and use identical `Petunjuk`, `Pesanan`, `Items`, `PaymentEvents` worksheet order. Row 1 headers; row 2 first data row. Blank template plus separate synthetic example workbook is recommended for low confusion; `Petunjuk` carries usage text and allowed values, while blank operational template contains no example PII. Final artifact count remains for review.

Freeze row 1, enable filters on data sheets, bold dark branded headers aligned to current PrimeClassy design system, visible required `*` in Indonesian display label (never appended to technical header), optional/conditional marker legend in `Petunjuk`. Freeze `Pesanan` A:D, `Items` A:C, `PaymentEvents` A:D. Suggested widths: IDs 24–32, dates 25, labels/notes/address 32–48, amount 18, quantity 12, status/method 22. Text formatting for every ID/SKU/phone/ref to preserve leading zeros; ISO date cells displayed `yyyy-mm-dd`; date-time with offset as text; IDR amounts `#,##0.00`; quantity integer. Dropdowns use live contract metadata for buyer type, payment method, target statuses and event type; do not hard-code account/catalog IDs or infer Agent hierarchy. Workbook validations improve usability only; backend validates again. There is no safe implicit default for buyer, payment method, SKU, quantity, address, amount, stock source, or status; omit/blank optional fields only. Derived values come from backend services and display in preview.

No macros, formulas in input cells, credentials, PII samples, live Google IDs, or direct evidence URLs. Protect header/instruction ranges and optionally lock non-input helper cells; do not claim spreadsheet protection is security. Proposed maximum workbook 5,000 data rows total and 100 columns remains a parser cap, not a business limit. In Sheets source reads require authorized Google identity and explicit read scopes; backend snapshots revision/fingerprint and rejects changed source at confirm. Never write import results back to source or create a feedback loop with the protected 48-column export. Full instructions must explain stable key joins, one transaction per Pesanan row, one item/payment event per child row, blank optional values, no repeated order totals, no status/paid claim as authority, and resolve issues in preview/UI.

## 9. CLOSE-03 — 34 synthetic workflow scenarios

All scenarios are documentation-only. Assumed synthetic quote fixture for arithmetic examples: active SKU DEMO-A price Rp75,000, DEMO-B Rp25,000; shipping quote Rp10,000; admin fee Rp0; no voucher, unless stated. This is sample master data, **not** a claim about production prices or a new formula. Canonical Create computes `total = subtotal - canonical voucher discount + canonical shipping quote + canonical admin fee`; PaymentService owns paid/outstanding values. For inventory examples use expressly synthetic starting availability Agent 10 units and Sub 5 units; reservation reduces sellable availability but not physical quantity. Official fulfillment later reduces physical quantity and records movement; cancellation before fulfillment releases reservation. Actual requests always re-resolve live master data and stock.

Abbreviations in the table: `C`=consumer path/Create and consumer-owned visibility; `CRM`=assisted path/CreateAssisted, CRM owner/Agent visibility; `R(q)`=reserve q units from server-resolved canonical target, available decrements q, physical unchanged; `F(q)`=authorized physical fulfillment later, physical decrements q and movement is recorded; `P`=pending/verified state only through PaymentService and genuine evidence; `S`=shipment created/grouped by canonical grouping key; `W`=authorized warehouse/dispatch/Finance follow-up. Each valid scenario's preconditions are active same-Agent identity/SKU, unique source refs, permitted actor, and fresh preview; otherwise the applicable validation rejects before canonical effect.

### Successful-input scenarios S01–S18

| ID / scenario | Synthetic input reference and preconditions | Canonical validation, account/product/pricing | Inventory and financial effect | Shipment, target, visibility, progress and authorized follow-up |
|---|---|---|---|---|
| S01 Single-item COD | Pesanan `SRC-S01`, consumer `USR-C01`, `cod`; Items `LINE-1/SKU-A/1` | C; active SKU-A resolves simple product; Rp75,000 subtotal + quote Rp10,000 = Rp85,000 total | Agent R(1): available 10→9; physical 10 unchanged; COD is not paid cash confirmation | One S; `diproses` if canonical create gives it; Agent Stock Request/warehouse chain W; consumer sees order |
| S02 Multi-item COD | `SRC-S02`; Items A/1 and B/2 with distinct item refs | C; both active simple SKUs; subtotal Rp125,000, shipping Rp10,000, total Rp135,000 | Agent R(3); available 10→7; physical unchanged | One initial S for common date/mode; COD Stock Request where canonical rules apply; no payment verification inferred |
| S03 Bank Transfer | `SRC-S03`, consumer, bank_transfer; PaymentEvents `PAY-1/initial_payment/85000/ATTACH-PLACEHOLDER` | C; active method and Rp85,000 canonical quote | R(1); event declaration alone does not alter paid ledger | One S; proof attaches through UI/private media and Finance verifies; progress awaiting verification; consumer sees own order |
| S04 DP | `SRC-S04`, down_payment, `dp_amount=30000`; one SKU-A | C; canonical total Rp85,000; DP 0<30,000<85,000 | R(1); Create opens one pending DP transaction, `paid_amount=0`; matching PaymentEvents DP row attaches evidence to that same transaction, never creates a second DP txn | One S; target `partially_paid` waits genuine evidence and authorized verification; consumer owns order |
| S05 DP with installment | `SRC-S05`, DP 30,000; events DP 30,000 then installment 25,000, each distinct ref/evidence placeholder | C; each amount positive; cumulative 55,000≤85,000 | R(1); ledger changes only per verified event | One S; each event chronology retained as provenance; Finance W; progress partial until verified |
| S06 DP with settlement | `SRC-S06`, DP 30,000; events DP 30,000 and settlement 55,000 | C; event refs unique; verified sum may reach 85,000 | R(1); no double-counting of initial DP declaration | One S; paid target only after both genuine events verified; canonical invoice/payment snapshots follow services |
| S07 Multi-item / shipment split | `SRC-S07`, A/1 + B/1, same delivery date initially; afterward authorized reschedule B to later date while eligible | C; initial canonical subtotal Rp100,000; each source line compared | R(2), available 10→8; physical unchanged until fulfillment | Create initially one S. Later existing reschedule service may split B into second S only if courier/online eligible, order/item state open and actor authorized. Import target waits; no workbook-declared shipment split |
| S08 Registered consumer | `SRC-S08`, `buyer_type=consumer`, stable `USR-C08`, SKU-A/1 | C; same-Agent/account scope exact; canonical Rp85,000 | R(1) from resolved target | One S; visible by consumer `konsumen_id` scopes across order/detail/invoice/payment/tracking subject to role rules |
| S09 Existing CRM customer | `SRC-S09`, `buyer_type=crm`, owned `CRM-09`, permitted Sales/SKS/Korsal/Agen | CreateAssisted validates owner/Agent, CRM active, CRM path has no saved consumer address; price canonical | R(1) Agent inventory; CRM cannot select Sub | One S; CRM owner/Agent/staff view; consumer visibility none (`konsumen_id=0`); target ops W |
| S10 Linked CRM identity, account purchase | `SRC-S10`, resolve CRM-10 link to USR-C10; explicitly select `buyer_type=consumer`, buyer ref USR-C10 | C; no name/phone matching; linked ID is resolver provenance; no dual CRM attribution | R(1) from consumer's server-resolved target | One S; visible as account order; CRM provenance stays import metadata. If operator instead selects CRM, S09 applies; no automatic path switch |
| S11 Sales attribution check | `SRC-S11`, consumer ref; expected Sales same-Agent owner; SKU-A/1 | C; hierarchy revalidated; expected field validation-only, Create derives permitted attribution | R(1) | One S; normal consumer+authorized Sales visibility; mismatch blocks with no order |
| S12 Korsal attribution check | `SRC-S12`, expected same-Agent Korsal chain | C; hierarchy validated, not client-assigned | R(1) | One S; standard role scope; no commission insertion by import; canonical lifecycle derives commission |
| S13 SKS/Sub stock | `SRC-S13`, eligible buyer/actor/resolver in Sub-owned workflow, SKU-A/1 | Canonical account order and role allow Sub source; stock source not workbook field | Sub R(1): sellable 5→4, physical unchanged | Self-sub shipment/mode as resolved; at authorized shipment `dikirim`, F(1) consumes reservation/physical and movement; no Agent warehouse request |
| S14 Agent stock | `SRC-S14`, eligible actor/consumer and Agent target SKU-A/1 | C; canonical resolve Agent bucket | Agent R(1): available 10→9, physical unchanged | Standard shipment; COD Agent Stock Request → warehouse handover → coordinator receipt; F only at official stage |
| S15 Voucher | `SRC-S15`, SKU-A/1 and active eligible `VOUCHER-DEMO` | Voucher is resolved, locked/consumed canonically; source discount not input; illustrative configured discount Rp5,000 | R(1); subtotal 75,000, shipping 10,000, canonical total Rp80,000 if canonical voucher yields 5,000 discount | One S; payment/status based on canonical result; invalid/used voucher aborts whole canonical create |
| S16 Hampers catalog item | `SRC-S16`, SKU of an active product whose catalog metadata identifies hampers | C; product resolves by active SKU; no separate `hampers` input | R(quantity); standard reservation | One S; hampers attribute is derived/display-only. Unsupported/inactive SKU rejects |
| S17 Target paid with evidence | `SRC-S17`, bank-transfer order; target_payment_status=paid; genuine private evidence attached in UI | C; canonical total Rp85,000; declaration target does not bypass evidence | R(1); amount moves paid only after PaymentService and authorized Finance verification | One S; initial progress awaiting verification; after verification target may reconcile paid; order visible to account; no payment proof is represented by the placeholder token |
| S18 Target delivered | `SRC-S18`, valid consumer order, target shipment/order delivered | C; target legal path evaluated; canonical price and order creation succeed | R(1); physical unchanged until operational fulfillment | One S initially pending. Status remains awaiting warehouse/dispatch assignment and delivery proof/verification; then authorized path may reach target. Example is valid input, not instant delivered success |

### Invalid or conditional scenarios S19–S34

| ID / scenario | Synthetic input and validation | Expected canonical, inventory and financial effect | Visibility/progress and required response |
|---|---|---|---|
| S19 Unknown SKU | Items SKU=`SKU-UNKNOWN` | Catalog resolution fails before Create; no order, reservation, payment, shipment or commission | Item validation error; no visibility effect; correct SKU and re-preview |
| S20 Ambiguous customer | buyer_reference is display name `Rina Demo` only | Stable identity unresolved; no canonical or financial effect | Block; require explicit scoped account selection; do not fuzzy match |
| S21 Invalid Agent attribution | expected_sales_ref points to another branch | Hierarchy mismatch; no Create/reservation | Safe scope error; do not disclose other Agent record |
| S22 Cross-Agent account | Consumer/CRM identifier belongs to another Agent | Server-side buyer scope rejects; no order or stock effect | 404/forbidden-safe behavior per route; no existence oracle |
| S23 Insufficient stock | Valid item quantity 11 against synthetic availability 10 | Preview shortage; confirm rechecks and rejects; no partial reservation/order | `stock_changed`/insufficient-stock resolution; select supported quantity or wait for stock |
| S24 Invalid price | negative/non-numeric source price or line total | Reject malformed/negative values. A positive source-vs-quote difference is a reconciliation warning; backend quote remains authoritative and no tolerance threshold is invented | Correct source or review the variance; never import source price |
| S25 Invalid payment amount | DP≤0 or DP≥total; payment event amount≤0 or above canonical transaction amount | Canonical Create rejects invalid DP; payment service rejects event outside its amount/remaining rules; no paid amount mutation | Field error; correct amount and attach genuine evidence; never infer paid state |
| S26 Missing payment proof | Transfer/DP payment claim has no private attachment | Order may be created if canonical flow permits, but payment stays pending/unpaid; no verified ledger effect | `awaiting_evidence`/`evidence_required`; authorized submitter attaches evidence, Finance verifies |
| S27 Duplicate source transaction | Same Agent/source/invoice or stable ref, same payload | Existing import mapping returned; no repeated domain effects | Replay is shown as existing canonical order, not new success; scoped view only |
| S28 Same identity, changed payload | Same source key but item/buyer/amount fingerprint differs | Conflict; no overwrite/replay/order side effect | `source_identity_conflict`; authorized reconciliation/new identity process, no silent edit |
| S29 Invalid shipment grouping | Items specify differing date from Pesanan, or user tries per-item address/mode/source | Import schema rejects unsupported split before Create; no stock/payment/order effect | Explain one order-level destination/date/mode/source; separate permitted orders or later authorized reschedule |
| S30 Missing required delivery address | delivery method needs destination and no valid address_id/address/region | Quote/Create validation fails; no committed order/reservation | Complete address in UI or source, then re-preview |
| S31 Unsupported target status | target `completed_fake` or unreachable `terkirim` without legal path | Source target rejected; no direct status write; order not created if target is required for batch eligibility, or create remains awaiting only if policy allows | `target_state_unreachable`; authorized actor/evidence required |
| S32 Historical event/date claim | Source date old but no past event claim is allowed provenance; source claims already delivered/verified before import | Date alone is allowed warning. Historical completed event import is rejected; no backdated order/payment/stock/commission | Explicit warning vs out-of-scope rejection; no canonical mutation for rejected record |
| S33 Source changed after preview | Google revision/fingerprint or XLSX normalized source changes | Confirmation rejected before domain write; no reservation/payment/order | `source_changed`; resnapshot/map/validate/preview |
| S34 Stock changed after preview | Availability/target changes between preview and confirm | Canonical service re-resolves and locks; insufficient capacity aborts, no stale target substitution | `stock_changed`; refresh preview; no partial reservation or physical movement |

Synthetic evidence labels such as `ATTACH-PLACEHOLDER` are inert documentation strings. They are not upload tokens, files, payment proof, or acceptable verification evidence. For every success row, reservation and physical stock effects remain separate as defined above; payment is always submitted/verified through real authorized workflows; commissions arise only through canonical lifecycle; order-level formula and shipping quote are service-owned.

### Complete synthetic dataset — simple S01

Headers are the exact 29/7/8-column sheets in §8. Blank cells are empty strings. Example fixture master data above yields Rp85,000 total; no live data is represented.

`Pesanan` row: `SRC-SIMPLE-01 | INV-SIMPLE-01 | 2026-11-24T10:00:00+07:00 | consumer | USR-DEMO-01 | [blank] | [blank] | cod | [blank] | [blank] | delivery | 2026-12-02 | [blank] | Rina Contoh | 081200000001 | Jl. Contoh 1 | 31 | 3171 | 317101 | 31710101 | 12345 | [blank] | [blank] | Catatan contoh | [blank] | unpaid | diproses | unpaid | pending`.

`Items` row: `SRC-SIMPLE-01 | LINE-001 | SKU-A | 1 | 2026-12-02 | 75000 | 75000`.

`PaymentEvents`: no rows (COD collection is a later authorized business event, not a pre-declared receipt). Expected result: one account order, generated PrimeClassy invoice, Agent reservation 1 (available 10→9; physical unchanged), canonical COD state and applicable Stock Request, one initial shipment, consumer-owned view. Target delivered cannot be reached until official fulfillment/dispatch evidence.

### Complete synthetic dataset — complex multi-item, multi-payment, multi-shipment follow-up

`Pesanan` row: `SRC-COMPLEX-01 | INV-COMPLEX-01 | 2026-11-24T11:00:00+07:00 | consumer | USR-DEMO-02 | [blank] | [blank] | down_payment | 30000 | [blank] | delivery | 2026-12-03 | [blank] | Budi Contoh | 081200000002 | Jl. Sampel 2 | 31 | 3171 | 317101 | 31710102 | 12345 | [blank] | [blank] | Dua item | [blank] | unpaid | diterima | paid | pending`.

`Items` rows: `SRC-COMPLEX-01 | LINE-001 | SKU-A | 1 | 2026-12-03 | 75000 | 75000`; `SRC-COMPLEX-01 | LINE-002 | SKU-B | 2 | 2026-12-03 | 25000 | 50000`.

`PaymentEvents` rows: `SRC-COMPLEX-01 | PAY-001 | down_payment | down_payment | 30000 | 2026-11-24T11:05:00+07:00 | ATTACH-PLACEHOLDER-1 | submitted`; `SRC-COMPLEX-01 | PAY-002 | installment | bank_transfer | 40000 | 2026-11-25T11:00:00+07:00 | ATTACH-PLACEHOLDER-2 | submitted`; `SRC-COMPLEX-01 | PAY-003 | settlement | bank_transfer | 65000 | 2026-11-26T11:00:00+07:00 | ATTACH-PLACEHOLDER-3 | submitted`.

Illustrative subtotal=75,000+(2×25,000)=125,000; quote=10,000; admin fee=0; total=135,000. Declared event sum=135,000, but canonical paid remains zero until each actual payment is submitted with genuine evidence and verified; declared events are not ledger entries. Agent reservation is 3 (available 10→7; physical unchanged). Create initially groups both items in one shipment (one requested date/mode/source/address). If one item later needs another date, authorized actor may invoke the existing reschedule route while item/order/provider state remains eligible, producing a second shipment; that follow-up is not encoded as a second initial shipment in workbook. Sales/warehouse/dispatch/Finance authority remains normal; consumer sees the order because `konsumen_id` is the selected buyer. `target_payment_status=paid` and any delivered target remain awaiting reconciliation until actual authorized effects occur.


### Explicit persistence map and defaults

Every one of the 44 typed fields is first stored in protected normalized import payload/provenance (`transaction_import_items.normalized_payload` and source identity fields) with redacted diagnostic events. Only validated service inputs map to canonical tables below; source metadata does not become an order column. No silent default exists for buyer, SKU, quantity, payment, date, address, amount, attribution, evidence or target. Blank means absent and triggers required/conditional validation. Server-derived values are not spreadsheet columns.

| Input field(s) | Canonical resolution/persistence |
|---|---|
| `source_transaction_ref`, `source_invoice_ref`, `source_transaction_date`, `source_item_ref`, `source_payment_ref`, all source status/price/amount/date declarations | Import identity/provenance/event only; never overwrite canonical values. Source date is not `orders.created_at`; source invoice is not `orders.order_no`. |
| `buyer_type`, `buyer_reference` | Consumer path resolves to `orders.konsumen_id`; CRM path resolves to `orders.crm_customer_id` and `konsumen_id=NULL`; `orders.agent_id` derived. `placed_by_user_id` is actor-owned. |
| `expected_sales_ref`, `expected_korsal_ref` | Import validation only; canonical create derives `orders.sales_id`/`orders.korsal_id` from consumer or CRM owner relationship. |
| `payment_method` | Resolve `payment_methods.id` → `orders.payment_method_id`; PaymentService creates `payment_transactions`. |
| `dp_amount` | Canonical Create writes `orders.dp_amount` and initiates the pending payment transaction. |
| `voucher_code` | Canonical voucher row via quote/create; `orders.voucher_id`, `discount_amount`; no raw discount write. |
| `shipping_method` | Checkout quote/provider resolution; persisted shipment provider/mode and canonical quote fee (`orders.shipping_fee_amount`, first shipment fee snapshot per grouping). |
| `delivery_date` | `orders.delivery_date_estimate`; initial `order_items.requested_delivery_date` is derived from this order-level value. |
| `address_id`, `recipient_name`, `recipient_phone`, `address_line`, region IDs, `postal_code`, `latitude`, `longitude` | Authorized destination resolver; `orders.source_address_id`, recipient/address/region/coordinate snapshots and region ID columns (`province_id`, `regency_id`, `district_id`, `village_id`, `postal_code`). CRM-assisted path rejects `address_id`. |
| `source_order_notes` | Import provenance/UI review only; active `orders.Input` has no order note field, so do not claim it was saved to canonical order. Keep visible in import result for operator handoff or require operator to transfer only via an existing authorized order-note workflow if one exists. |
| `target_order_status`, `target_payment_status`, `target_shipment_status` | Import target state/checkpoint only; actual `orders.status`, `orders.payment_status`, `shipments.status` change only through canonical services. |
| `sku`, `quantity` | Resolve SKU to `order_items.product_id`/`product_variation_id`; snapshot into SKU/name/price/fee/subtotal columns; quantity initializes original/fulfilled quantity; server resolves `stock_source`, `sub_location_id`, `requested_delivery_date`, reservation rows and `shipment_id`. |
| `requested_delivery_date` | Validation equals Pesanan date at initial Create; canonical `order_items.requested_delivery_date` comes from order-level Create date; later reschedule is separate service write. |
| `source_unit_price`, `source_line_total` | Import comparison only; canonical `order_items.unit_price_snapshot`, `subtotal_snapshot` are quoted by backend, not copied from source. |
| `event_type`, `payment_method` on event, `amount`, `declared_event_date`, `evidence_ref`, `source_event_status` | Event intent/provenance remains import checkpoint. An `initial_payment` or `down_payment` evidence attachment is associated with the canonical payment transaction initiated by Create; later payment events require existing PaymentService operation. `payment_transactions.amount/status`, proofs, verification, and `orders.paid_amount/remaining_amount/payment_status` are service-owned. Evidence itself is private media, never a spreadsheet URL. |

`initial_payment` is for evidence against the pending initial bank/transfer payment created by canonical Create; at most one and amount must equal canonical amount. `down_payment` is evidence against the one initial pending DP transaction; at most one and amount must equal `dp_amount`. These events attach evidence to existing transactions and do not create duplicate payment transactions. Subsequent installment/settlement/additional-payment rows are accepted only when an existing authorized payment operation supports them. `cod_collection` is an operational declaration only and cannot be applied as a collected payment through import. A UI flow must not offer unsupported payment-event application.
