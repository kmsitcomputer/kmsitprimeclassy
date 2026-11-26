# IMPORT-TD-001 — Owner Decision and Design Approval Assessment

**Version:** 0.3 · **Status:** PROPOSED · **Architecture Lock:** PENDING · **Design Lock:** PENDING · **Implementation Authorization:** NOT GRANTED

## 1. Locked Owner requirements

| ID | Locked requirement | Design disposition |
|---|---|---|
| BR-001 | New transactions only | Canonical new order path; no historical import |
| BR-002 | Excel XLSX source | XLSX adapter in API/frontend proposal |
| BR-003 | Google Sheets source | Configured read adapter; source-read capability must be verified |
| BR-004 | 45 columns reference baseline | Reconciled field-by-field; no fixed contract |
| BR-005 | Final structure/count not locked | Template alternatives remain proposals |
| BR-006 | Transaction belongs in relevant account | Stable identity and Agent scope; CRM link affects future authorization only |
| BR-007 | Official business rules | `docs/05-BUSINESS-RULES.md` remains authoritative |
| BR-008 | Official operational workflows | Existing payment/warehouse/dispatch/return actors retained |
| BR-009 | Actual current stock | Re-resolve and reserve canonical live inventory at apply |
| BR-010 | Reserve/deduct/transfer via official workflow | Agent and Sub effects mapped separately |
| BR-011 | Option B target-state behavior | Target reachability orchestration; no direct status writes |
| BR-012 | No parallel transaction engine | Import is adapter/coordinator around canonical services |
| BR-013 | No bypass of authorization/approval/verification | Existing roles/services stay authoritative |
| BR-014 | No duplicate transaction/business effect | Durable source identity, replay and reconciliation proposal |
| BR-015 | Existing 48-column export/sync unchanged | Preserved; export contract not edited by import |
| BR-016 | Template follows workflow | Recommended staged source + normalized multi-sheet option |
| BR-017 | Import transactions are canonical PrimeClassy transactions | `Create`/`CreateAssisted` and later official service paths |

## 2. Technical proposals, not Owner decisions

1. Separate external source invoice identity from generated PrimeClassy `order_no`.
2. Use source business date as import provenance; preserve system timestamps and preserve verified `orders.created_at` reporting semantics.
3. Use additive import batch/item/event persistence, subject to schema and privacy preflight.
4. Resolve stable consumer/CRM identity; preserve CRM link future-authorization-only semantics and existing consumer order scope.
5. Recheck price, hierarchy, source revision and stock at apply; stale preview requires new preview.
6. Use a bounded per-transaction coordinator and reconciliation states; no new broker unless evidence warrants one.
7. Start with conservative, configurable worker concurrency as a proposal, not a measured performance claim.

These proposals are submitted for Main Architect/Owner design review. None establishes Architecture Lock, Design Lock, or implementation authority.

## 3. Evidence limitations and closure

| Limitation | Evidence/status | Design treatment |
|---|---|---|
| RECON-001/002 source reports unavailable in this workspace | Supplied context only; not independently reviewed here | Preserve only claims corroborated by active source/docs or RECON-003 closure |
| Local DB contains three orders and no CRM order/link | VERIFIED-DB aggregate from RECON-003 | Source rule verified: CRM link changes future authorization only; no consumer history bridge |
| Not every relevant table column/constraint was inventoried | VERIFIED-DB scope limitation | Targeted relevant schema preflight completed read-only; no migration performed |
| All workflow combinations lack live examples | VERIFIED-DB scope limitation | Acceptance tests use synthetic isolated test DB; no runtime coverage claim |
| Exact Google Sheets source-read scopes/quota path | UNVERIFIED | Inspect existing client and credentials policy before adapter implementation |
| Source business date report semantics | No canonical source-date field; canonical order reports use `created_at`; source date remains provenance |
| Current live sequence value not inspected | Source allocator verified, value not queried | No design dependence on current sequence value |

These are technical preflight conditions, not unresolved business choices.

## 4. Approval needs

**NO ADDITIONAL OWNER BUSINESS DECISION REQUIRED.** Existing locked decisions determine business behavior. Main Architect/Owner review is still needed to accept or revise technical architecture and the proposed template direction before Architecture Lock/Design Lock. Implementation authorization remains explicitly not granted.

