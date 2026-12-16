# ROLLBACK-001 — Production rollback procedure

Package: `PRIMECLASSY-KORSAL-KURIR-SUB-IMP-001`
Prepared: 2026-12-16, immediately after deploy.

## Restoration assets (all verified present)

| Asset | Location | Verification |
|---|---|---|
| Full DB dump (pre-migration) | `/opt/primeclassy-go/private/primeclassy_go_prod-FULL-20261216T143846Z.sql.gz` | 1.5 MB, `gzip -t` OK, SHA-256 `0d8ce74ae85ffd0dde8fcc2ebfb0c2dc88fb3bec47fffc45d4c509b70158aa09`, restore-tested into `kks_restore_check` |
| Previous images | still on the server: `primeclassy-go-api:courier-recipient-search-002` (`0e1c1eff38d3`), `primeclassy-go-spa:courier-recipient-search-001` | listed by `docker images`; **do not prune** |
| Previous compose file | `/opt/primeclassy-go/private/compose.yaml.pre-kks-<timestamp>.bak` | taken with `cp -a` before the edit |
| Application code | `fix/coordinator-courier-dispatch` @ `60f736d…` (pushed to origin on 2026-12-16) | recoverable from GitHub as well as locally |

## Decision: roll forward, not back

The migration is a **single additive row** and no account uses the role yet
(`SELECT COUNT(*) FROM users WHERE role_id=12` = 0). Therefore a code rollback never requires a database
rollback, and a database rollback never requires a code rollback. Keep both independent.

## Option A — revert code only (recommended first response)

```bash
ssh kmsit
cd /opt/primeclassy-go/deploy
cp /opt/primeclassy-go/private/compose.yaml.pre-kks-<timestamp>.bak compose.yaml
docker compose up -d api worker spa
```

Leaving `roles=12` in place is harmless: the old code never reads slug `korsal-kurir-sub`, and no user holds it.

If compose must stay untouched, the equivalent one-liner keeps the previous worker tag deliberately:

```bash
docker compose up -d --no-deps \
  --force-recreate api worker spa   # after editing only the three image lines back
```

## Option B — remove the role row only

Run **after** Option A, or while the old code runs, and only if no account was ever assigned:

```sql
-- guard first: must return 0
SELECT COUNT(*) FROM primeclassy_go_prod.users WHERE role_id = 12;

DELETE FROM primeclassy_go_prod.roles WHERE slug = 'korsal-kurir-sub';
DELETE FROM primeclassy_go_prod.go_migrations WHERE name = '004_korsal_kurir_sub_role.sql';
```

Removing the `go_migrations` line lets a future deploy re-apply 004 cleanly. Do **not** delete that ledger row
while the role still exists, and do not edit `001`–`003`: `cmd/migrate` hard-errors on checksum drift
("migration %s was modified after being applied").

If a user has been assigned the role, `users.role_id` is an FK to `roles(id)`, so the DELETE will be refused —
that is the intended safety. Reassign those users first:

```sql
UPDATE users SET role_id = 3 WHERE role_id = 12;  -- back to korsal
-- then repair the secondary index the app relies on for reassign cycle checks:
-- re-derive user_closures depth-1 rows for every moved user (see docs/16 / prior finding).
```

## Option C — full database restore (last resort)

Only for corruption, not for feature rollback. It **destroys all traffic since 2026-12-16 14:38:47Z**
(orders 824, users 269 at dump time; production kept serving real users after that).

```bash
docker exec primeclassy-go-prod-db sh -c 'MYSQL_PWD="$MARIADB_ROOT_PASSWORD" mysql -uroot \
  -e "DROP DATABASE primeclassy_go_prod; CREATE DATABASE primeclassy_go_prod CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"'
gunzip -c /opt/primeclassy-go/private/primeclassy_go_prod-FULL-20261216T143846Z.sql.gz \
  | docker exec -i primeclassy-go-prod-db sh -c 'MYSQL_PWD="$MARIADB_ROOT_PASSWORD" mysql -uroot primeclassy_go_prod'
```

Require explicit Owner approval before running Option C; it is destructive to live financial data.

## Verification after any rollback path

1. `docker exec primeclassy-go-prod-api sh -c 'wget -qO- http://127.0.0.1:8082/healthz'` → `status: ok`.
2. `curl -s -o /dev/null -w "%{http_code}\n" https://primeccookies.com/` → 200.
3. `curl -s https://primeccookies.com/api/v1/settings` → 200 JSON.
4. `docker logs --since 5m primeclassy-go-prod-api | grep -ciE "level=ERROR|panic"` → 0.
5. Confirm `roles` count matches the intended state (11 or 12) and that no `users.role_id=12` remains orphaned.
6. Re-run one known-good login as super_admin and one order list read.

## Roll-forward instead

Because the feature is additive and currently unused in production (zero accounts hold the role), the cheapest
"fix" for a defect is usually to keep the deployment and simply not create Korsal Kurir Sub accounts until the
defect is closed — no rollback, no data repair.
