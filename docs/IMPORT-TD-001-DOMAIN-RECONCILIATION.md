# IMPORT-TD-001 — Domain and Workflow Reconciliation

**Version:** 0.3 · **Status:** PROPOSED · **Architecture Lock:** PENDING · **Design Lock:** PENDING · **Implementation Authorization:** NOT GRANTED

## 1. Evidence boundary

RECON-003 verified the local development DB read-only: 128 tables; 11 canonical roles; 52 active products, 48 active variants, 79 unique product/variant SKUs; two Sub locations; 194 stock movements; three orders (13 items), three shipments and three payment transactions; 19 active CRM customers, none linked to a consumer and no CRM-originated order. Thus live aggregates demonstrate schema and current states, not complete state-machine coverage. RECON-003 is the verified source for those aggregates; this document does not claim production evidence or runtime tests.

Core source: `backend/internal/orders/create.go`, `support.go`, `read.go`, `payment.go`, `financial.go`; `backend/internal/checkout/quote.go`; `backend/internal/inventory/reserve.go`, `stockrequests.go`; `backend/internal/dispatch/shipments.go`; `backend/internal/crm/link.go`. Locked invariants: `docs/05-BUSINESS-RULES.md` §§2–11, 16–20.

## 2. Account ownership, attribution and visibility (TD-02)

Stable user IDs and authorized referral/CRM relations identify accounts; display names and phone matches alone are not identity. Every resolved actor, buyer, CRM owner, seller and beneficiary must be in the authorized Agent hierarchy. Do not create accounts during import unless an existing creation workflow explicitly supports that action; current order import design does not.

| Role | Ownership relation | Existing route/API and scope | Import visibility / technical requirement |
|---|---|---|---|
| Super Admin | Global authorized administration | `/orders`, order API; `scopedWhere` global | Import batch visibility global only under existing policy; canonical order globally visible |
| Agen | Own Agent branch | Order API; `orders.agent_id` | Branch orders, stock and reports; actor branch derived server-side |
| Korsal | Same-Agent hierarchy/attribution | Order list/detail; `korsal_id`, `sales_id`, qualifying consumer chain | Show only established downline slice; source attribution must match current authorization |
| Sales | Own sales and qualifying same-Agent consumer chain | Order list/detail; `sales_id` or qualifying consumer relationship | Own attributed canonical orders; no arbitrary seller assignment |
| SKS (`sales-kurir-sub`) | Sales ownership plus Sub location ownership | Orders and Sub operational routes; same role scope | Own canonical order visibility; Sub location derived from actor; CRM order cannot use Sub stock |
| Konsumen | `orders.konsumen_id` | `/orders`, consumer order API; `konsumen_id=user` | Sees only orders with matching `konsumen_id`; CRM link does not expose historical CRM-origin orders |
| Admin | Agent operational scope, role-specific financial restrictions | `/orders`; `agent_id`; policy hides restricted financial datasets | Only own Agent scope; import access if order-creation policy authorizes; no import-granted verification/approval |
| Keuangan | Agent financial scope | Orders/payment/report endpoints; `agent_id` | Canonical financial view; payment verification remains existing Finance authority |
| Gudang | Operational order queue | `/warehouse/orders/diproses`; only eligible `diproses` with no courier/self executor | No imported financial projection; normal stock-request/handover workflow |
| Koordinator Kurir | Agent branch dispatch | Dispatch/assignment APIs; branch `agent_id` | Existing dispatch queue/assignment scope; import cannot assign courier |
| Kurir | Assigned courier/shipment only | Courier dispatch APIs; assigned courier record | No generic order detail; only minimized assigned delivery surface |

Routes are established in `frontend/src/router/routeDefs.ts` and API registration; exact per-role import placement remains an implementation preflight. Backend policy is authoritative. `orders/read.go:57–80` defines generic scopes; `CanView` at 228+ gates detail. This matrix does not broaden visibility.

### CRM authorization and historical visibility

