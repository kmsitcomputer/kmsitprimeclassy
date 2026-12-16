# REMED-005 — Commission Parity

No rate or beneficiary type was created. KKS maps to existing `sales` and `courier` commission roles where applicable; Korsal reporting retains existing sales-ledger projection. Historical commissions are not recalculated.

Evidence: `backend/internal/reporting/commission_roles_test.go`; scoped reporting tests; Qwen's isolated order ledger scenario recorded sales 8,000 and courier 4,000 for its synthetic order. This is parity evidence in the isolated run, not a live production acceptance claim.
