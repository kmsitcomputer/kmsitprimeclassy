# REMED-001 — Cross-Agent Authorization

## Rule
Korsal and Korsal Kurir Sub reads must be bounded by both their own coordinator identity and the authenticated Agent. A client-supplied `korsal_id`, `user_id`, or `agent_id` never establishes authority.

## Implementation
- `backend/internal/users/users.go`: Korsal visibility requires matching Agent and Korsal scope.
- `backend/internal/orders/read.go`: order reads require `o.agent_id` plus the appropriate coordinator identity.
- Route authorization remains server-side; frontend filtering is only presentation.

## Evidence
Focused user/order tests and scoped package tests passed against `primeclassy_testing`. The concrete cross-Agent regression was fixed before deployment to DEV. Production was not modified by this remediation.
