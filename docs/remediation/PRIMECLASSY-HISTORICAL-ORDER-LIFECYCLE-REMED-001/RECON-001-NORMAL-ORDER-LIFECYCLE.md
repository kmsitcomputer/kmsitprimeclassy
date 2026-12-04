# RECON-001 — Normal order lifecycle

## Source contract

`backend/internal/orders/create.go` calls `priceAndReserveLine`; `backend/internal/orders/support.go::insertOrderItem` writes both `original_quantity` and `fulfilled_quantity` from the requested order quantity. Order placement also reserves stock and creates the canonical stock request. `docs/05-BUSINESS-RULES.md` §16 defines warehouse handover and coordinator receipt as separate events; an order-item quantity is not proof of receipt or delivery.

The current DEV and production databases contain only the historical 580-order cohort, so there is no current non-historical `diproses` order to use as a live row reference. The Go creation path and existing scoped lifecycle tests are the canonical reference. A separate production fixture was not created.