Verified source: `CreateAssisted` validates CRM owner/Agent/actor and creates through canonical `Create`, with `crm_customer_id` and `KonsumenID=0` (`create.go:313–373`). Consumer list/detail filter by `konsumen_id` (`read.go:57–65`, 238–267). Locked OD-04 and source comments establish future-authorization-only/no-history semantics. The checked-in Go OTP issuance/verifier path does not demonstrate successful linking (CLOSE-04 §7 below). The local snapshot has no linked CRM consumer or CRM order; this is not runtime coverage.

Do not add a historical visibility bridge. CRM-origin orders remain in CRM owner/Agent/staff scopes supported by canonical policy; consumer list/detail/invoice/payment/tracking continue to use `orders.konsumen_id`. Linking never rewrites an order or adds it to the consumer historical order set. This is a verified compatibility constraint, not an import gap.

## 3. Product, pricing and inventory (TD-03)

Catalog is global, Agent inventory is branch-scoped. Simple products require product SKU; variation products require active variation SKU; the `catalog_skus` namespace makes SKU unique across both. Resolve active product/variation server-side. Source price/fees are validation-only; backend quote and snapshots govern. Discounts/vouchers only through policy-supported pricing services.

### Canonical stock source and formula

`orders.Service.resolveStockSource` (`support.go:107–166`) resolves source from actor/buyer relationship and owned active Sub location. Client source/location is not authority. Locked formulas in `docs/05-BUSINESS-RULES.md`: Agent Sellable = Transit + eligible Factory Plan − Agent Reserved; Sub Sellable = Sub Physical − active Sub Reserved. `product_stocks` legacy rows are not the authoritative live bucket where warehouse inventory exists.

| Workflow | Trigger/actor | Canonical service | Available / reserved effect | Physical effect / ledger | Recovery |
|---|---|---|---|---|---|
| Agent order | Canonical order create | `LockReservationTargets`, reserve primitive | Sellable decreases by reserved quantity | No physical decrease at reservation; immutable reserve movement | Reconcile order item + reservation before replay |
| Agent fulfillment proposal | Eligible order in `diproses`; authorized warehouse flow | Stock Request proposal/approval services | Commitment retained until accepted handover | Gudang hands over; Koordinator Kurir confirms; transit decreases, shipping increases, reserved releases atomically | Resume same request/item; locking read and idempotent operation |
| Agent shipment/delivery | Dispatch service and assigned actor | Shipment/item transition | No second reserve | Shipping inventory represents fulfilled physical path; transition/audit guarded | Check item/shipment state and movement before retry |
| Sub order | SKS for self or own referral buyer | Owned Sub location + `LockSubReservationTargets` / `ReserveSubStock` | Sub sellable decreases by active reservation | Physical remains until shipment begins | Reconcile unique reservation per order item |
| Sub shipment | Authorized `self_sub` progression | `dispatch.Service` consumes reservation at `dikirim` | Reservation consumed | Sub physical decreases once; movement recorded | Verify item transition and reservation-consumed state |
| Pre-fulfillment cancellation/quantity reduction | Authorized lifecycle | Order lifecycle service | Reservation released | No artificial physical addition | Idempotent release keyed to item lifecycle |
| Post-fulfillment cancellation | Authorized lifecycle | Cancellation reversal | Commitment reconciled | Shipping → Transit once | Check reversal movement and cancellation state |
| Return/restock | Review/return workflow | Return/dispatch services | Reservation not recreated arbitrarily | Restock only when official return stage says so | Return item/ledger reconciliation |

Agent Stock Request is created for COD orders starting `diproses` and Agent-sourced items. Locked workflow requires warehouse handover and Koordinator Kurir receipt; Admin approval is only an exception path. Sub requests are excluded. Partial approvals/fulfillment preserve request/item identity. No direct stock or movement writes by import.

