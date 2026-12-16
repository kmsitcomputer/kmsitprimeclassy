# RECON-002 — Historical order lifecycle

Read-only DEV and production queries on 2026-12-05 returned the same persisted cohort: 580 Agen 11 orders, 1,018 order items, original quantity 1,309, item status `diproses`, active `fulfilled_quantity` 0. Every item has its ODL-36 historical deduction marker (1,018 rows, −1,309 ledger quantity). There are 580 pending standard shipments; all have a courier, none has `shipped_at`, `delivered_at`, or POD media.

Each order has one pending stock request. The 1,018 request lines total requested 1,309, remaining 1,309, accepted 0. ODL-36's deduction is inventory admission evidence, not warehouse receipt or delivery evidence.
