# REMED-002 — Cross-Sub Isolation

Sub inventory belongs to one `owner_user_id`; a Korsal Kurir Sub cannot use another Sub location or its reservations. Qwen's isolated scenario 23 reproduced another owner's Sub request in a Korsal view; the fix self-scoped `sub-stock` reads. The current role service retains owner scope and the KKS conversion provisions a location owned by the converted identity.

Evidence: Qwen isolated verification in `VERIFICATION-001-DEV.md`; scoped auth/inventory tests on `primeclassy_testing`; conversion integration verifies exactly one owned location and zero stock rows. A full cross-Sub transfer/return scenario was not rerun post-consolidation, so overall behavioral acceptance remains PARTIAL.
