# DEPLOYMENT-001 — DEV and PRODUCTION deployment record

Package: `PRIMECLASSY-KORSAL-KURIR-SUB-IMP-001`
Date: 2026-12-16 (UTC)
Executed by: implementation agent under the Owner's single-round mandate (ODL-KKS-001…011).

## Revisions

| Item | Value |
|---|---|
| Base revision (pre-work production code) | `60f736d5d0768f0e60e7a583ddce94d66c48f6b3` on `fix/coordinator-courier-dispatch` |
| `main` at session start | `21071a0c3a5de10d33302e77a9d24e55f720b341` — **five days behind production**, see FINAL-REPORT finding 1 |
| Delivered revision | `feat/korsal-kurir-sub-imp-001`, branch tip recorded in FINAL-REPORT |
| Migration | `backend/cmd/migrate/sql/004_korsal_kurir_sub_role.sql` |

## DEV

Owner decision: **separate stack**, because `primeclassy-go-local` was mid-use by another feature
(`/tmp/pc-courier-assigned-orders.override.yaml`, spa pinned to `courier-assigned-orders-001`). Nothing in that
stack was changed.

| Item | Value |
|---|---|
| Isolated DB | `primeclassy_kks_dev` — clone of `primeclassy_go_local` (131 tables, 24.3 MB) |
| Isolated API | container `pc-kks-api`, image `pc-kks-api:kks-005`, `127.0.0.1:18092`, cookie `pc_sid_kks` |
| Verification DB for Go tests | `primeclassy_testing` (separate, guard-enforced) |
| Result | scenarios 01–12, 14–20, 23–26 verified — see VERIFICATION-001-DEV.md |

## Production pre-deploy backup (verified before any write)

| Item | Value |
|---|---|
| Dump | `/opt/primeclassy-go/private/primeclassy_go_prod-FULL-20261216T143846Z.sql.gz` |
| Size / integrity | 1.5 MB compressed from a 30.8 MB database; `gzip -t` OK; ends with "Dump completed on 2026-12-16 14:38:47" |
| SHA-256 | `0d8ce74ae85ffd0dde8fcc2ebfb0c2dc88fb3bec47fffc45d4c509b70158aa09` |
| Scope | full schema with `--single-transaction --routines --triggers` |
| **Restore verification** | restored into a throwaway schema `kks_restore_check` on the same server: `tables=131, users=269, orders=824, shipments=824, commissions=2909, roles=11, go_migrations=3` — every count matched the live database, so the backup is proven restorable, not merely present |

## Migration on production

Executed with the shipped binary, dry-run first:

```
docker run --rm --network primeclassy-go-prod-net --env-file /opt/primeclassy-go/private/api.env \
  primeclassy-go-api:kks-001 /app/migrate --allow-production --dry-run   # → dry-run 004, 0 applied
docker run --rm --network primeclassy-go-prod-net --env-file /opt/primeclassy-go/private/api.env \
  primeclassy-go-api:kks-001 /app/migrate --allow-production            # → apply 004, done: 1 applied, 4 total
```

Post-migration state: `roles=12`, row `12 korsal-kurir-sub / Korsal Kurir Sub`, `users with role_id=12 = 0`
(Owner decision: role only, no accounts), ledger contains all four migration names. 001–003 were skipped by
checksum, proving no existing migration file was modified.

## Image build

Built locally and loaded on the server — the server holds no source tree.

| Step | Detail |
|---|---|
| `.env` exclusion | `docker/Dockerfile.go` uses `COPY backend/ ./`, so `backend/.env` **would be baked into the layer** and would override container `-e` values at runtime (observed in DEV as a `primeclassy_app` connection). The file was moved aside for every production build; the built image was then checked: `test -f /app/backend/.env` → absent |
| api/worker | `primeclassy-go-api:kks-001`, digest `sha256:46bfcb18f4df…` |
| spa | `primeclassy-go-spa:kks-001`, digest `sha256:6eb674eb3e66…`; verified to contain the new slug in 4 JS bundles (`CheckoutView`, `DashboardHomeView`, `DashboardLayout`, +1) |
| nuxt | **not rebuilt** — recon found no role, `self_sub` or `delivery_mode` logic in `frontend/nuxt-storefront` source. Container kept on `primeclassy-go-prod-nuxt:favicon`, uptime unaffected |
| Transport | `kks-images.tar.gz` 47,747,775 B, SHA-256 `aa4ba356e12522465e5dc78ec51da9656cf96c0ff8971826e483a7611923d366`, identical on both hosts, `gunzip -t` OK before `docker load` |

## Compose change

`/opt/primeclassy-go/deploy/compose.yaml` backed up to `compose.yaml.pre-kks-<ts>.bak` in the private dir,
then three image lines updated:

| Service | Before | After |
|---|---|---|
| api | `primeclassy-go-api:courier-recipient-search-002` (2026-12-06) | `primeclassy-go-api:kks-001` |
| worker | `primeclassy-go-prod-api:bfd3ab8` (**2026-12-01**) | `primeclassy-go-api:kks-001` |
| spa | `primeclassy-go-spa:courier-recipient-search-001` | `primeclassy-go-spa:kks-001` |
| nuxt | `primeclassy-go-prod-nuxt:favicon` | unchanged |

`docker compose up -d api worker spa` → all three `running`, **RestartCount 0**, started 14:48:58Z.

**Side effect worth the Owner's attention:** the worker was five days behind the API (`bfd3ab8` built
2026-12-01 15:05). Aligning it means the worker now also runs the 2026-12-06 coordinator-dispatch code that it
had never received. That is the correct steady state, but it is a behaviour change in this deployment that is
not part of the Korsal Kurir Sub feature, and it is why the worker is listed separately in ROLLBACK-001.

## Post-deploy verification

| Check | Result |
|---|---|
| `GET /healthz` in container | `{"database":"ok","env":"production","status":"ok"}` |
| `https://primeccookies.com/` | **HTTP 200** |
| `https://primeccookies.com/api/v1/settings` | 200, JSON body returned |
| gateway localhost `127.0.0.1:18086` | 200 |
| api/worker logs since deploy | no `ERROR`, `panic` or `fatal` lines |
| container restarts | api 0, worker 0, spa 0 |
| Real traffic | gateway log shows a mobile user served `/api/v1/settings`, `/install/status`, `/auth/me` (401 expected) around the deploy window |

## Baseline reconciliation (before → after)

| Metric | 2026-12-11 baseline | Pre-deploy (restored dump) | Post-deploy |
|---|---|---|---|
| Active users | 253 | 269 (all rows) | **261 active** |
| Orders | 782 | 824 | **824** |
| Shipments | 782 | 824 | **824** |
| Commissions | 2.765 | 2.909 | **2.909** |
| user_closures | 453 | — | **461** |
| Sub Locations | 1 | — | **1** |
| Roles | 11 | 11 | **12** |
| Accounts with new role | 0 | 0 | **0** (as authorised) |

No pre-existing count decreased. Users/orders/commissions grew only through normal traffic between 11 and
16 December; the intended delta of this deployment is exactly `roles: 11 → 12`.

## Transient false alarm recorded

The first combined post-deploy check returned `HTTP 000` for the public host. It ran within seconds of the
container recreate. An immediate retry returned 200 and the gateway log confirms `GET / 200 48609`. Root cause:
probe timing, not a failed deployment. Recorded so the evidence trail is not silently cleaned up.
