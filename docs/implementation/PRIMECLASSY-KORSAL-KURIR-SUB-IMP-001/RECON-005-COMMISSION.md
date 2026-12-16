# RECON-005 — Commission Engine (existing behaviour)

Package: `PRIMECLASSY-KORSAL-KURIR-SUB-IMP-001`
Base revision: `60f736d5d0768f0e60e7a583ddce94d66c48f6b3` (`fix/coordinator-courier-dispatch`, = code running in production at deploy time)
Method: read-only source recon (delegated agent) + independent re-verification of every load-bearing claim against `backend/internal/` in this worktree.
Scope: what the engine does today. No design decision is made in this file.

## 1. Data model observed in code

`commissions(order_id, order_item_id, beneficiary_user_id, beneficiary_role, amount, status, earned_at, paid_at, created_at, updated_at)`.

There is **no base `CREATE TABLE` for `commissions` in this repository**. `backend/cmd/migrate/sql/` holds only three additive migrations (`001_create_pc_go_sessions.sql`, `002_sub_stock_item_approval_quantity.sql`, `003_transaction_import.sql`); the base schema lives outside the repo. Column vocabulary is therefore evidenced from the insert/select sites, not from DDL.

Verified insert sites — exactly three, and only three:

| Site | `beneficiary_role` written |
|---|---|
| `backend/internal/orders/support.go:468` | `'agent'` |
| `backend/internal/orders/support.go:476` | `'sales'` |
| `backend/internal/dispatch/shipments.go:355` | `'courier'` |

Re-verified by enumerating every `INSERT INTO commissions` outside tests and extracting the role literals: 1 × `agent`, 1 × `sales`, 1 × `courier`. **No `'korsal'` beneficiary role is ever written.**

Status lifecycle: rows are inserted `'pending'` and flipped `pending → approved` when a shipment reaches `terkirim` (`dispatch/shipments.go:363-365`). `'paid'` and `'reversed'` are read (`reporting/kpis.go:25,138`) but never written by any Go code in this repository.

`commission_adjustments` is written only at `orders/return_refund.go:421-426`, always with `beneficiary_role='sales'` and a negative amount.

## 2. Where amounts come from

Per-unit fee configuration lives in `product_fees` (keyed `product_id`) and `product_variation_fees` (keyed `product_variation_id`), each row `(target, beneficiary_role, amount, is_active)`; read by `resolveFees` at `orders/support.go:405-453`.

Confirmed facts:

- **No percentage configuration exists** anywhere (no `fee_percent` / `commission_rate`). Fees are flat currency × quantity.
- **No per-agent fee override exists.** `settings` is used only for the invoice sequence.
- `resolveFees` has **no fallback chain**: a missing active row earns 0.
- Amounts are snapshotted per item into `order_items.agent_fee_amount` / `sales_fee_amount` / `courier_fee_amount` (`support.go:512-520`).
- `SetProductFees` writes exactly the three roles `agent|sales|courier` (`catalog/product_admin.go:970-974`).

## 3. Sales beneficiary rule

`orders/support.go:220-248`, verified verbatim:

1. CRM lead → `in.CRM.OwnerID`.
2. Buyer is itself a chain role (self-purchase) → credits **the buyer**. Chain roles are the literal set `"agen", "korsal", "sales", "sales-kurir-sub"` in `konsumenIsChainRole`.
3. Otherwise `salesBeneficiary`: `konsumen.sales_id` → else `konsumen.korsal_id` → else the branch `agentID`.

Note: the legacy spelling `sales-kurir` is absent from this chain list while `auth/permissions.go` treats it as an alias elsewhere.

## 4. How a korsal is paid today (decisive)

A korsal never owns a ledger row by virtue of being a korsal. Its benefit arrives three ways, all role-agnostic in the writer:

- **Attribution fallback** into the ordinary `'sales'` row (rule 3 above) when the buyer has no `sales_id`.
- **Self-purchase** (rule 2 above).
- **Read-time projection over the downline** — no separate entitlement. `reporting/kpis.go:52` emits `team_commissions` only when `actor.Role == "korsal"`; `kpiTeam` (`kpis.go:144-188`) takes members as users whose `u.korsal_id = actor` and role slug in `('sales','sales-kurir-sub','sales-kurir')`, then sums each member's `'sales'` ledger (`kpiLedger(m.id,"sales")`). Roster rollups (`reporting/reports.go:811-875`, `reports2.go:93-157`, `api/handlers_google_sheets.go:1233-1240`) group the same `'sales'` rows by `users.korsal_id`.

## 5. How self-delivery commission is earned