Preview: SKU/product/variant, quantity, server-resolved source, estimated sellable, required reservation, estimated post-reserve available, shortage, Stock Request/fulfillment dependency, shipment grouping and requested target reachability. Estimates are not commitments. Confirmation re-resolves price, hierarchy, stock and source under the same locks as checkout. If stock changes, invalidate preview and require re-preview; do not substitute another Agent/Sub bucket.

## 4. Payment and financial integrity (TD-04)

PaymentService is sole writer of `orders.paid_amount`, `remaining_amount`, and `payment_status` (`payment.go` header and operations). It locks Order first; proof and verification are separate. Active local methods were COD, bank transfer, and DP; gateway methods observed inactive in RECON. Method eligibility depends on actor, delivery and existing policy.

| Source concept | Canonical treatment |
|---|---|
| Initial payment status / money position | Immutable source declaration; never overwrites `order_initial_report_items` snapshot |
| Paid/remaining totals | Reconciliation only; derive from canonical transactions/verified ledger |
| DP/installment/settlement rows | Require actual event, amount, date and genuine evidence; submit through existing payment flow |
| Proof reference/upload | Private evidence reference tied to correct order/payment transaction; duplicate fingerprint check; no public URL trust |
| Finance verification | Authorized Finance workflow; importer cannot self-verify or grant authority |
| COD collection | Existing COD mark/proof/confirmation actions; no import-side balance mutation |
| Refund | Existing return/refund obligation, review and payout workflow; no import compensation |

Source chronology is retained separately from canonical `paid_at` and verification time. Do not fabricate timestamps to satisfy a source target. The order initial report snapshot is written on creation and not recomputed as current state. Order-level payment truth must not be summed once per item in reports.

## 5. Shipment, commission, invoice and reporting

Shipment canonical grouping key is Order + requested delivery date + compatible delivery mode + Sub owner (`orders/create.go:589–632`; locked §11). Different dates/modes/owners produce separate shipments. Import supplies requested address/date/recipient, not actual delivery, courier assignment or proof. Delivery completion requires assigned actor and evidence under dispatch policy. Commission rows originate from item snapshots and lifecycle; import must not calculate/insert them.

Platform invoice is `orders.order_no`, globally serialized by settings row lock, formatted `D-MMYY#####`, collision-checked and never reused (`orders/support.go:305–345`). Source invoice is external trace identity and must not be substituted. Reporting uses `orders.created_at` as transaction/order period (`reporting.go:168–220`, `reports.go`, `reports2.go:490–500`); report-day boundaries use Asia/Jakarta (`reports2.go:644–648`). Sheets export selects `o.created_at` and applies Asia/Jakarta filters (`google_sheets_worksheet.go:16,56–70,102–130`). Source date is protected provenance only. Never backdate canonical, payment, commission, delivery or report timestamps. Mismatch yields a warning; assertions of prior completed/paid/fulfilled events are rejected as historical migration. The 48-column export remains unchanged.

## 6. Transaction parity and gaps

| Capability | Existing official path | Import parity / gap |
|---|---|---|
| Account ownership/visibility | Role predicates and CRM owner checks | Resolve same identifiers; CRM link changes future authorization only |
| Pricing/discount/voucher | Canonical quote/create | Requote at apply; source amounts cross-check |
| Reservation/physical stock | Inventory lock, Stock Request, handover, Sub consumption | No direct quantity/movement writes |
| Payment/proof/verification | PaymentService and proof tables | Only genuine evidence and existing authorized actors |
| Shipment/delivery | Canonical grouping and dispatch | No direct status, assignment, or proof creation |
| Commission/invoice/snapshot | Order/dispatch services | Generated through canonical lifecycle |
| Reports/export | Agent/role scopes, snapshots, 48-field Sheets | Canonical order joins; preserve export and avoid CRM inner-join loss |
| Audit/notifications | Domain activity and notification helpers | Import source correlation and dedupe required |
| Cancellation/return/refund | Separate lifecycle and approvals | Continue official processes; no generic rollback |