Architecture Lock prerequisites: approved canonical service boundaries; CRM visibility policy; Option B semantics; persistence and idempotency model; source adapter security; notification/export preservation; explicit failure/recovery behavior.

Design Lock prerequisites: accepted workflow field contract and template; API/RBAC scope; schema proposal after targeted preflight; retention/privacy policy fit; acceptance evidence plan; no contradictions with locked business rules.

## 5. Traceability index

### Q01–Q30 readiness reconciliation

The corrected RECON-003 baseline is 30 requirements: READY 14, CONDITIONAL 5, ADAPTER REQUIRED 2, ORCHESTRATION REQUIRED 3, TECHNICAL GAP 3, EVIDENCE GAP 1, NOT APPLICABLE 2, BUSINESS CONFLICT 0. This is RECON capability readiness, not implementation progress. Detailed per-requirement evidence and acceptance criteria are in the final report and the design documents.

| Q IDs | Domain / design disposition | Primary document |
|---|---|---|
| Q01–Q02 | Canonical order and Agent scope | Technical Design §§3–4 |
| Q03, Q17 | Buyer/CRM create paths and canonical `konsumen_id` view; link service OTP operability reconciliation recorded | Domain Reconciliation §§2, 7 |
| Q04–Q09 | Catalog, pricing, stock reservation/fulfillment | Domain Reconciliation §3 |
| Q10–Q11 | Payment event, evidence and verification | Domain Reconciliation §4 |
| Q12–Q14 | Shipment, dispatch and commission | Domain Reconciliation §5 |
| Q15 | Canonical invoice | Technical Design §6; Domain §5 |
| Q16 | Source business date technical gap | Technical Design §6 |
| Q18 | Preserve Sheets export | API Spec §5; Domain §5 |
| Q19–Q20 | XLSX/Sheets adapters | API Spec §§1–2 |
| Q21–Q23 | Durable progress, retry, event dedupe | Orchestration §§3–5 |
| Q24–Q25 | Cancellation/return/refund | Domain §§3–4; Orchestration §2 |
| Q26–Q27 | Source identity/provenance gaps | Technical Design §6; Orchestration §3 |
| Q28–Q29 | CSV/historical migration out of scope | Technical Design §1 |
| Q30 | Targeted schema preflight complete; no migration | Technical Design §6; Roadmap Unit 01 |

Individual classifications (primary classification per requirement):

