# 13 — Deployment & Operations

This document covers the Go-only local stack and data-safety boundaries. The Owner's KKS/Maps mandate authorizes the scoped KKS deployment after preflight, backup/restore and rollback requirements pass; the explicit MapLibre provider replacement is part of that same Vite Maps scope. Laravel production is a read-only compatibility reference for Maps and must not be mutated. There is no Laravel or PHP deployment package in this repository, and this runbook does not provide an unrelated production cutover procedure.

## Local services

The local domain is `http://primeclassy-go-local.kmsit.localhost`. Compose starts the Go API, Vue SPA and Nuxt storefront on the existing shared `primeclassy-net` and `caddy-ingress` networks:

```sh
cp backend/.env.example backend/.env
cp .env.example .env
docker compose config --quiet
docker compose up --build -d api spa nuxt
```

The API uses local database `primeclassy_go_local` and repository-root `storage/`. MariaDB, Caddy and their volumes are shared infrastructure and must not be removed as part of application cleanup. Optional background work uses the `async` Compose profile; keep it disabled unless local sandbox transports are configured.

## Storage and database safety

- Route file publik diteruskan ke Go API. Bukti serah terima Gudang dan ekspedisi yang baru berada di `storage/private`. API menyajikan bukti lama dari `storage/public` setelah memeriksa akses order atau cabang. Reverse proxy perlu meneruskan `/storage/*` ke Go agar pengecualian koleksi privat dan bukti ekspedisi historis yang ditautkan pada shipment berlaku.
- Keep the imported database and storage snapshot intact. Backups belong outside the repository.
- The Go migrator is additive: it provisions Go runtime tables and explicit Owner-authorized Go-only extensions to existing business tables. Never point it or tests at production; every database mutation still requires an isolated `_test`/`_testing` target unless a separate deployment mandate authorizes otherwise.
- Test databases must be named with `_test` or `_testing`. The Go test runner rejects other names.
- Never use global Docker prune commands. Remove only resources whose PrimeClassy ownership and lack of shared data are verified.

## Local smoke checks

```sh
curl -i http://primeclassy-go-local.kmsit.localhost/
curl -i http://primeclassy-go-local.kmsit.localhost/products
curl -i http://primeclassy-go-local.kmsit.localhost/api/v1/install/status
curl -i http://primeclassy-go-local.kmsit.localhost/up
curl -i http://primeclassy-go-local.kmsit.localhost/api/v1/auth/me
```

Expected statuses are 200 for the first four requests and 401 for unauthenticated `/api/v1/auth/me`.

## Production boundary

Production VPS, live PHP/Laravel runtime, DNS, production database and production storage are outside ordinary local source cleanup. The Owner's `PRIMECLASSY-KORSAL-KURIR-SUB-REMED-002` explicitly authorizes DEV and production deployment only for KKS consolidation/remediation after current inventory, tested backup/restore, scoped verification, and reconciliation. This authorization does not extend to other work. Historical production routing constraints in older records apply only to the live host; this repository no longer contains its Laravel bridge or deployment tooling.
