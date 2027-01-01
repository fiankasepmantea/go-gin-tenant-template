# migrations

Sequential SQL migrations using [golang-migrate](https://github.com/golang-migrate/migrate).

```bash
make migrate-new name=create_tenants     # creates 000001_create_tenants.{up,down}.sql
make migrate-up   DATABASE_URL="postgres://user:pass@localhost:5432/tenantdb?sslmode=disable"
make migrate-down DATABASE_URL="..."
```

Table rules (see `docs/multi-tenancy.md`): `{table}_id uuid` (UUID v7), `{table}_unique` identity,
`tenant_id`, `created_at`, `updated_at`, `deleted_at`; unique constraints are *partial indexes*
`WHERE deleted_at IS NULL`; `tenant_id` is always the first column in an index.

## Current contents

| # | Table | Notes |
|---|---|---|
| 1 | functions `app_tenant()`, `app_level()`, `set_updated_at()` | used by RLS and triggers |
| 2 | `tenants` | platform-owned, no RLS |
| 3 | `groups` | per tenant, RLS |
| 4 | `users` | `tenant_id` is NULL for platform admins, RLS |
| 5 | `endpoints`, `group_endpoints` | global whitelist + per-group permissions (RLS) |
| 6 | `user_tokens` | refresh tokens (hashed), RLS |
| 7 | `app_versions` | global, no RLS |
| 8 | `endpoints.scope` | `tenant` or `platform`: which token level may use the endpoint |
| 9 | `password_resets` | password reset requests (token hash, expiry, single use), RLS |
| 29 | `password_history` | the name of the table of 28 (history of password and contact changes); `password_resets` stays the one-time links |
| 28 | `password_changes_resets` | renames 25 to one history of password and contact changes (`change`, `reset`, `admin`, `email`, `phone`); `changed_by` is filled |
| 27 | `users_phone_ix` | the WhatsApp number may be shared: the unique indexes of 000026 become a plain index |
| 26 | `users.phone`, `otp_codes` | WhatsApp number of a user (E.164) and the one-time codes (hash, purpose, channel, attempts, expiry), RLS |
| 25 | `password_changes` | history of completed password changes (`change`, `reset`, `admin`), RLS; `password_resets` stays the forgot-password requests |
| 24 | `positions.max_per_unit` | replaces `unique_per_unit` (yes/no) by the most holders of a position in one unit, 0 for no limit; the column is changed in place |
| 23 | every table | rebuilt so the columns read in one order (`<table>_id`, `<table>_unique`, `tenant_id`, the other columns, `created_at`, `updated_at`, `deleted_at`); adds `positions.unique_per_unit` (since 24: `max_per_unit`) and the career columns of `user_transfers` (`kind`, `from_position_name`, `to_position_name`, `from_rank`, `to_rank`). The rows are copied; take a backup first. `down` removes the new columns only |
| 21 | `positions`, `users.position_id` | the master list of jobs of a tenant, each with a level 0-1000; a user holds one position and takes its level; see `docs/positions.md` |
| 20 | `tenants.logo_file_id` | the logo of a tenant (a file of the tenant), shown on the login page and in the apps; see `docs/branding.md` |
| 19 | `user_groups`, `user_transfers` | both follow the convention of the other tables: `<table>_id`, `<table>_unique`, `created_at`, `updated_at`, `deleted_at` (`transfer_id` is now `user_transfer_id`; an extra group that is taken away is marked deleted) |
| 18 | `groups.default_rank`, `users.avatar_file_id`, `user_transfers` | the rank a new user of a group starts with; the picture of a user (a file of the tenant); the history of the moves of a user between units and groups |
| 17 | `user_groups` (extra groups of a user) | A person with two roles keeps one primary group (`users.group_id`) and gets the others here. |
| 16 | `units`, `users.unit_id` | the organisation tree of a tenant (the code of a child starts with the code of its parent); `groups.user_visibility` also allows `unit` |
| 15 | `users.group_rank` | rank inside the group (0-1000): with `user_visibility` `group`, a user sees the users of the own group of lower or equal rank |
| 14 | `groups.user_visibility` | `tenant` (default) or `group`: which users a member of the group sees in the user list |

Tested on PostgreSQL 16 as a role without BYPASSRLS: fail-closed without a tenant, read/write isolation between tenants,
platform admins invisible to tenant sessions, level/tenant CHECK, NULL-aware unique, cross-tenant FKs rejected, `down` then `up` again.
Migrations are run by the owner role; the application uses a separate role without BYPASSRLS and without DDL privileges.
