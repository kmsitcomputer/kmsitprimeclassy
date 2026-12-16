# DEPLOYMENT-002 — DEV Synchronization

DEV was rebuilt from the canonical repository after source merge at main `ff63f9a`; API, worker, and SPA were recreated using Compose. API `/healthz` reported database `ok`; `/up` returned 200; SPA returned HTTP 200; API/worker/SPA restart counts were zero at inspection. Worker/API log tail had no ERROR/panic/fatal.

DEV already had migration `004_korsal_kurir_sub_role.sql` and one KKS role from the earlier deployment; no new migration/reset/seed was run during resynchronization. The build used the canonical local working tree, which retains unrelated Owner untracked files; image build is therefore identified as main HEAD plus preserved local build context.
