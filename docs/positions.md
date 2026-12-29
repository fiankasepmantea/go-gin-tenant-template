# Positions

A position is a job of your organisation with a **level** from 0 to 1000. A higher level is more senior. The same table serves a
company (Direktur, Manajer, Supervisor, Staf) and an agency (Kapolres, Wakapolres, Kapolsek, Anggota).

## Why

Without positions, the level of every user is a number somebody types. People type 88 for one and 3 for another, and nobody
knows what the numbers mean. With positions the ladder is written down once, with names, and a user only picks a job.

## How the level is used

- The level decides who sees whom. In a group set to `group`, a user sees the users of the same group with a level lower or
  equal to their own. In a group set to `unit`, a user sees the people of their own unit with a level lower or equal, and every
  user of the units below.
- Equal levels are peers: they see each other and neither is above the other.
- Levels are compared only inside one group or unit and one tenant. A level in another tenant means nothing here.
- Nobody can give a level above their own.
- An administrator (a group that sees the whole tenant) is not limited by levels.

## Three numbers called level

| Where | Name | What it is for |
|---|---|---|
| Position | `level` | The level of a job (Kapolsek 50, Wakil Kapolsek 40). **When a user gets a position, the user gets this level.** |
| Group | `default_rank` | The level a new member gets when no position is chosen, and the place of the group in the ladder: a superior manages only the groups whose `default_rank` is **below** their own level. |
| User | `group_rank` | The level this person has now. It is copied when the user is created or gets another position; it can be set by hand as an exception. Everything (who sees whom, who edits whom) is decided with this number. |

Keep them in step: the group of the deputies, the position "Wakil Kapolsek" and its people should all have the same
level, below the level of the head. A new user whose level (from the position, the group or a typed value) is not
below the level of whoever adds them is **refused**, never silently lowered: a deputy with the level of the chief
would be a peer, and a peer can only be viewed, not managed.

## Choosing the levels

Leave gaps. Use steps of 10 (Staf 10, Supervisor 30, Manajer 50, Direktur 100), so a new job can be added between two others
later without changing anybody. The level only gives an order: it does not count people. One manager with 100 staff and one
manager with 3 staff both have level 50.

A level does not separate teams. Two managers of the same level in the same group see each other's staff. To keep teams apart,
use units (one unit per team) with a group that shows units.

## API

`/api/v1/positions` follows the other lists (filter `level`, contains `name`, sort `level`, `name`, `created_at`):

| Method | Body | Notes |
|---|---|---|
| `POST` | `{"name":"Manajer","level":50,"description":"","max_per_unit":0}` | the name is unique in the tenant, ignoring case |
| `PATCH /:id` | any of `name`, `level`, `description` | a new level is written to every user who holds the position |
| `DELETE /:id` | | 409 while a user holds it |

A user is given a position with `position_id` when created or changed. Without `group_rank` the level is the level of the
position; a `group_rank` that is sent wins (an exception for one person). Sending the position a user already has changes nothing,
so a level set by hand stays.

Give `GET /positions` to everyone who adds users (the form lists the jobs); give the writes only to administrators.

`tenantctl demo seed` creates the positions of the demo tenants.

## Holders per unit

`max_per_unit` (default `0`, no limit) is the most users of one unit that can hold the position: `1` for the head of a unit (Kapolri, Kapolda, Kapolres, Kapolsek), `2` for "at most two deputies" (Wakapolres), `0` for a member. It is checked when a user is added, when the position changes (also by Promote or Demote) and when the user is moved into another unit (409, code `position_taken`). Holders that already exist are not removed when the limit is set.
