# REMED-004 — Schedule synchronization

The reschedule endpoint writes `order_items.requested_delivery_date`, then calls the existing shipment consolidation logic. Order detail, dispatch, courier list, shipment projection, and delivery-date reporting read that item field. `orders.delivery_date_actual`, `shipments.shipped_at`, and `shipments.delivered_at` are not changed by schedule editing. Customer-facing refresh relies on the canonical order response; the component reloads the order after a successful edit.
