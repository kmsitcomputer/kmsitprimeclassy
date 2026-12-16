# RECON-004 — Fulfillment, dispatch and shipment

`stock_requests` and `stock_request_items` are present for the full cohort. Proposal scope in `backend/internal/inventory/proposals.go::lockRequestAndScope` permits pending/partial demand on `diproses` orders with assigned couriers; settlement retains order/request/item/inventory locking and checks ODL-36 before skipping only an already-recorded physical debit. `backend/internal/dispatch/shipments.go` requires accepted stock-request coverage before a standard shipment can transition to `dikirim`.

Current evidence is 0 accepted units, 0 handovers, all shipments pending, and no POD. No synthetic handover, shipment transition, courier reassignment, or delivery evidence is authorized by this remediation.
