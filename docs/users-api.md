# Users API (`/api/v1/users`)

A tenant administrator manages the users of their own tenant through the API. Before this, users could only be
created with the CLI (`tenantctl user create`).

| Method | Path | Purpose |
|---|---|---|
| GET | `/users` | list users, each with `group_name` (filters `username`, `email`, `name`, `is_active`, `group_id`; sort `username`, `email`, `name`, `created_at`; `page`, `per_page`, `from`, `to`) |
| GET | `/users/:id` | one user |
| POST | `/users` | create a user: `username`, `email`, `name`, `password` (at least 10 characters), `group_id` (optional), `is_active` (default true) |
| PATCH | `/users/:id` | change `email`, `name`, `group_id` (`""` removes the user from the group), `is_active` |
| DELETE | `/users/:id` | delete (soft delete) |
| POST | `/users/:id/password` | an administrator sets a new password: `{"password": "..."}` |

## Rules

- **Tenant isolation**: the tenant comes from the token, not from the request. The repository applies the tenant
  filter and PostgreSQL RLS enforces it again. Users of other tenants are invisible (404). Platform admins never
  show up.
- **Who sees which users**: a group has `user_visibility`. With `tenant` (the default) its members see every user of
  the tenant. With `group` they see only the users of their own group (and themselves). Users of other tenants are
  never visible, whatever the value. A member of a `group` group who asks for a user outside the group gets 404 (as if
  it did not exist) on get, patch, delete and password; cannot move a user to another group or out of the group (403);
  creates users only in the own group (a `group_id` of another group is 403, none means the own group); and cannot
  import (403). A `group_id` filter in the list cannot widen the list. A user without a group sees only themselves.
- `group_name` is the name of the group of the user (`null`: no group). It is read for the tenant in the context only.
- **Passwords** are never returned. A new password must pass the same policy as a password change (at least 10 and
  at most 1024 characters) and is hashed with argon2id.
- Deactivating (`is_active=false`), deleting, or setting a new password **ends all sessions** of that user
  (their refresh tokens are revoked).
- An administrator **cannot deactivate or delete their own account** (403), so a tenant cannot lose its last
  administrator by accident.
- `username` and `email` are unique per tenant (case-insensitive): a clash is 409. `group_id` must be a group of
  the same tenant: anything else is 422.
- Access is decided by RBAC like every other endpoint (default deny). After deploying:

```bash
go run ./cmd/cli endpoint sync
go run ./cmd/cli group grant --tenant <code> --group <name> --all     # or specific endpoints, e.g. "GET /api/v1/users"
```

Groups (`/api/v1/groups`) already have full CRUD; the permissions of a group are managed through
`/api/v1/groups/:id/endpoints` (see `docs/rbac.md`).

To create many users at once from a spreadsheet, see [users-import.md](users-import.md).
