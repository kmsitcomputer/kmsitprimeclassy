# IMPORT-TD-001 — Implementation Roadmap and Acceptance Criteria

**Version:** 0.3 · **Status:** PROPOSED · **Architecture Lock:** PENDING · **Design Lock:** PENDING · **Implementation Authorization:** NOT GRANTED

This is a proposed linear plan, not authorization to implement. The seven proposed units are dependency ordered. Unit 04 includes canonical order creation and reservation; the task is documentation only and grants no implementation authorization.

| Unit | Scope / dependencies | Expected behavior and prohibited behavior | Database/security / required files | Scoped verification, acceptance and stop condition |
|---|---|---|---|---|
| 01 — Foundation, contract and schema | Approve design/template direction; targeted active schema review | Final workflow fields and aliases; verify existing API/service signatures, foreign keys, constraints, report/date semantics. Template contract proposed as 29 Orders, 7 Items, 8 PaymentEvents fields; schema preflight complete; no executable migration. | Targeted schema proposal; no mutation. Review Go route/service, DB model, policy and security locations. | Schema/constraint and contract review; stop on destructive requirement, unresolved owner rule or unsupported canonical path. |
| 02 — Durable persistence, idempotency and recovery | 01 | Add batch/item/event identity, stable source keys, preview versions, checkpoints, reconciliation and retry policy. No parallel business transaction tables or blind retry. | Additive migration only after separate implementation authorization; Agent scoping, minimal PII, safe retention, uniqueness and audit. | Future verification: real DB tests on isolated `primeclassy_testing`: uniqueness/concurrency/restart/unknown commit. Stop if replay can duplicate effects. |
| 03 — XLSX, Google Sheets, validation and preview | 01, 02 | XLSX and authorized Sheets produce same normalized model; validate/preview without domain writes. No CSV unless approved; no formulas, arbitrary URLs or source writes. | Parser/source modules, private snapshots, configured Google API client; bounded CPU/memory/quota. | Fixtures for malformed/oversize/formulas/leading zeros/dates/revision; preview mutation assertions; stop on unbounded parse or stale-source acceptance. |
| 04 — Account resolution, canonical order and actual reservation | 02, 03 | Resolve buyer/CRM/product/attribution; reprice/recheck stock; create by `Create`/`CreateAssisted`; preserve CRM future-authorization-only policy. No direct order/stock/payment SQL. | Order-import adapter and scoped service policy; no cross-Agent access, no name/phone-only identity. | Real DB role/Agent/CRM/SKU/idempotency and concurrent checkout tests; stop on unsupported CRM identity or scope or lock-order divergence. |
| 05 — Option B, payment, fulfillment and shipment | 04 | Per-transaction target state; genuine proof, Finance/warehouse/dispatch actions wait for existing actors; reconcile physical/financial effects. No status bypass, synthetic evidence or automatic compensation. | Existing services plus minimal coordinator; respect Order→request→inventory and canonical Agent/Sub ordering. | Focused DB concurrency, proof/verification, Stock Request/handover/Sub consumption, shipment and replay tests; stop on duplicate effect or unauthorized transition. |
| 06 — Frontend, reporting, notification and integration parity | 03–05 | Staged import UI, progress/results, role-aware canonical links; source date provenance preserves created_at reporting semantics; existing Sheets export unchanged. | Vue/API modules, audit/events through existing integration helpers; PII minimization and formula-safe result export. | Frontend type-check/build and scoped UI/API tests; 48-column export contract and event dedupe regressions; stop on role/data leak or export change. |
| 07 — Scoped acceptance and local readiness | 01–06 | Diff-first review, scoped tests, owner browser UAT plan, recovery evidence; local image rebuild only after implementation verification under then-current authorization. | Use isolated testing DB only; no production credentials/data. | All touched scoped suites pass; acceptance matrix below evidenced; `git diff --check`; Owner UAT before any production consideration. Stop on any integrity/security regression. |

Actual inventory reservation is included in Unit 04 canonical Create. Physical Agent stock fulfillment (warehouse handover/coordinator receipt) and Sub physical deduction remain authorized workflow in Unit 05. All 50 future acceptance scenarios below remain implementation evidence obligations; the 34 v0.3 synthetic examples are not substitutes. Each unit requires a source/schema evidence record, rollback/recovery plan, scoped test plan, actor/Agent authorization review, and explicit stop condition. Migration rollback must preserve created canonical transactions; never use destructive reset or reverse committed business side effects. Production deployment requires a separate explicit authorization and current preflight/backup.

