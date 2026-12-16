# REMED-001 — Historical processing normalization

Controlled SQL package: [`sql/normalize_active_historical_processing.sql`](sql/normalize_active_historical_processing.sql). It identifies rows by Agen 11 scope plus the target-matched ODL-36 deduction reference, verifies source controls (580 orders / 1,018 items / 1,309 quantity), rejects changed lifecycle or financial preconditions, preserves audit provenance, and sets only active item quantity from 0 to its original quantity. Replays include already-normalized rows and update only remaining zero rows.

The script does not mark warehouse receipt, dispatch, or delivery. Execution environments/results are recorded in the verification documents; never infer completion from this script existing.
