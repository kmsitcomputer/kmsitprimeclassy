# ROLLBACK-001

The conditional rollback package is [`sql/rollback_active_historical_processing.sql`](sql/rollback_active_historical_processing.sql). It targets only item rows with this remediation's audit provenance that remain active, unreceived, and on pending shipments. It must not revert rows that progressed operationally. Do not use a whole-database restore after new business writes; retain the pre-normalization backup and reconcile by the item manifest. Rollback rehearsal evidence is pending.
