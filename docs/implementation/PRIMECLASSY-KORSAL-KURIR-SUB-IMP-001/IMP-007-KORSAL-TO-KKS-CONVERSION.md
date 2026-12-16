# IMP-007 — Korsal to KKS Conversion

## Delivered
- Agen-only same-branch conversion endpoint and service.
- Existing identity converted in place; no new account.
- Atomic KKS role change plus canonical empty Sub Location and internal courier provisioning.
- Audit event records actor, subject, old/new role and context without credentials.
- Existing UI action with confirmation and status feedback.

## Verification
`TestKorsalToKKSConversionPreservesIdentityAndProvisionsEmptySub` passed against `primeclassy_testing`; it checks identity/scope, one Sub location, one courier, zero stock and one audit event. The test does not cover every one of the 26 conversion scenarios; see gate matrix for honest partial statuses.
