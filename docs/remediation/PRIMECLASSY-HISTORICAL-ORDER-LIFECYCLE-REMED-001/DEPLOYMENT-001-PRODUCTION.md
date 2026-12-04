# DEPLOYMENT-001 — Production

# DEPLOYMENT-001 — Production

Deployed on 2026-12-05 Asia/Jakarta after current production backup and clone rehearsal.

- Pre-deployment backup: `/opt/primeclassy-go/private/backups/primeclassy_go_prod-pre-historical-lifecycle-20261204T192626Z.sql.gz`; SHA-256 `a3adda7ff38acbb3ec8d19368f8753418437873f3a50f6ffbb6e21a50e049640`; gzip integrity passed; 1,508,364 bytes; mode 0600.
- API image: `primeclassy-go-api:hist-life-remed-002`, healthy after the final restart. SPA image: `primeclassy-go-spa:hist-life-remed-001`, running. Nuxt and worker images were left as-is.
- The production compose file was backed up as `deploy/compose.yaml.pre-historical-lifecycle-20261204T1926Z`; only API and SPA image references changed. Compose config validation passed before recreation.
- API health: `healthy`; `https://primeccookies.com/up` returned HTTP 200. `/login` returned HTTP 200 and the deployed `OrderDetailView` chunk returned HTTP 200 with `changeCourierButton` and `orders.currentCourier` strings.
- DB normalization executed with `sql/normalize_active_historical_processing.sql`; it completed successfully. Post-write controls are recorded in `VERIFICATION-003-PRODUCTION.md`.
- Rollback image references are in the compose backup above. Data rollback is the conditional script `sql/rollback_active_historical_processing.sql`; it was rehearsed on the isolated production clone before production execution.
- The final API image retained the already-running WhatsApp device-selection behavior from the existing DEV/production image while adding courier reassignment. `go test -count=1 ./internal/admininfra` passed before that final API build.
