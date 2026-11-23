-- IMP-011 / OWN-002 — Admin decision quantity per Sub stock-request line.
-- Additive only: retains requested quantity and every existing request/ledger row.
-- Historical whole-request approvals inherit the requested amount; historical rejected requests get zero.
ALTER TABLE sub_stock_request_items
    ADD COLUMN IF NOT EXISTS admin_approved_quantity INT UNSIGNED NULL DEFAULT NULL AFTER quantity;

UPDATE sub_stock_request_items i
JOIN sub_stock_requests r ON r.id = i.sub_stock_request_id
SET i.admin_approved_quantity = CASE
    WHEN r.status IN ('approved', 'executed', 'received') THEN i.quantity
    WHEN r.status = 'rejected' THEN 0
    ELSE NULL
END
WHERE i.admin_approved_quantity IS NULL
  AND r.status IN ('approved', 'executed', 'received', 'rejected');