| ID | Requirement | Evidence / design reference | Classification | Remaining work |
|---|---|---|---|---|
| Q01 | Canonical order creation | `orders.Service.Create`; Technical Design §3 | READY | Import adapter invokes service |
| Q02 | Actor/Agent scope | `orders/read.go`, Create policy; Technical Design §4 | READY | Enforce on proposed endpoints |
| Q03 | Buyer/CRM identity | `CreateAssisted`; Domain §2 | READY | CRM order stays in CRM owner/Agent scope |
| Q04 | Active product/variation | Quote resolver; Domain §3 | READY | Resolve at preview and apply |
| Q05 | Canonical price/fees | Quote and item snapshots; Domain §3 | READY | Source numbers cross-check only |
| Q06 | Discount/voucher policy | Canonical quote/create; Domain §3 | READY | No arbitrary imported discounts |
| Q07 | Stock reservation | Reservation service and lock rules; Domain §3 | READY | Use canonical reservation path |
| Q08 | Physical fulfillment | Stock Request/handover workflows; Domain §3 | READY | Authorized human operational steps |
| Q09 | Movement ledger | `stock_movements`; Domain §3 | READY | No import-side direct ledger writes |
| Q10 | Payment initiation/record | PaymentService; Domain §4 | CONDITIONAL | Method/evidence-specific service path |
| Q11 | Verification, DP, settlement | Proof/Finance services; Domain §4 | CONDITIONAL | Real evidence and authorized verifier |
| Q12 | Shipment grouping | `create.go:589–632`; Domain §5 | READY | Canonical grouping key |
| Q13 | Courier assignment/delivery | Dispatch policy; Domain §5 | CONDITIONAL | Existing assignment/proof actors |
| Q14 | Commission generation | Order/dispatch lifecycle; Domain §5 | READY | Never import commission values |
| Q15 | Canonical invoice | `support.go:305–345`; Technical Design §6 | READY | Keep generated platform number |
| Q16 | Source business date/report semantics | No canonical source-date field verified; Technical Design §6 | CLOSED BY DESIGN | Preserve `created_at` report period; source date is provenance |
| Q17 | Role-specific account visibility | `read.go:57–80,228+`; Domain §2 | READY | Preserve canonical consumer scope; role tests are implementation acceptance |
| Q18 | Preserve Sheets export | 48-field query/catalog; API Spec §5 | READY | No query/header/protection changes |
| Q19 | XLSX adapter | No transaction XLSX adapter found | ADAPTER REQUIRED | Build bounded parser and snapshot |
| Q20 | Google Sheets import adapter | Export exists; import read path not established | ADAPTER REQUIRED | Verify existing client scopes then snapshot reader |
| Q21 | Durable batch progress | No import persistence found; Orchestration §4 | ORCHESTRATION REQUIRED | Add durable staging/checkpoints |
| Q22 | Safe retry/reconciliation | Canonical idempotency is scoped; Orchestration §3–4 | ORCHESTRATION REQUIRED | Reconcile uncertain service commits |
| Q23 | Notification/integration dedupe | Domain events exist; Orchestration §5 | ORCHESTRATION REQUIRED | Stable import event identity/retry |
| Q24 | Cancellation | Canonical lifecycle; Domain §3 | READY | Invoke lifecycle only |
| Q25 | Returns/refunds | Review/financial services; Domain §4 | READY | Preserve review, evidence and payout flow |
| Q26 | Source invoice uniqueness | No import identity constraint; Technical Design §6 | TECHNICAL GAP | Add scoped durable identity |
| Q27 | Import provenance/audit persistence | No import record; Technical Design §6 | TECHNICAL GAP | Add minimal protected provenance and audit |
| Q28 | CSV ingestion | Not owner-approved mandatory source | NOT APPLICABLE | Excluded pending separate scope |
| Q29 | Historical transaction import | BR-001 excludes | NOT APPLICABLE | Excluded |
| Q30 | Targeted relevant schema preflight | Live DB read-only inspection; Technical Design §6 | EVIDENCE CLOSED | Core dependency columns/keys inspected; no migration performed |

### R3-01–R3-12 dispositions

| Gap | Disposition |
|---|---|
| R3-01 live schema | EVIDENCE CLOSED for material schema/constraints and targeted relevant columns |
| R3-02 source identity/duplicates | DESIGN SPECIFIED; additive source identity still to implement |
| R3-03 durable recovery | DESIGN SPECIFIED; import persistence/work coordinator still to implement |
| R3-04 payment integrity | EVIDENCE CLOSED; canonical PaymentService/evidence flow required |
| R3-05 inventory integrity | EVIDENCE CLOSED; Agent/Sub workflow design in Domain §3 |
| R3-06 business date | RESOLVED; provenance only, reports retain canonical created_at |
| R3-07 CRM visibility/linking | Future-only/no-history policy verified; checked-in CRM OTP issuer/verifier chain has a source-level operability gap; no policy bypass proposed |
| R3-08 export mapping | EVIDENCE CLOSED; preserve 48-column query/catalog and manual fields |
| R3-09 Sheets ingestion | ADAPTER REQUIRED; source-read auth preflight |
| R3-10 XLSX ingestion | ADAPTER REQUIRED |
| R3-11 notification batch | DESIGN REQUIRED; dedupe/retry under existing event policy |
| R3-12 target state graph | EVIDENCE CLOSED for source paths; target orchestration specified |

### TD-01–TD-14 disposition

| TD | Status | Document |
|---|---|---|
| TD-01 canonical transaction integration | PROPOSED; service signature/context preflight | Technical Design §3 |
| TD-02 ownership and CRM visibility | RESOLVED; future authorization only | Domain §2 |
| TD-03 actual inventory | PROPOSED; follows canonical locks and lifecycle | Domain §3 |
| TD-04 payment integrity | PROPOSED; real evidence and PaymentService only | Domain §4 |
| TD-05 Option B orchestration | PROPOSED; target reachability matrix | Orchestration §2 |
| TD-06 idempotency/recovery | PROPOSED durable mapping/checkpoint | Orchestration §§3–4 |
| TD-07 invoice identity | PROPOSED source/platform identity separation | Technical Design §6 |
| TD-08 business date | RESOLVED; provenance only | Technical Design §6 |
| TD-09 source adapters | PROPOSED XLSX and Sheets | API Spec §1 |
| TD-10 workflow template | PROPOSED alternatives and field mapping | Data Contract §§2–6 |
| TD-11 API/frontend | PROPOSED | API Spec §§3–5 |
| TD-12 schema/persistence | PROPOSED; targeted read-only preflight complete; migration remains future work | Technical Design §6 |
| TD-13 notification/integrations | PROPOSED; event dedupe and export preservation | Orchestration §5; API §5 |
| TD-14 roadmap | PROPOSED, seven linear units | Roadmap |

