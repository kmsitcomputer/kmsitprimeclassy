# VERIFICATION-003 — Production

# VERIFICATION-003 — Production

Read-only pre-remediation baseline on 2026-12-05 matched DEV: historical orders 580, items 1,018, original quantity 1,309, active quantity 0, markers 1,018, pending shipments 580, pending stock-request demand 1,309 / accepted 0. D-000367 was pending, scheduled 2027-02-21, with no dispatch/delivery timestamp.

Post-normalization controls on production:

- 1,018 items; original quantity 1,309; active quantity 1,309.
- Order totals Rp75,680,000; paid Rp29,369,000; remaining Rp46,611,000.
- Stock-request lines 1,018; requested 1,309; remaining 1,309; accepted/fulfilled 0.
- Shipment status remains pending for all 580 shipments.
- 1,018 ODL-36 movement markers remain present.
- Audit event `order_item.historical_processing_normalized`: 1,018 rows.

Production API is healthy; `/up`, `/login`, and the newly built order-detail asset returned HTTP 200 on `https://primeccookies.com`. Production was not used for a synthetic courier reassignment; the change and lifecycle rejection cases are covered by the isolated integration regression.
