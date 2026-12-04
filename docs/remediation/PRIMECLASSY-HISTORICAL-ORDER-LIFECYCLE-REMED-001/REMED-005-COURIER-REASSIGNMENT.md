# REMED-005 — Coordinator courier reassignment

The Koordinator Kurir can replace the courier on an assigned standard shipment while the order is `diterima` or `diproses` and the shipment remains `pending`. The API rechecks branch ownership, candidate activity/eligibility, and shipment/order lifecycle under the assignment transaction. Shipped, delivered, terminal, self-delivery, and non-pending shipments remain ineligible. A replacement records `shipment.courier_reassigned` with the prior and new courier IDs. Repeating the current courier remains an idempotent assignment.

The Order Detail view shows the current courier and offers the replacement control only for eligible live work. The handler and component regressions are recorded in `VERIFICATION-001-DEV.md` and `VERIFICATION-003-PRODUCTION.md`.
