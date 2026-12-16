# REMED-004 — Inventory Isolation

Locked sources remain Agent Transit for ordinary Sales, each SKS's own Sub Location, and each KKS's own Sub Location. No pooling, fallback, or cross-Sub reservation was added. Role conversion creates an empty Sub location; stock must enter through the existing request/approval/handover/receive path.

The conversion DB regression verified one location, one internal courier, zero `warehouse_stocks` rows, and one audit record. Qwen's isolated evidence shows a KKS Sub replenishment and personal reservation/fulfillment. The requested 1,000/100/50 three-source arithmetic plus cancellation/return/reversal reconciliation was not executed as one scoped fixture; this gate remains BLOCKED.