## 6. Evidence quality and approval state

RECON-003 live aggregates and schema are **VERIFIED-DB**; Go service behavior and SQL paths are **VERIFIED-SOURCE**; locked rules are **VERIFIED-DOC**; export mapping is **VERIFIED-CROSS** plus **OWNER-VERIFIED** for no-change obligation. Template, APIs, persistence and coordinator are **PROPOSED**. CRM future-only/no-history policy is **VERIFIED-DOC** and consumer `konsumen_id` visibility is **VERIFIED-SOURCE**. The checked-in Go CRM OTP issuance/verification path is incomplete for a successful link (**VERIFIED-SOURCE** finding; no runtime test). Import can hand off read-only resolution of an already linked ID and explicit consumer-vs-CRM create paths; it must not implement a link bypass or claim link operability. No implementation or testing was performed.


## 7. v0.3 — Final Evidence & Template Handoff closure record

**CLOSE-01 CLOSED:** exact proposed header positions, Indonesian labels, field IDs, classes, conditions, data formats/examples, resolver/error rules and crosswalk are in Data Contract §§4, 8. Proposed count remains 44 (29+7+8); it is not Owner-locked.

**CLOSE-02 CLOSED WITH DOCUMENTED CANONICAL LIMITATION:** relationship keys and one-to-many Items/PaymentEvents are in Data Contract §8. `Create` supports multiple items and payment events use separate rows; initial Create is single destination/date/mode/server-selected stock source and yields one shipment group. Multiple shipment dates require a distinct authorized post-create reschedule path when eligible. No shipment worksheet added because the service does not consume per-shipment declarations.

**CLOSE-03 CLOSED:** 18 success/conditional and 16 invalid/conditional scenarios S01–S34 with expected effects and complete synthetic simple/complex datasets are in Data Contract §9. Illustrative master data and evidence placeholders are not runtime facts or proof.

**CLOSE-04 EVIDENCE CLOSED; TECHNICAL RECONCILIATION REQUIRED FOR CRM LINK OPERABILITY:** Domain §7 cites exact active Go source and locked §27 policy. Official no-history policy is clear, while the current Go link OTP issuer/verifier chain does not demonstrate a successful link (the issuer stores a zero hash and returns no OTP code; generic issue route rejects `crm_link`). No runtime test was run. Import handoff therefore supports read-only resolution of an existing link only, explicit `Create` consumer path or `CreateAssisted` CRM path, and no link action/bypass. This source limitation does not block producing the import template or import UI mockup; CRM link repair is outside this documentation-only scope.

**CLOSE-05 CLOSED:** Data Contract §8 gives workbook/Sheets production rules; API/Frontend Spec §6 gives production handoff for eight visual screens using existing dashboard conventions. Import UI resolves existing links read-only and does not initiate CRM linking. No final workbook, live Sheet, HTML mockup, route implementation, tests or approval was created.

Crosswalk note: legacy Sheets export retains its protected manual fields at Z, AF and AG; these are not writable import inputs. Its 48-column order, first-item order aggregates and blank subsequent order-level aggregates remain unchanged.

All five closures are documentation design evidence only. Architecture Lock, Design Lock and Implementation Authorization remain pending. No additional Owner business decision is identified.

**Handoff determination:** template and import UI mockup specifications can proceed using explicit consumer-vs-CRM order creation and read-only lookup of an existing persisted link. The import UI handoff intentionally excludes CRM link/unlink actions. A future mockup or implementation of CRM linking itself must wait for a separate technical reconciliation of the OTP issuer/verifier path; no business decision or OTP bypass is requested.
