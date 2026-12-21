-- The logo of a tenant: a file of the tenant (see the file module), shown on the login page and in the apps.
-- tenants is a platform table without row level security, so there is no foreign key to files (which has it):
-- the service sets the column only to a file it stored for that tenant. A file that is gone leaves the id behind,
-- which clients show as "no logo".
ALTER TABLE tenants ADD COLUMN logo_file_id uuid;