Material conditional limitations: no live CRM order sample; remaining implementation checks are exact Go command signatures/context, Sheets source-read scopes/quota, and worker execution design. Relevant core schema/keys, report-date behavior, and CRM visibility policy are verified.

## 7. v0.3 — CRM linking evidence and account-view closure (CLOSE-04)

Evidence classification: **VERIFIED-DOC** for BR-006 and `docs/05-BUSINESS-RULES.md` §27 OD-03/OD-04; **VERIFIED-SOURCE** for Go service behavior and consumer order surfaces; **VERIFIED-DB** for nullable unique `crm_customers.linked_konsumen_id`, order `crm_customer_id`/`konsumen_id`, and link/OTP event relationships from the v0.3 targeted preflight. No runtime scenario is claimed; the local snapshot had no CRM-origin orders or linked CRM customers.

| Claim | Exact evidence and behavior |
|---|---|
| Official policy | `docs/05-BUSINESS-RULES.md:274–287` §27: CRM is a contact/prospect, not a fabricated User; assisted CRM order is allowed under seller authority; OD-03 requires verified account control + OTP + audit and forbids inferred linking; OD-04 revocation changes future authorization only and never rewrites history. §27a: OTP is single-use, expired/rate-limited/replay-protected; CI-05 cross-Agent linking rejected. |
| Source declares semantics | `backend/internal/crm/link.go:24–28`: link/unlink change FUTURE authorization only and append link-event history. This is a source comment consistent with OD-04, not a separate rule that every future CRM-origin order must be consumer-visible. |
| Candidate/account scope | `backend/internal/crm/link.go:73–112`: LinkCandidates only active, undeleted, unlinked `konsumen` accounts in the same Agent and seller referral reach; phone/email masked. `:134–163`: OTP issue checks CRM write scope, consumer role, same Agent, referral reach and verified channel. |
| Link OTP implementation limitation | `backend/internal/crm/link.go:203–228`: `IssueLinkOtp` stores `strings.Repeat("0",64)` as `code_hash` and returns only challenge ID/expiry/max attempts; no generated code or delivery call is present in this function/handler (`handlers_crm_writes.go:549–597`). Generic `consent.Service.VerifyOtp` checks HMAC of submitted code at `backend/internal/consent/consent.go:212–267`; the exposed issue route `backend/internal/api/glm_laravel_only_routes.go:1607–1654` accepts only `purpose="assisted_return"` (`:1625–1628`). The active route set exposes that generic verifier (`:135`) but no verifier path that can populate a `crm_link` challenge's matching hash. Therefore the checked-in Go path does not demonstrate a usable successful CRM-link OTP flow. This is **VERIFIED-SOURCE**; it was not runtime tested. |
| Link authorization/uniqueness/audit | The `Link` handler/service gate exists (`handlers_crm_writes.go:599–652`; `link.go:299–383`): it checks actor `canWrite`, consumer role, same Agent, `CanCapture` referral reach, non-archived CRM, not already linked, account not linked elsewhere, and challenge bound to exact customer/consumer/creator, purpose, verified/unconsumed/uninvalidated and within 15 minutes. It consumes challenge, sets `linked_konsumen_id`, inserts append link event, and logs activity. Because the checked-in issuer/verifier chain above does not produce a usable verified challenge, these are implemented guards but successful linking is not source-proven as operational. |
| Unlink | `backend/internal/crm/link.go:385–421`: owner or scoped Agent/Admin authority, clears link and appends an `unlinked` event with reason; no order write occurs. Business rule OD-04 additionally says historical records are never rewritten. |
| CRM order creation | `backend/internal/orders/create.go:311–373`: `CreateAssisted` verifies CRM customer owner/Agent/actor, rejects CRM saved-address IDs, sets `in.CRM`, sets `KonsumenID=0`, clears stock-source hints, then invokes canonical Create. CRM-origin order stores CRM identity, not linked consumer identity. |
| Consumer list and detail | `backend/internal/orders/read.go:57–65` consumer list predicate is `o.konsumen_id = ?`; `:228–270` `CanView` allows a consumer only when order `konsumen_id` equals viewer ID. No `crm_customer_id → linked_konsumen_id` join is present. |
| Invoice/payment | `backend/internal/api/handlers_order_invoice.go:38–46` and `backend/internal/api/handlers_payments.go:75–88` call `CanView` before rendering invoice or payment data. Therefore CRM-only order with null `konsumen_id` is not consumer-visible on those surfaces. |
| Dashboard/reporting | Consumer order/report query predicates use `konsumen_id`; CRM-safe staff/report joins are separately maintained (e.g. `backend/internal/reporting/reporting.go:192–220`; locked §20b/§27). No evidence supports an import-created consumer dashboard projection for CRM-only order. |
| Tracking | CRM assisted `konsumen_id=0` does not grant consumer access through order scope. No CRM-specific consumer tracking join was found in inspected source paths. Separate consumer shipment tracking endpoint behavior was not established by this targeted review (**UNVERIFIED**); do not claim a CRM tracking surface or expose one in import UI. |

