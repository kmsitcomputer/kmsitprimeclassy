# RECON-005 — Delivery schedule

Canonical editable schedule is `order_items.requested_delivery_date`. Shipment projection in `backend/internal/dispatch/shipments.go` reads the item schedule, falling back to `orders.delivery_date_estimate`; customer/order serialization is in `backend/internal/orders/render.go`. D-000367 has three item schedules of 2027-02-21 and the order estimate is the same date. Its shipment is pending with no shipped/delivered timestamp.

DEV and production each have 1,016 dated item rows; 678 are earlier than the current date, including historical source dates. Dates are not delivery proof. The date field has no `min` restriction and `RescheduleItemDeliveryDate` has no check rejecting a replacement solely because the prior date is past. A frontend zero-quantity guard was the observed blocker for 0/N historical items.
