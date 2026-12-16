# VERIFICATION-002 — Production clone dry run

Production read-only schema and aggregate recon matched the same 580 / 1,018 / 1,309 cohort as DEV. Production DB reports 131 tables and approximately 23.1 MiB of table data/indexes. The production backup was restored into an isolated network-disabled MariaDB clone. Normalization and idempotency were exercised there, then the conditional rollback restored active quantity to 0 and wrote rollback provenance. A fresh pre-deployment production backup was then created and verified before production writes; see `DEPLOYMENT-001-PRODUCTION.md`.