### Determination of required scenarios

| Scenario | Canonical IDs and behavior | Visibility/result |
|---|---|---|
| Registered consumer order | `Create`, `konsumen_id=<consumer>`, `crm_customer_id=NULL` | Consumer can list/detail/invoice/payment/tracking subject to normal authorization; account view is canonical. |
| Unlinked CRM order | `CreateAssisted`, `konsumen_id=NULL/0`, `crm_customer_id=<CRM>` | CRM owner/Agent and ordinary staff scopes; consumer sees none. |
| Already-linked CRM record used for a new import | Resolver displays linked consumer identity. If consumer account is the intended buyer, operator explicitly selects `buyer_type=consumer` and that consumer reference; import calls `Create` and stores consumer ownership. If the transaction is explicitly CRM-assisted, select `buyer_type=crm`; `CreateAssisted` stores CRM identity and does not expose it to consumer. No silent conversion or dual attribution. | Both use one canonical order. CRM alias is import provenance only on consumer path; no direct ownership mutation or phone match. This is the proposed way to satisfy BR-006 while preserving separate official creation paths. |
| CRM order created before later link | Existing order remains CRM-origin, `konsumen_id` unchanged/null | OTP link does not backfill consumer list/detail/invoice/payment/tracking/dashboard; history remains unchanged. |
| CRM order created after link | If CRM-assisted, `CreateAssisted` still writes CRM identity and `konsumen_id=0`; if account order, use explicit consumer path | Neither source comment nor DB code changes CreateAssisted after linking. Access follows stored canonical buyer identity. |
| Cross-Agent link / invalid OTP | Link rejects wrong Agent/referral scope or unusable challenge; no row binding/event success | No import fallback; safe authorization failure. |
| Unlink/revocation | Scoped owner/Agent/Admin; clear only link, append event and reason | Future linked authorization ceases; CRM and consumer historical orders are not rewritten. |

**Final CRM verdict: TECHNICAL RECONCILIATION REQUIRED.** Locked OD-03/04 policy is clear: OTP-protected same-Agent link, future authorization only, no historical rewrite. Source contains the scope/link guards and consumer visibility predicates, but the checked-in Go OTP issuer/verifier evidence above is internally incomplete for a successful link. This is not a business-policy conflict and does not authorize bypassing OTP. For this import design, the UI may resolve an already-persisted `linked_konsumen_id` read-only; if the consumer account is the intended purchaser, operator explicitly selects `buyer_type=consumer` and `Create`. If the transaction is CRM-assisted, use `buyer_type=crm` and `CreateAssisted`, which sets `konsumen_id=0`; no consumer visibility is promised. Do not implement or mock a CRM linking action as part of import. The linking capability itself requires a separate source remediation before it can be claimed operable; that lies outside this documentation-only authorization. This preserves BR-006 for consumer-account purchases without a policy change, while retaining the CRM identity for CRM-assisted purchases.
