# Branding: the name and the logo of a tenant

A tenant has a name and, if the administrator uploads one, a logo. The login page and the apps show them, so a
person who opens `demo-mabes.example.com` sees their own organisation before signing in.

## Why it is a module of its own

`tenants` is a platform table **without row level security**: the login has to turn a tenant code (the subdomain or
the header) into a `tenant_id` before any tenant is known, so the table cannot depend on one. The logo is a file,
and files belong to a tenant and are protected by row level security. The `branding` module is the bridge:

| Who | Endpoint | Notes |
|---|---|---|
| Anybody, no token | `GET /api/v1/public/tenants/:code/branding` | `code`, `name`, `has_logo`, `logo_url`. 404 for an unknown, badly written or suspended code (all the same answer) |
| Anybody, no token | `GET /api/v1/public/tenants/:code/logo` | the image, with `nosniff`, a sandboxing CSP and an `ETag` (the file id; a new logo is a new file, so a cache never shows an old one). 404 when there is none |
| Tenant administrator | `GET /api/v1/tenant` | the own tenant |
| Tenant administrator | `PUT /api/v1/tenant/logo` | `multipart/form-data`, field `file`; PNG, JPEG, GIF or WebP, at most 2 MiB. The old logo is removed |
| Tenant administrator | `DELETE /api/v1/tenant/logo` | |

The three administrator endpoints are decided by RBAC like any other: run `tenantctl endpoint sync`, then grant
them to the group of the administrator (a group with "all endpoints" has them already).

## How it stays safe

- A client never names a file. The public read looks the tenant up by code, takes the file id **from the tenants
  row** and opens it in a transaction bound to that tenant. Nobody can read another file this way.
- The own tenant comes from the token. An administrator cannot set the logo of another tenant, and a platform
  token (no tenant) gets 403 on these endpoints.
- SVG is refused (it can carry scripts); only the image types above are kept, detected from the bytes.
- `tenants.logo_file_id` (migration 20) has no foreign key, because the tables are in different security worlds; the
  service only sets it to a file it stored for that tenant.
