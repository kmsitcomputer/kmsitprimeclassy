# PrimeClassy Go — local consolidated runtime

This worktree is the local Go-only application root. It contains the existing Vue/Vite SPA, the Nuxt public storefront, the Go API/worker, and the imported `storage/` tree. The local snapshot database and Caddy/MariaDB infrastructure remain shared services; this project does not own or remove those containers or volumes.

PrimeClassy Go production runs at `https://primeccookies.com` from `/opt/primeclassy-go`. The KKS completion and
MapLibre/OpenFreeMap release was deployed on 2026-12-17; evidence, image digests, backup/restore verification and
post-deploy data reconciliation are recorded in [the KKS final report](docs/remediation/PRIMECLASSY-KKS-REMED-002/FINAL-REPORT.md).
Laravel production remains a separate, read-only compatibility reference and was not changed.

## Local setup

1. Keep the imported database `primeclassy_go_local` and storage snapshot intact. Configure `backend/.env` from `backend/.env.example`; use only local snapshot credentials. The runtime reads the database and writes uploaded media/session-independent files under `storage/`.
2. Copy `.env.example` to `.env` and set `PC_UID` / `PC_GID` to the local account that owns `storage/`.
3. Install and build the existing frontend from `frontend/`:

   ```sh
   npm ci
   npm run type-check
   npm run test
   npm run build-only
   npm run nuxt:typecheck
   npm run nuxt:build
   ```

   Maps use MapLibre GL JS and the OpenFreeMap `bright` / `dark` styles, matching
   the NKA-DMS web implementation. MapLibre and tile styles are included or
   loaded without a Google API key or Vite map environment variables. Checkout
   reverse-geocoding still uses the Go API's existing `GEOCODE_*` settings.
   Address selection is by GPS or by clicking/dragging the map pin; no
   checkout address suggestions use the server-side Photon search endpoint, with debounce, caching, and
   provider request pacing. Nominatim remains in use only for reverse-geocoding. Selecting a suggestion sets
   the map coordinates while the full address stays editable.

4. Build and start the local Go API and both frontend servers on the existing `primeclassy-net` and `caddy-ingress` networks:

   ```sh
   docker compose up --build -d api spa nuxt
   ```

5. The Caddy site fragment is `docker/primeclassy-go-local.caddyfile`. It routes API, Sanctum and public media to Go; public storefront routes to Nuxt; and SPA routes to the static Vue build. The site must be validated before reloading the shared Caddy service.

The Compose file intentionally uses the existing `primeclassy-mariadb` service and the existing `primeclassy_go_local` database. It does not define a new operational database or remove shared infrastructure. The Go schema migrator is additive and records applied migrations in `go_migrations`. Production changes remain prohibited unless a current explicit Owner mandate authorizes the specific scope; the 2026-12-16 KKS REMED-002 mandate is limited to its named consolidation/remediation.

## Verification

- Full isolated Go suite: `bash tools/parity/run_go_tests.sh` (uses `primeclassy_testing`, never the imported local snapshot database).
- Frontend unit/component tests: `npm run test`.
- Frontend and Nuxt type checks: `npm run type-check && npm run nuxt:typecheck`.
- Production builds: `npm run build-only && npm run nuxt:build`.
- SSR smoke/integration scripts are documented in `frontend/nuxt-storefront/tests/e2e/README.md`.

The optional `async` Compose profile starts the Go notification worker. Enable it only after reviewing the local queue and configuring sandbox/fake delivery transports; do not let test or restored data trigger real external messages.

## Data and safety

- `storage/public` is the only directory served by the Go `/storage/*` handler. `storage/private` remains private and is served only through authorized Go endpoints.
- `storage/` and all `.env` files are ignored by Git. Backups are stored outside the repository.
- Historical Laravel source, route inventories and differential scripts in Git history are migration evidence, not application runtime dependencies.
- Production VPS/data/DNS changes are outside ordinary local cleanup. The Owner's KKS/Maps mandate authorizes the scoped KKS deployment after required DEV verification, backup/restore checks, and rollback preflight. The provider replacement request makes the Vite MapLibre/OpenFreeMap change part of that same deployment. Laravel production remains read-only; no unrelated production work is authorized.
