# Hierarchy: who sees and manages what

One rule runs through users, groups, units and positions: **from above you see and manage everything below; from
below you see and manage nothing above.** Peers (the same level in the same unit and group) see each other and
change nothing of each other.

"Above" is decided by two things you already know: the **level** (0-1000, see [positions](positions.md)) inside a
group and a unit, and the **unit code** (a unit whose code starts with yours is below you, see [units](users-api.md)).
Users who see the whole tenant (the group has visibility `tenant`, for example the administrator) are not limited.

## Users

| Action | A user who sees the own group | A user who sees units (a commander) |
|---|---|---|
| See | the group, up to the own level | the own unit up to the own level, and every unit below |
| Edit, deactivate, delete, set a password, read the history | users of the group with a **lower** level | users of the own group in a unit **below**, and in the own unit with a **lower** level |
| Themselves | always | always |

Every user in a list and in a single read carries `can_manage` (`true` or `false`): the screens use it to hide the
buttons. The server refuses anyway (`403`, code `forbidden`).

## Groups, units, positions

A limited user (not tenant-wide) only sees their branch:

- **Groups**: the own groups (the primary one and the extra ones). A limited user cannot create, edit, delete a
  group or open its permissions (`403`); that is the job of the administrator.
- **Units**: the path from the top to the own unit (for Polsek Cibiru: Mabes, Polda, Polres, Polsek), the own unit
  and the units below. A unit beside (another Polsek) is not listed and is `404`. A unit is created, edited and
  deleted only **below** the own unit (`403` otherwise).
- **Positions**: up to the own level. A position is created, edited and deleted only **below** the own level, and
  never raised to the own level or above.

Groups, units and positions carry `can_manage` too, for the same purpose.

## What the screens show: `GET /api/v1/auth/permissions`

Returns `{"permissions": ["GET /api/v1/users", "POST /api/v1/units", ...]}`: the endpoints the signed-in user may
call (the union of the permissions of all their groups). Screens hide a button (add, import, edit, delete) when its
endpoint is missing. It is only a convenience: every request is checked again on the server.

## Importing from Excel

Users, groups, units and positions have a template and an import endpoint. The file is checked first; one wrong row
refuses the whole file (`dry_run=true` only checks).

| Resource | Template | Import | Columns |
|---|---|---|---|
| Users | `GET /users/import/template` | `POST /users/import` | `username, email, name, password`; optional `group, is_active` |
| Groups | `GET /groups/import/template` | `POST /groups/import` | `name`; optional `description, user_visibility, default_rank` |
| Units | `GET /units/import/template` | `POST /units/import` | `code, name` |
| Positions | `GET /positions/import/template` | `POST /positions/import` | `name, level`; optional `description` |

A commander imports users into the own group and from the own unit down, units below the own unit and positions
below the own level. Only a user who sees the whole tenant imports groups. Grant the endpoints per group like any
other (`endpoint sync`, then the permissions screen).

## Demo

`demo seed` creates the organisation `demo-mabes` with the groups `komando` (commanders) and `anggota` (read only),
and two peers `anggotacibiru` (A) and `anggotacibiru2` (B) in Polsek Cibiru, plus Polsek Buahbatu beside it. Sign in
as A: B is listed but cannot be changed; Buahbatu does not appear in the units; groups and positions show only what
belongs to A.
