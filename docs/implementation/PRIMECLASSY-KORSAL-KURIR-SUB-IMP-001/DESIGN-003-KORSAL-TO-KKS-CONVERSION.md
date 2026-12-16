# DESIGN-003 — Korsal to KKS Conversion

Agen may convert only an existing Korsal in the Agen's own branch. Conversion updates the same user's role inside a transaction and uses canonical Sub Location and internal courier provisioning. It preserves user ID and existing profile, parent/Agent scope, descendants, orders, CRM references, inventory history, commissions, shipment history, and audit history. It does not create stock.

The action is explicit in User Management, confirms preserved identity/hierarchy/history, reports loading/result/errors, and refreshes the list. Reverse conversion is not introduced. Implementation: `backend/internal/users/users.go`, `backend/internal/inventory/sublocation.go`, `backend/internal/api/handlers_users.go`, `frontend/src/views/dashboard/UserManagementView.vue`.