At shipment `terkirim`, the beneficiary is `shipments.self_delivered_by_user_id` when set, else `couriers.user_id` for `shipments.courier_id`; amount is the item's `courier_fee_amount` snapshot; role is `'courier'` (`dispatch/shipments.go:332-358`). The write is **role-agnostic** — it does not check the executor's role.

Sub-sourced lines get `delivery_mode='self_sub'` with `self_delivered_by_user_id = warehouse_sub_locations.owner_user_id` (`orders/create.go:615-627`, owner resolved by `subLocationOwner`, `support.go:1027-1034` — a plain `owner_user_id` read, no role test).

Role checks that *do* gate the SKS self-delivery path, all verified:

- `dispatch/shipments.go:157` — executor allowlist `"kurir", "sales-kurir-sub", "koordinator-kurir"` for status flow.
- `dispatch/shipments.go:184` — same trio must attach proof media for `terkirim`.
- `dispatch/shipments.go:682` — `if candRole != "sales-kurir-sub" || candStatus != "active" || !candAgent.Valid` — a hard single-role check inside `resolveSksExecutor`.
- `dispatch/shipments.go:791` — `eRole == "sales-kurir-sub"` eligibility block in `assignCourierTx`; a self-delivered shipment can never be handed to a normal kurir (`764-767`).
- `courier/courier.go:128,221-231` — SKS self-view filters keyed on the exact slug.

## 6. Duplication and reversal protections

- Order/item idempotency: `orders.idempotency_key`; `order_items.idempotency_key` + `request_fingerprint` with 409 on mismatched replay (`orders/add_line.go:107-128`). Agent/sales rows are created inside the same item transaction.
- Courier row dedupe: application-level `EXISTS(SELECT 1 FROM commissions WHERE order_item_id = ? AND beneficiary_role = 'courier')` (`shipments.go:347-352`). **No DB uniqueness on `commissions` is visible in this repo** — dedupe is code-only, and the guard key is `(order_item_id, 'courier')` specifically.
- Reschedule split protection: child items inserted with `agent_fee_amount=0, sales_fee_amount=0` and courier fee pro-rated onto the child's new item id (`orders/fulfillment.go:1541-1571`), so agent/sales are never re-credited.
- Return reversal: `adjustReturnSalesFees` locks `'sales'` rows `FOR UPDATE`, dedupes per `(commission_id, return_item_id)`, caps at the outstanding remainder, writes a negative `commission_adjustments` with `policy_version='ws8-owner-2026-10-30'` (`return_refund.go:122,369,394-436`).
- **Order cancellation never reverses commissions.** `reverseOrderInventory` / `reverseItem` (`orders/lifecycle.go:537-730`) touch inventory only, via `inventory_cancellation_reversals`.

## 7. Reporting gate to extend

`reporting/reporting.go:29-45` `CommissionRoles(role)` is the master role→ledger gate:

```go
case "super_admin", "agen":        return []string{"agent", "sales", "courier"}
case "admin", "keuangan":          return []string{"sales", "courier"}
case "sales", "korsal":            return []string{"sales"}
case "kurir", "koordinator-kurir": return []string{"courier"}
case "sales-kurir-sub":            return []string{"sales", "courier"}
```

## 8. Consequences for the new role (recorded, not yet implemented)

1. `korsal-kurir-sub` must be added to `konsumenIsChainRole`, otherwise its own purchases fall through to rule 3 and credit its upline instead of itself.
2. `CommissionRoles` needs a `korsal-kurir-sub` branch returning `["sales","courier"]` — sales like a korsal, courier like an SKS. Returning anything else fabricates an entitlement.
3. `kpiTeam`'s anchor set (`kpis.go:52`, currently `Role == "korsal"`) must accept the new role. The new slug must **not** be added to the *descendant seller* list at `kpis.go:146` — doing so risks the same `'sales'` rows surfacing twice for one actor.
4. The three hard `sales-kurir-sub` checks in `dispatch/shipments.go` (682, 791, plus the allowlists at 157/184) must be extended **consistently**, or a Korsal Kurir Sub can be listed as a candidate yet refused as an executor.
5. **Double-credit watch:** the courier write at `shipments.go:355` has no role test and dedupes only on `(order_item_id, 'courier')`. No new insert site may be added, and no Korsal-Kurir-sub-specific ledger role may be introduced.
6. No new rate, percentage, or amount may be introduced — `product_fees` / `product_variation_fees` remain the only configuration source (ODL-KKS-009).

## 9. Open items pending other recon

Whether the network wiring (`users.korsal_id` validators, CRM scope resolution) and the Sub Location provisioning validator admit the new role is covered by RECON-002/003/004, not yet delivered.
