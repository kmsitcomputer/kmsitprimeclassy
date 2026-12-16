-- KORSAL-KURIR-SUB-IMP-001 / 004 — additive role registration for Korsal Kurir Sub (ODL-KKS-001).
--
-- WHY THIS EXISTS: the Go runtime reads roles by slug and never seeds them; the 11 rows are a data legacy
-- from the Laravel era. Adding a 12th role therefore needs one row, not a schema change. `roles.slug` is
-- varchar(30) with a unique index and no CHECK/enum anywhere in the database, so 'korsal-kurir-sub' (16
-- chars) stores without DDL.
--
-- SAFETY:
--   additive   — inserts a single row; no existing role, user, order, stock, shipment or commission row
--                is read or written.
--   idempotent — guarded by NOT EXISTS, and re-running after the row exists is a no-op. Safe to retry if a
--                later statement in another file ever failed mid-run (cmd/migrate executes statements
--                individually, without a wrapping transaction).
--   reversible — DELETE FROM roles WHERE slug = 'korsal-kurir-sub'; nothing may reference it yet at the
--                moment this runs, because no user can hold the role until the backend is deployed with
--                the matching vocabulary in internal/auth/permissions.go.
--   no FK impact — users.role_id is an FK to roles(id) ON DELETE RESTRICT, so this insert can never
--                orphan or rewrite an existing assignment.

INSERT INTO roles (slug, name, created_at, updated_at)
SELECT 'korsal-kurir-sub', 'Korsal Kurir Sub', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6)
WHERE NOT EXISTS (SELECT 1 FROM roles WHERE slug = 'korsal-kurir-sub');