## Mandatory business acceptance matrix (design only)

No scenario below was run in this technical design task.

| # | Scenario | Expected acceptance |
|---:|---|---|
| 1 | XLSX single-item order | Canonical order created once; source snapshot and generated order linked |
| 2 | XLSX multi-item order | One order, correct line snapshots and shipment grouping |
| 3 | Google Sheets single-item order | Same normalized/canonical result as XLSX |
| 4 | Google Sheets multi-item order | Same multi-line semantics; stable source revision |
| 5 | Existing registered consumer | Stable identity and own-order visibility |
| 6 | Existing CRM customer | `CreateAssisted`; owner/Agent authorization |
| 7 | CRM customer linked to consumer | No duplicate order; linking does not expose historical CRM orders |
| 8 | CRM customer without consumer account | CRM owner/Agent visibility; no fake consumer identity |
| 9 | Valid Sales attribution | Same-Agent hierarchy and canonical beneficiary |
| 10 | Valid Korsal attribution | Same-Agent hierarchy and canonical scope |
| 11 | Valid SKS attribution | Own Sub ownership/source rules |
| 12 | Agent isolation | Cross-Agent attempts rejected without existence leak |
| 13 | Invalid account identity | Block before create |
| 14 | Ambiguous account identity | Require explicit resolution; no fuzzy auto-match |
| 15 | Agent stock reservation | Canonical lock/reserve, one ledger effect |
| 16 | Sub stock reservation | Own location and one per-item reservation |
| 17 | Agent warehouse fulfillment | Request, warehouse handover and coordinator receipt chain |
| 18 | Sub physical stock consumption | Consume once at official shipment stage |
| 19 | Insufficient stock | Preview warning; apply recheck blocks safely |
| 20 | Concurrent import and checkout | Shared canonical locks prevent oversell/deadlock regression |
| 21 | COD transaction | Canonical initial state and applicable Stock Request |
| 22 | Bank Transfer transaction | Proof and Finance flow; no synthetic payment |
| 23 | DP transaction | Existing eligible DP path and evidence |
| 24 | Cicilan | Each real payment event and verified ledger matches |
| 25 | Pelunasan | Settlement through PaymentService |
| 26 | Missing payment proof | Await evidence; not paid |
| 27 | Pending Finance verification | Import progress waits; order remains canonical pending state |
| 28 | Invalid target payment status | Reject/unreachable; no direct status update |
| 29 | Multi-shipment | Date/mode/Sub-owner grouping correct |
| 30 | Authorized courier assignment | Existing dispatch authority only |
| 31 | Delivery verification | Required evidence and authorized transition |
| 32 | Commission generation | Canonical snapshot/lifecycle; no duplicate commission |
| 33 | Canonical invoice generation | Generated `order_no`; source invoice separately mapped |
| 34 | Dashboard/account visibility | All 11 scopes match official query/policy; CRM history remains excluded from consumer scope |
| 35 | Google Sheets export parity | Existing 48 fields/manual columns/order-level first-row semantics unchanged |
| 36 | Duplicate file import | Exact replay returns mapping; no duplicate effects |
| 37 | Duplicate source invoice | Same scoped identity replay or explicit conflict |
| 38 | Changed payload conflict | 409/conflict; no silent overwrite |
| 39 | Source changed after preview | Confirmation invalidated, re-preview required |
| 40 | Stock changed after preview | Re-resolve under canonical lock; block/re-preview |
| 41 | Price changed after preview | Requote; block stale confirm |
| 42 | Partial completion | Completed orders preserved; remaining items clearly partial |
| 43 | Unknown commit result | Reconcile before retry; no blind replay |
| 44 | API/worker restart | Durable checkpoint resumes safely |
| 45 | Safe resume | Only authorized, idempotently verified step repeats |
| 46 | Notification deduplication | One logical event; delivery retry does not rerun order |
| 47 | Cancellation | Existing lifecycle releases/reverses once |
| 48 | Return/restocking | Review and approved physical workflow honored |
| 49 | Refund | Obligation/verification/payout flow; no import rollback |
| 50 | Cross-Agent access rejection | All source, batch, item, evidence and report surfaces deny |

## Future testing and deployment policy

Agent implementation work runs only scoped tests for changed areas using `primeclassy_testing` for DB-mutative tests; never the Development snapshot. Only the Owner runs the full test suite. Browser UAT belongs to the Owner. After implementation and scoped tests pass, affected local Docker images and containers must be rebuilt/updated under the approved local procedure; this design task performs none. Production deployment, migration and data access need separate authorization.
