# Demo Guide

How to show this template to a client in about ten minutes, with data that makes the points by itself. One command
creates the data; the rest of this page is what to run and what to say.

Use a development database. Do not run the seed on production.

## 1. Prepare once

```bash
make docker-up
make env-init            # first time only
make migrate-dev
make run                 # keep this terminal open
```

In another terminal:

```bash
read -rsp "Demo password (min 10 characters): " PW; echo
printf '%s\n' "$PW" | go run ./cmd/cli demo seed --tenant demo --password-stdin
unset PW
```

To try one-time codes with a real inbox and phone, add `--email you@gmail.com --phone 0812xxxxxxxx` to the command: every
demo user gets `you+<username>@gmail.com` (plus addressing: one inbox, a different address per user, as the login needs)
and that number, the users that exist already too. Without a WhatsApp webhook the code is printed in the server log.
To undo it, run `go run ./cmd/cli demo restore-contact --tenant demo`: every demo user gets `<username>@<tenant>.example.com` again and no WhatsApp number.

The command syncs the endpoints first. It is safe to run again: what exists is kept, and the user visibility goes
back to the plan below (grants are only added, never removed).

## 2. What the seed creates

All users share the password you typed.

| Tenant | Username | Group | Sees in the user list | Can call |
|---|---|---|---|---|
| `demo` | `admin` | admin | every user of `demo` | everything |
| `demo` | `supervisor` | supervisor | only the supervisor group | list, read, add and edit users |
| `demo` | `kasir`, `kasir2` | kasir | only the kasir group | list and read users |
| `demo` | `budi` (position Manajer, level 50) | finansial | the whole finansial group | list, read and edit users |
| `demo` | `dedi`, `agus`, `deni` (position Staf, level 10) | finansial | each other, not `budi` | list, read and edit users |
| `demo-b` | `outsider` | kasir | only `outsider` | list and read users |

`demo-b` has a group with the same name (`kasir`) on purpose: it shows that a group name never crosses tenants.

## 3. The script

1. **Login as `admin`** (tenant `demo`). The user list shows all four users, each with its group, for example
   `kasir · kasir`. Open Groups: `admin` sees everything, `kasir` is limited to its own group.
2. **Login as `kasir`**. The list shows only `kasir` and `kasir2`. `admin` and `supervisor` are not there, and asking
   for them by id gives 404. The Groups tab is gone, because this group has no permission to read groups.
3. **Login as `outsider`** (tenant `demo-b`). Only `outsider` shows. The kasir users of `demo` are invisible even
   though the group has the same name: the tenant comes from the token, and the database enforces it again (RLS).
4. **Show the hierarchy.** Login as `budi` (manager of the finansial group): the list shows `budi`, `dedi`, `agus` and
   `deni`. Login as `dedi`: only `dedi`, `agus` and `deni`. `budi` is not in the list, asking for him by id gives 404,
   and `dedi` cannot give anyone a rank above his own. The rank is a number per user (0-1000), set in the user form or with
   `tenantctl user set-rank --tenant demo --username dedi --rank 10`.
5. **Change a rule live.** As `admin`, open the `kasir` group and set "Users this group can see" to "All users of the
   tenant". Log in as `kasir` again: now every user of `demo` shows (never `demo-b`). Set it back to "Only users of
   the same group". The same from the terminal:

```bash
go run ./cmd/cli group set-visibility --tenant demo --group kasir --visibility tenant
go run ./cmd/cli group set-visibility --tenant demo --group kasir --visibility group
```

6. **Show the API** (Postman, or curl). The login is a plain call with the tenant code in a header:

```bash
curl -s -X POST http://localhost:8080/api/v1/auth/login -H 'Content-Type: application/json' \
  -H 'X-Tenant-Code: demo' -d '{"username":"kasir","password":"<the demo password>"}'
curl -s http://localhost:8080/api/v1/users -H "Authorization: Bearer <access_token>"
```

   Every user in the answer has `group_id` and `group_name`.

## 4. Points to make

- Tenants are isolated twice: in the application (every query carries the tenant of the token) and in PostgreSQL (RLS).
- Permissions belong to groups and are denied unless allowed (`docs/rbac.md`).
- What a group sees in the user list is a separate setting (`user_visibility`), so a cashier does not see the whole company.
- Everything is also available through the API and the CLI, and the console, the web app and the mobile app use the same API.

## 4b. One organisation with a tree of units

The third demo tenant (`<code>-mabes`, for example `demo-mabes`) is one organisation: Mabes (`1`), Polda Jabar (`123`), Polda Jateng (`124`), Polres Bandung (`12345`), Polrestabes Semarang (`12456`), Polsek Cibiru (`1234567`), Polsek Buahbatu (`1234568`) and Polsek Banyumanik (`1245678`). The unit codes build the tree. Log in as `mabes` to see everyone, as `poldajabar` to see only Jabar, Bandung and Cibiru (not Mabes, not Jateng), and as `polsekcibiru` to see only Cibiru. The `orgadmin` user (group `admin`) manages the units and decides the permissions of every group.

The groups form a ladder; the default level of a group, the level of its position and the level of its users are the same number, and a head manages only the groups below its own level:

| Group (position) | Level | Users | What it can do |
|---|---|---|---|
| `komando` (Kapolri) | 100 | `mabes` | every button of Users, Groups, Units and Positions below its level (not the permissions of groups) |
| `kapolda` (Kapolda) | 90 | `poldajabar`, `poldajateng` | the same, inside its Polda |
| `wakapolda` (Wakapolda) | 80 | `wakapoldajabar`, `wakapoldajateng` | reads the branch, edits the people below; add, delete and structure buttons are not granted |
| `kapolres` (Kapolres) | 70 | `polresbandung`, `polrestabes` | like a Polda head, inside its Polres |
| `wakapolres` (Wakapolres) | 60 | `wakapolresbandung`, `wakapolrestabes` | like a Wakapolda |
| `kapolsek` (Kapolsek) | 50 | `polsekcibiru`, `polsekbuahbatu`, `polsekbanyumanik` | adds, edits, deactivates, deletes and reads the history of the members below; no import, no structure buttons and no Transfer, Promote or Demote (only Mabes, Polda and Polres move people and change levels) |
| `wakapolsek` (Wakapolsek) | 40 | `wakapolsekcibiru`, `wakapolsekbuahbatu`, `wakapolsekbuahbatu2`, `wakapolsekbanyumanik` | like a Wakapolda; the Kapolsek manages it |
| `anggota` (Anggota) | 10 | `anggotacibiru`, `anggotacibiru2`, `anggotabuahbatu` | reads only |

`anggotacibiru` and `anggotacibiru2` are peers in Polsek Cibiru: each sees the other and neither can change, deactivate, delete or read the history of the other; they do not see the Kapolsek of the same unit, nor Polsek Buahbatu beside it, and their groups, units and positions screens show only their own branch (see [hierarchy](../hierarchy.md)). A deputy is below the head of the same unit, so the head can manage it; give a deputy more buttons in Groups → Permissions as the administrator. A level that is not below the level of the person who adds a user is refused, never lowered silently (0 to 1000, higher is more senior; equal levels are peers). After changing the demo, run `endpoint sync` and `demo seed` again to add the new grants.

## 5. Reset

Run the seed again to put the user visibility back to the plan (grants you added stay). To remove it completely:

```bash
go run ./cmd/cli tenant suspend --code demo
go run ./cmd/cli tenant delete --code demo --confirm demo
go run ./cmd/cli tenant suspend --code demo-b
go run ./cmd/cli tenant delete --code demo-b --confirm demo-b
```
