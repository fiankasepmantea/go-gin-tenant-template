# Users API (`/api/v1/users`)

A tenant administrator manages the users of their own tenant through the API. Before this, users could only be
created with the CLI (`tenantctl user create`).

| Method | Path | Purpose |
|---|---|---|
| GET | `/users` | list users, each with `group_name` (filters `username`, `email`, `name` (contain the text, ignoring case; `%` and `_` are plain characters), `is_active`, `group_id`, `unit_id`; sort `username`, `email`, `name`, `created_at`; `page`, `per_page`, `from`, `to`) |
| GET | `/users/:id` | one user |
| POST | `/users` | create a user: `username`, `email`, `phone` (optional WhatsApp number; `0812...` or `+62812...`, stored as `+62812...`, may be shared by users, 422 when invalid), `name`, `password` (at least 10 characters), `group_id` (optional), `is_active` (default true) |
| PATCH | `/users/:id` | change `email`, `phone` (`""` removes it), `name`, `group_id` (`""` removes the user from the group), `is_active` |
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
- **Hierarchy inside a group**: a user has `group_rank` (0-1000, default 0). In a group with `user_visibility` `group`,
  a user sees the users of their group whose rank is lower or equal to their own: a manager (rank 10) sees the staff
  (rank 1), the staff does not see the manager, and equal ranks see each other. Everyone starts at 0, so nothing
  changes until ranks are set. The rule is the same as above for everything else: a user above your rank is 404 on get,
  patch, delete and password. Nobody can give a rank above their own (403), so a user cannot lift themselves or a
  colleague. An administrator whose group shows the whole tenant has no such limit. With `tenant` visibility the rank
  has no effect.

- **Default rank**: a group has `default_rank` (0-1000, `tenantctl group set-default-rank`, or in the group form). A new user
  without a `group_rank` gets the default rank of the group; a rank that is sent wins. A creator who is limited
  by their own rank gets the default clamped to their own rank. Ranks only order people (10, 20, 30...): they are not a head count.
- **Picture**: `PUT /users/:id/avatar` (multipart field `file`; PNG, JPEG, GIF or WebP; at most 5 MiB) stores the picture as a
  file of the tenant (purpose `avatar`) and removes the old one; `DELETE /users/:id/avatar` removes it. The user carries
  `avatar_file_id`. A person who may change the user may change the picture. A non-image is 422.
  `GET /auth/users/:id/avatar` streams the picture to anyone who can see the user (no grant needed, 404 when none).
- **Search**: `GET /users?q=text` finds users whose name, username, email, unit name or group name contains the text (ignoring case). The column filters `name`, `username` and `email` still work, one column each.
- **Position**: a user has `position_id` (the response also carries `position_name`). A new user takes the level of the position unless `group_rank` is sent; changing the position of a user sets the level too, unless `group_rank` is sent; sending the same position back changes nothing. `position_id` `""` removes it; an unknown id is 400. Filter `?position_id=`; `?q=` also searches the position name. The positions are `/api/v1/positions` (see [positions](positions.md)).
- **Who am I**: `GET /auth/profile` returns the signed-in user with group, level, unit and picture (no grant needed).
- **History of moves**: when `unit_id` or `group_id` of a user changes, the API records the old and the new unit and group
  (names and codes as they were, so renames do not rewrite history). each row has `user_transfer_id` and `user_transfer_unique`. `GET /users/:id/transfers` lists them, newest
  first (at most 200). A move to a unit outside the tree of the person who makes it is refused as usual.
- **Units (one tenant per organisation)**: an organisation such as Mabes Polri is one tenant, and its structure is a
  tree of units inside it. A unit has a `code` of 1-30 digits and a `name` (`/api/v1/units`, administrators only: the
  list is not filtered). The code builds the tree and never changes: `123` is below `1`, `12345` is below `123`, and
  `124` is beside `123`. A user has `unit_id` (the response also carries `unit_code` and `unit_name`). In a group with
  `user_visibility` `unit`, a user sees the users of the own unit with a rank up to their own, and every user of the
  units below; never the units above or beside, and never another tenant. Get, patch, delete and password of a user
  outside that answer 404. A user can create users only in the own unit or below (none means the own unit), can move
  a user only to the own unit or below, and cannot remove a user from every unit (403 outside your unit). The group of
  a new user is the group of the creator. The rank cap above applies only to users who end up in the own unit; users
  of a unit below may have any rank. A user of a unit group can see the users below but change (edit, delete, reset the password of) only those of their own group (403 otherwise), so a superior cannot touch an administrator who sits in a unit below. Import is refused (403). A unit that has users or units below cannot be deleted
  (409). A user without a unit sees only themselves. The tree starts at the top unit of the organisation (a ministry
  above it would need shorter codes and is not modelled).
- **Two roles (extra groups)**: `group_id` is the primary group. `extra_group_ids` (at most 20) gives a person more
  groups, and the response lists them as `extra_groups` (`group_id` and `name`). The permissions of all groups add
  up (an endpoint is allowed when any group of the user is granted it). The list of users a person sees follows the
  widest `user_visibility` of all their groups (`tenant` beats `unit`, which beats `group`); in a group with
  visibility `group`, the primary group decides which group is shown, and `group_rank` is the level in the primary
  group. On `PATCH`, `extra_group_ids` replaces the list, an empty list removes all of them, and leaving it out keeps
  them. Only a user who sees the whole tenant can change extra groups (403 otherwise; sending them back unchanged is
  fine), because they hand out permissions. An unknown group answers 400. A group that is still the primary or an
  extra group of someone cannot be deleted (409). A change of the groups is seen by the authorization cache within
  30 seconds. Move someone for good with `group_id`; add a second role with `extra_group_ids`.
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

## Changes of career

Every change of unit, group, position or level adds a row to the history (`GET /users/:id/transfers`) with `kind`: the action that was used (`transfer`, `promotion` or `demotion`: a promotion that also gives another group is still a promotion), or, for a plain edit by an administrator, derived from what changed (`transfer` when the unit or group changed, `promotion` or `demotion` when the level changed, `position` when only the position changed), the names before and after (`from_*`/`to_*` for unit, group, position) and the levels (`from_rank`, `to_rank`), and `changed_by_name`. A user below can never be given a level equal to or above the level of the one who changes them (403, code `above_rank`). The default page size of every list is 10.

`PATCH /units/:id` also accepts `code`: digits only, not related by prefix to another unit (400), not already used (409); the codes of the units below follow the change.

## Transfer, promote and demote

Moving a user and changing the level are three actions with their own permissions, so a group can be allowed to edit users without being allowed to move them (in the demo only Mabes, Polda and Polres can; a Polsek and the deputies cannot):

| Endpoint | Body | Does |
|---|---|---|
| `POST /users/:id/transfer` | `unit_id` and/or `group_id` | Transfer (Mutasi): another unit or group, the level stays |
| `POST /users/:id/promote` | `position_id`, optional `group_id` | Promote (Naik jabatan): a position with a higher level than the user has now |
| `POST /users/:id/demote` | `position_id`, optional `group_id` | Demote (Turun jabatan): a position with a lower level |

The level of the user follows the position. The wrong direction is 400 (`validation_failed`, field `position_id`, rule `direction`). The same rules as before apply (units below, levels below the own, holders per unit). `PATCH /users/:id` stays for name, email, status and extra groups: a user with limits who sends another unit, group, position or level gets 403 (the same values sent back are fine). A user who decides permissions (the administrator) can still change everything with `PATCH`.
