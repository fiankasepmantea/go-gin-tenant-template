# Authorization (RBAC)

Authentication answers "who is this?" (see [authentication.md](authentication.md)). Authorization answers "may
this caller use this endpoint?". It is **default deny**: a request is refused unless a rule says yes.

## The model

| Table | Meaning |
|---|---|
| `endpoints` | The whitelist: one row per API route (`method` + route pattern). Global, not per tenant. |
| `groups` | A role of one tenant (for example `admin`, `cashier`). |
| `group_endpoints` | Which endpoints a group may use. One set per tenant group. |
| `users.group_id` | The group of a user. |

An endpoint is identified by the HTTP method and the **Gin route pattern** (`GET /api/v1/groups/:id`), never the
raw URL, so `/groups/1` and `/groups/2` are the same endpoint and a client cannot change the match by editing the
path (`/groups/../x`, encoding, trailing slash).

Two columns of `endpoints` change the rule:

- `scope`: `tenant` (used by users of a tenant) or `platform` (used by platform admins). A caller of the other
  level is always refused.
- `is_public`: any authenticated caller of the right level may use it, no group grant needed. It is still behind
  a valid login. Declare it in `overrides`; it cannot be granted because there is nothing to grant.

## The decision, in order

1. No verified token: 401.
2. The route is not in `endpoints` (or was deleted): 403 (`unregistered_endpoint`).
3. The level of the token does not match `scope`: 403 (`wrong_level`).
4. Platform admin on a `platform` endpoint: allowed.
5. Tenant user: the user must exist in the tenant, not deleted, and `is_active` (otherwise 401); a `public`
   endpoint is then allowed; otherwise the user needs a group (403 `no_group`) that was granted the endpoint
   (403 `not_granted`).
6. Any error while deciding (database down): the request is refused with 5xx. It never falls open.

The reason of every refusal is written to the server log (`access_denied`, with user, tenant and route) and
is **not** sent to the client, who only sees `forbidden`.

The group of the user is read from the database, not from the token, so moving a user to another group or
deactivating them applies without waiting for the access token to expire.

## Middleware order

`internal/app` builds one chain for all modules:

```
Authenticate  ->  TenantTx  ->  Authorize  ->  handler
```

`Authorize` runs inside the tenant transaction, so its queries are under row level security like everything
else. Routes under `/api/v1/auth/` are public by design (they authenticate themselves) and are not part of the
whitelist.

## Workflow when you add or change routes

```bash
make migrate-dev           # schema changes, if any (this phase added 000008: endpoints.scope)
make sync-endpoints        # = tenantctl endpoint sync: writes the routes of the code into `endpoints`
tenantctl group grant --tenant acme --group admin --all
```

Run `endpoint sync` **before** the new version takes traffic. New routes start without any grant, so they are
refused until you grant them. Routes that no longer exist are reported and kept; `--prune` soft-deletes them.
A route that needs a non-default rule (`platform` scope, or public) is declared once in `overrides` in
`internal/modules/endpoint/endpoint.go`; the sync applies it. Routes without an override keep whatever `scope` and
`is_public` they have in the database, so a hand edit is not overwritten, but it is also not reproducible on
another environment: prefer the override.

The list is read from the same code that serves the API (`app.Routes(app.Modules(...))`), so the whitelist cannot
drift from the real routes. A new module only has to be added to `app.Modules`.

## First tenant, end to end

```bash
tenantctl tenant create --code acme --name "Acme Inc"
tenantctl endpoint sync
tenantctl group create --tenant acme --name admin --description "Full access"
tenantctl group grant  --tenant acme --group admin --all
printf '%s\n' "$PW" | tenantctl user create --tenant acme --username admin --email admin@acme.test \
     --name "Acme Admin" --group admin --password-stdin
```

`--all` grants every `tenant` scope, non-public endpoint that exists at that moment. After a deploy with new
routes, run `endpoint sync` and `group grant` again (grants are only added, never removed, by the CLI).
To grant one endpoint: `--endpoint "GET /api/v1/groups"` (repeatable; the route pattern, not a URL).

### Which users a group sees

Permissions say what a group may call; `groups.user_visibility` says which users it sees in `/users`:
`tenant` (default, every user of the tenant) or `group` (only the users of the own group). Set it when creating the
group (`group create --visibility group`, or `user_visibility` in `POST /groups`) or later
(`tenantctl group set-visibility --tenant acme --group kasir --visibility group`, or `PATCH /groups/:id`).
Inside a `group` group the rank of the user (`users.group_rank`, `PATCH /users/:id` or
`tenantctl user set-rank --tenant acme --username budi --rank 10`) adds a hierarchy: users see the users of the group
of lower or equal rank, so a manager sees the staff and the staff does not see the manager.
A user can also have extra groups (two roles, see `docs/users-api.md`): the endpoints they may call are the union of the grants of all their groups, and the widest `user_visibility` wins.
A third value, `unit`, is for an organisation with a tree of units (see `docs/users-api.md`, "Units"): members see their own
unit and every unit below it, never above or beside. Give `/units` (create, change, delete units) only to administrators,
and run `tenantctl endpoint sync` after deploying so that the new routes exist.
A group that is also allowed to edit groups can change its own setting, so give `PATCH /groups/:id` only to administrators.
It never reaches across tenants: that is RLS and the tenant filter, and they come first. See `docs/users-api.md`.

## Managing permissions through the API

These endpoints are protected by RBAC like everything else (the caller needs the permission to manage permissions):

| Request | Purpose |
|---|---|
| `GET /api/v1/rbac/endpoints` | The endpoints that can be granted (tenant scope, not public). |
| `GET /api/v1/groups/:id/permissions` | The endpoints granted to a group. |
| `PUT /api/v1/groups/:id/permissions` | Replace the set: `{"endpoint_ids": ["<uuid>", ...]}`. `[]` revokes everything. |

An unknown or non-grantable id answers 422 and changes nothing; a group of another tenant answers 404.

## Caching and its limits

Endpoints (60 s), users and grants (30 s) are cached in the process (`internal/platform/ttlcache`, bounded).
A change made through the API of the same process applies at once. A change made by the CLI or by another
replica applies after at most the TTL. If you need instant effect across replicas, replace the cache with Redis
(phase 5d); the `rbac.Service` is the only place that needs to change.

## Known limits

- A **suspended tenant** is stopped at login and refresh, but an access token that is already issued keeps working
  until it expires (15 minutes), because `Authorize` does not look at the tenant row.
- An expired access token is answered with `unauthorized`, the same as an invalid one.
- A group that still has users cannot be deleted (409 `conflict`, `core.ErrInUse`). Users of a group that was removed some other way (database, older versions) have no permissions but are not deleted.
