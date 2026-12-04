# REMED-003 — Admin schedule edit

`frontend/src/views/OrderDetailView.vue` now treats zero active quantity as a whole-line schedule change: it omits the optional quantity instead of submitting `0`, while preserving partial-reschedule validation for positive quantities. `frontend/src/api/orderAdjustments.ts` omits the field when absent. Backend authorization, lifecycle guards, courier-mode allowlist, date validation, and actual delivery timestamps remain unchanged. A past previous schedule alone is accepted; the Admin still supplies a valid replacement date and reason.

Focused component verification and build results are recorded in `VERIFICATION-001-DEV.md`.
