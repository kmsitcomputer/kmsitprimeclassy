# REMED-002 — Inventory compatibility

Keep `backend/internal/inventory/historical.go` and ODL-36 marker semantics unchanged. Current marker count/quantity is 1,018 / −1,309. Stock-request lines remain pending with 1,309 requested and remaining, 0 accepted. The normalization SQL does not update stock rows, reservation rows, stock movements, stock requests, or proposal records. Genuine warehouse/coordinator lifecycle remains responsible for acceptance; ODL-36 then prevents double deduction.

Before/after stock and marker reconciliation is required for each environment and is reported in the verification files.
