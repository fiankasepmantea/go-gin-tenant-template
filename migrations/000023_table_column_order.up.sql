-- Column order of every table: <table>_id, <table>_unique, tenant_id, the other columns, created_at, updated_at,
-- deleted_at. PostgreSQL cannot move a column, so every table is rebuilt: the new tables are made in a scratch schema,
-- the rows are copied, the old tables are dropped and the new ones are moved to public. Names, constraints,
-- indexes, triggers and row level security policies are the same as before.
--
-- Two kinds of columns are new here: positions.unique_per_unit (one holder per unit, for the head of a unit) and the
-- career columns of user_transfers (kind, from/to position and level).
--
-- The tables are owned by the migration role, and FORCE ROW LEVEL SECURITY would hide every row from it, so the
-- old tables are opened for the copy first.

CREATE SCHEMA mig_new;

ALTER TABLE public.app_versions NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.endpoints NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.files NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.group_endpoints NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.groups NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.password_resets NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.positions NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.tenants NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.units NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.user_groups NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.user_tokens NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.user_transfers NO FORCE ROW LEVEL SECURITY;
ALTER TABLE public.users NO FORCE ROW LEVEL SECURITY;

-- app_versions
CREATE TABLE mig_new.app_versions (
    app_version_id uuid NOT NULL,
    app_version_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    platform text NOT NULL,
    version text NOT NULL,
    min_supported_version text NOT NULL,
    is_force_update boolean DEFAULT false NOT NULL,
    release_notes text DEFAULT ''::text NOT NULL,
    store_url text DEFAULT ''::text NOT NULL,
    package_key text,
    package_size bigint,
    package_sha256 text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT app_versions_package_all_or_none CHECK ((((package_key IS NULL) AND (package_size IS NULL) AND (package_sha256 IS NULL)) OR ((package_key IS NOT NULL) AND (package_size > 0) AND (package_sha256 IS NOT NULL)))),
    CONSTRAINT app_versions_platform_valid CHECK ((platform = ANY (ARRAY['android'::text, 'ios'::text, 'web'::text])))
);
INSERT INTO mig_new.app_versions (app_version_id, app_version_unique, platform, version, min_supported_version, is_force_update, release_notes, store_url, created_at, updated_at, deleted_at, package_key, package_size, package_sha256) OVERRIDING SYSTEM VALUE SELECT app_version_id, app_version_unique, platform, version, min_supported_version, is_force_update, release_notes, store_url, created_at, updated_at, deleted_at, package_key, package_size, package_sha256 FROM public.app_versions;
SELECT setval(pg_get_serial_sequence('mig_new.app_versions', 'app_version_unique'), COALESCE((SELECT max(app_version_unique) FROM mig_new.app_versions), 0) + 1, false);

-- endpoints
CREATE TABLE mig_new.endpoints (
    endpoint_id uuid NOT NULL,
    endpoint_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    method text NOT NULL,
    path text NOT NULL,
    name text DEFAULT ''::text NOT NULL,
    is_public boolean DEFAULT false NOT NULL,
    scope text DEFAULT 'tenant'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT endpoints_method_valid CHECK ((method = ANY (ARRAY['GET'::text, 'POST'::text, 'PUT'::text, 'PATCH'::text, 'DELETE'::text]))),
    CONSTRAINT endpoints_scope_valid CHECK ((scope = ANY (ARRAY['tenant'::text, 'platform'::text])))
);
INSERT INTO mig_new.endpoints (endpoint_id, endpoint_unique, method, path, name, is_public, created_at, updated_at, deleted_at, scope) OVERRIDING SYSTEM VALUE SELECT endpoint_id, endpoint_unique, method, path, name, is_public, created_at, updated_at, deleted_at, scope FROM public.endpoints;
SELECT setval(pg_get_serial_sequence('mig_new.endpoints', 'endpoint_unique'), COALESCE((SELECT max(endpoint_unique) FROM mig_new.endpoints), 0) + 1, false);

-- files
CREATE TABLE mig_new.files (
    file_id uuid NOT NULL,
    file_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id uuid NOT NULL,
    uploaded_by uuid,
    name text NOT NULL,
    content_type text NOT NULL,
    size bigint NOT NULL,
    purpose text DEFAULT ''::text NOT NULL,
    storage_key text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT files_size_check CHECK ((size > 0))
);
INSERT INTO mig_new.files (file_id, file_unique, tenant_id, uploaded_by, name, content_type, size, purpose, storage_key, created_at, updated_at, deleted_at) OVERRIDING SYSTEM VALUE SELECT file_id, file_unique, tenant_id, uploaded_by, name, content_type, size, purpose, storage_key, created_at, updated_at, deleted_at FROM public.files;
SELECT setval(pg_get_serial_sequence('mig_new.files', 'file_unique'), COALESCE((SELECT max(file_unique) FROM mig_new.files), 0) + 1, false);

-- group_endpoints
CREATE TABLE mig_new.group_endpoints (
    group_endpoint_id uuid NOT NULL,
    group_endpoint_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id uuid NOT NULL,
    group_id uuid NOT NULL,
    endpoint_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone
);
INSERT INTO mig_new.group_endpoints (group_endpoint_id, group_endpoint_unique, tenant_id, group_id, endpoint_id, created_at, updated_at, deleted_at) OVERRIDING SYSTEM VALUE SELECT group_endpoint_id, group_endpoint_unique, tenant_id, group_id, endpoint_id, created_at, updated_at, deleted_at FROM public.group_endpoints;
SELECT setval(pg_get_serial_sequence('mig_new.group_endpoints', 'group_endpoint_unique'), COALESCE((SELECT max(group_endpoint_unique) FROM mig_new.group_endpoints), 0) + 1, false);

-- groups
CREATE TABLE mig_new.groups (
    group_id uuid NOT NULL,
    group_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    user_visibility text DEFAULT 'tenant'::text NOT NULL,
    default_rank integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT groups_default_rank_range CHECK (((default_rank >= 0) AND (default_rank <= 1000))),
    CONSTRAINT groups_user_visibility_valid CHECK ((user_visibility = ANY (ARRAY['tenant'::text, 'group'::text, 'unit'::text])))
);
INSERT INTO mig_new.groups (group_id, group_unique, tenant_id, name, description, created_at, updated_at, deleted_at, user_visibility, default_rank) OVERRIDING SYSTEM VALUE SELECT group_id, group_unique, tenant_id, name, description, created_at, updated_at, deleted_at, user_visibility, default_rank FROM public.groups;
SELECT setval(pg_get_serial_sequence('mig_new.groups', 'group_unique'), COALESCE((SELECT max(group_unique) FROM mig_new.groups), 0) + 1, false);

-- password_resets
CREATE TABLE mig_new.password_resets (
    password_reset_id uuid NOT NULL,
    password_reset_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id uuid,
    user_id uuid NOT NULL,
    token_hash bytea NOT NULL,
    ip_address text DEFAULT ''::text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    used_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone
);
INSERT INTO mig_new.password_resets (password_reset_id, password_reset_unique, tenant_id, user_id, token_hash, ip_address, expires_at, used_at, created_at, updated_at, deleted_at) OVERRIDING SYSTEM VALUE SELECT password_reset_id, password_reset_unique, tenant_id, user_id, token_hash, ip_address, expires_at, used_at, created_at, updated_at, deleted_at FROM public.password_resets;
SELECT setval(pg_get_serial_sequence('mig_new.password_resets', 'password_reset_unique'), COALESCE((SELECT max(password_reset_unique) FROM mig_new.password_resets), 0) + 1, false);

-- positions
CREATE TABLE mig_new.positions (
    position_id uuid NOT NULL,
    position_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id uuid NOT NULL,
    name text NOT NULL,
    level integer NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    unique_per_unit boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT positions_level_valid CHECK (((level >= 0) AND (level <= 1000)))
);
INSERT INTO mig_new.positions (position_id, position_unique, tenant_id, name, level, description, created_at, updated_at, deleted_at) OVERRIDING SYSTEM VALUE SELECT position_id, position_unique, tenant_id, name, level, description, created_at, updated_at, deleted_at FROM public.positions;
SELECT setval(pg_get_serial_sequence('mig_new.positions', 'position_unique'), COALESCE((SELECT max(position_unique) FROM mig_new.positions), 0) + 1, false);

-- tenants
CREATE TABLE mig_new.tenants (
    tenant_id uuid NOT NULL,
    tenant_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    code text NOT NULL,
    name text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    db_ref text,
    logo_file_id uuid,
    contract_amount bigint,
    contract_starts_on date,
    contract_ends_on date,
    grace_days integer DEFAULT 7 NOT NULL,
    contract_note text,
    suspended_at timestamp with time zone,
    suspended_reason text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT tenants_code_format CHECK ((code ~ '^[a-z0-9][a-z0-9-]{1,62}$'::text)),
    CONSTRAINT tenants_contract_amount_valid CHECK (((contract_amount IS NULL) OR (contract_amount >= 0))),
    CONSTRAINT tenants_contract_dates_valid CHECK (((contract_starts_on IS NULL) OR (contract_ends_on IS NULL) OR (contract_ends_on >= contract_starts_on))),
    CONSTRAINT tenants_db_ref_format CHECK (((db_ref IS NULL) OR (db_ref ~ '^[a-z][a-z0-9_]{0,30}$'::text))),
    CONSTRAINT tenants_grace_days_valid CHECK (((grace_days >= 0) AND (grace_days <= 365))),
    CONSTRAINT tenants_status_valid CHECK ((status = ANY (ARRAY['active'::text, 'suspended'::text])))
);
INSERT INTO mig_new.tenants (tenant_id, tenant_unique, code, name, status, created_at, updated_at, deleted_at, db_ref, logo_file_id, contract_amount, contract_starts_on, contract_ends_on, grace_days, contract_note, suspended_at, suspended_reason) OVERRIDING SYSTEM VALUE SELECT tenant_id, tenant_unique, code, name, status, created_at, updated_at, deleted_at, db_ref, logo_file_id, contract_amount, contract_starts_on, contract_ends_on, grace_days, contract_note, suspended_at, suspended_reason FROM public.tenants;
SELECT setval(pg_get_serial_sequence('mig_new.tenants', 'tenant_unique'), COALESCE((SELECT max(tenant_unique) FROM mig_new.tenants), 0) + 1, false);

-- units
CREATE TABLE mig_new.units (
    unit_id uuid NOT NULL,
    unit_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id uuid NOT NULL,
    code text NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT units_code_valid CHECK ((code ~ '^[0-9]{1,30}$'::text))
);
INSERT INTO mig_new.units (unit_id, unit_unique, tenant_id, code, name, created_at, updated_at, deleted_at) OVERRIDING SYSTEM VALUE SELECT unit_id, unit_unique, tenant_id, code, name, created_at, updated_at, deleted_at FROM public.units;
SELECT setval(pg_get_serial_sequence('mig_new.units', 'unit_unique'), COALESCE((SELECT max(unit_unique) FROM mig_new.units), 0) + 1, false);

-- user_groups
CREATE TABLE mig_new.user_groups (
    user_group_id uuid NOT NULL,
    user_group_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    group_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone
);
INSERT INTO mig_new.user_groups (user_group_id, tenant_id, user_id, group_id, created_at, user_group_unique, updated_at, deleted_at) OVERRIDING SYSTEM VALUE SELECT user_group_id, tenant_id, user_id, group_id, created_at, user_group_unique, updated_at, deleted_at FROM public.user_groups;
SELECT setval(pg_get_serial_sequence('mig_new.user_groups', 'user_group_unique'), COALESCE((SELECT max(user_group_unique) FROM mig_new.user_groups), 0) + 1, false);

-- user_tokens
CREATE TABLE mig_new.user_tokens (
    user_token_id uuid NOT NULL,
    user_token_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id uuid,
    user_id uuid NOT NULL,
    token_hash bytea NOT NULL,
    user_agent text DEFAULT ''::text NOT NULL,
    ip_address text DEFAULT ''::text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    revoked_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone
);
INSERT INTO mig_new.user_tokens (user_token_id, user_token_unique, tenant_id, user_id, token_hash, user_agent, ip_address, expires_at, revoked_at, created_at, updated_at, deleted_at) OVERRIDING SYSTEM VALUE SELECT user_token_id, user_token_unique, tenant_id, user_id, token_hash, user_agent, ip_address, expires_at, revoked_at, created_at, updated_at, deleted_at FROM public.user_tokens;
SELECT setval(pg_get_serial_sequence('mig_new.user_tokens', 'user_token_unique'), COALESCE((SELECT max(user_token_unique) FROM mig_new.user_tokens), 0) + 1, false);

-- user_transfers
CREATE TABLE mig_new.user_transfers (
    user_transfer_id uuid NOT NULL,
    user_transfer_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id uuid NOT NULL,
    user_id uuid NOT NULL,
    changed_by uuid,
    kind text DEFAULT 'transfer'::text NOT NULL,
    from_unit_code text,
    from_unit_name text,
    to_unit_code text,
    to_unit_name text,
    from_group_name text,
    to_group_name text,
    from_position_name text,
    to_position_name text,
    from_rank integer,
    to_rank integer,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT user_transfers_kind_valid CHECK ((kind = ANY (ARRAY['transfer'::text, 'promotion'::text, 'demotion'::text, 'position'::text])))
);
INSERT INTO mig_new.user_transfers (user_transfer_id, tenant_id, user_id, changed_by, from_unit_code, from_unit_name, to_unit_code, to_unit_name, from_group_name, to_group_name, created_at, user_transfer_unique, updated_at, deleted_at) OVERRIDING SYSTEM VALUE SELECT user_transfer_id, tenant_id, user_id, changed_by, from_unit_code, from_unit_name, to_unit_code, to_unit_name, from_group_name, to_group_name, created_at, user_transfer_unique, updated_at, deleted_at FROM public.user_transfers;
SELECT setval(pg_get_serial_sequence('mig_new.user_transfers', 'user_transfer_unique'), COALESCE((SELECT max(user_transfer_unique) FROM mig_new.user_transfers), 0) + 1, false);

-- users
CREATE TABLE mig_new.users (
    user_id uuid NOT NULL,
    user_unique bigint GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id uuid,
    level text DEFAULT 'tenant'::text NOT NULL,
    username text NOT NULL,
    email text NOT NULL,
    name text NOT NULL,
    password_hash text NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    group_id uuid,
    group_rank integer DEFAULT 0 NOT NULL,
    unit_id uuid,
    position_id uuid,
    avatar_file_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT users_group_rank_valid CHECK (((group_rank >= 0) AND (group_rank <= 1000))),
    CONSTRAINT users_level_tenant CHECK ((((level = 'platform'::text) AND (tenant_id IS NULL) AND (group_id IS NULL)) OR ((level = 'tenant'::text) AND (tenant_id IS NOT NULL)))),
    CONSTRAINT users_level_valid CHECK ((level = ANY (ARRAY['platform'::text, 'tenant'::text])))
);
INSERT INTO mig_new.users (user_id, user_unique, tenant_id, level, group_id, username, email, name, password_hash, is_active, created_at, updated_at, deleted_at, group_rank, unit_id, avatar_file_id, position_id) OVERRIDING SYSTEM VALUE SELECT user_id, user_unique, tenant_id, level, group_id, username, email, name, password_hash, is_active, created_at, updated_at, deleted_at, group_rank, unit_id, avatar_file_id, position_id FROM public.users;
SELECT setval(pg_get_serial_sequence('mig_new.users', 'user_unique'), COALESCE((SELECT max(user_unique) FROM mig_new.users), 0) + 1, false);

-- Constraints, indexes, triggers, policies and comments, after the rows are in.
ALTER TABLE ONLY mig_new.app_versions
    ADD CONSTRAINT app_versions_app_version_unique_key UNIQUE (app_version_unique);
ALTER TABLE ONLY mig_new.app_versions
    ADD CONSTRAINT app_versions_pkey PRIMARY KEY (app_version_id);
ALTER TABLE ONLY mig_new.endpoints
    ADD CONSTRAINT endpoints_endpoint_unique_key UNIQUE (endpoint_unique);
ALTER TABLE ONLY mig_new.endpoints
    ADD CONSTRAINT endpoints_pkey PRIMARY KEY (endpoint_id);
ALTER TABLE ONLY mig_new.files
    ADD CONSTRAINT files_file_unique_key UNIQUE (file_unique);
ALTER TABLE ONLY mig_new.files
    ADD CONSTRAINT files_pkey PRIMARY KEY (file_id);
ALTER TABLE ONLY mig_new.files
    ADD CONSTRAINT files_tenant_file_uq UNIQUE (tenant_id, file_id);
ALTER TABLE ONLY mig_new.group_endpoints
    ADD CONSTRAINT group_endpoints_group_endpoint_unique_key UNIQUE (group_endpoint_unique);
ALTER TABLE ONLY mig_new.group_endpoints
    ADD CONSTRAINT group_endpoints_pkey PRIMARY KEY (group_endpoint_id);
ALTER TABLE ONLY mig_new.groups
    ADD CONSTRAINT groups_group_unique_key UNIQUE (group_unique);
ALTER TABLE ONLY mig_new.groups
    ADD CONSTRAINT groups_pkey PRIMARY KEY (group_id);
ALTER TABLE ONLY mig_new.groups
    ADD CONSTRAINT groups_tenant_group_uq UNIQUE (tenant_id, group_id);
ALTER TABLE ONLY mig_new.password_resets
    ADD CONSTRAINT password_resets_password_reset_unique_key UNIQUE (password_reset_unique);
ALTER TABLE ONLY mig_new.password_resets
    ADD CONSTRAINT password_resets_pkey PRIMARY KEY (password_reset_id);
ALTER TABLE ONLY mig_new.positions
    ADD CONSTRAINT positions_pkey PRIMARY KEY (position_id);
ALTER TABLE ONLY mig_new.positions
    ADD CONSTRAINT positions_position_unique_key UNIQUE (position_unique);
ALTER TABLE ONLY mig_new.positions
    ADD CONSTRAINT positions_tenant_position_uq UNIQUE (tenant_id, position_id);
ALTER TABLE ONLY mig_new.tenants
    ADD CONSTRAINT tenants_pkey PRIMARY KEY (tenant_id);
ALTER TABLE ONLY mig_new.tenants
    ADD CONSTRAINT tenants_tenant_unique_key UNIQUE (tenant_unique);
ALTER TABLE ONLY mig_new.units
    ADD CONSTRAINT units_pkey PRIMARY KEY (unit_id);
ALTER TABLE ONLY mig_new.units
    ADD CONSTRAINT units_tenant_unit_uq UNIQUE (tenant_id, unit_id);
ALTER TABLE ONLY mig_new.units
    ADD CONSTRAINT units_unit_unique_key UNIQUE (unit_unique);
ALTER TABLE ONLY mig_new.user_groups
    ADD CONSTRAINT user_groups_pkey PRIMARY KEY (user_group_id);
ALTER TABLE ONLY mig_new.user_groups
    ADD CONSTRAINT user_groups_user_group_unique_key UNIQUE (user_group_unique);
ALTER TABLE ONLY mig_new.user_tokens
    ADD CONSTRAINT user_tokens_pkey PRIMARY KEY (user_token_id);
ALTER TABLE ONLY mig_new.user_tokens
    ADD CONSTRAINT user_tokens_user_token_unique_key UNIQUE (user_token_unique);
ALTER TABLE ONLY mig_new.user_transfers
    ADD CONSTRAINT user_transfers_pkey PRIMARY KEY (user_transfer_id);
ALTER TABLE ONLY mig_new.user_transfers
    ADD CONSTRAINT user_transfers_user_transfer_unique_key UNIQUE (user_transfer_unique);
ALTER TABLE ONLY mig_new.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (user_id);
ALTER TABLE ONLY mig_new.users
    ADD CONSTRAINT users_tenant_user_uq UNIQUE (tenant_id, user_id);
ALTER TABLE ONLY mig_new.users
    ADD CONSTRAINT users_user_unique_key UNIQUE (user_unique);
CREATE UNIQUE INDEX app_versions_platform_version_uq ON mig_new.app_versions USING btree (platform, version) WHERE (deleted_at IS NULL);
CREATE UNIQUE INDEX endpoints_method_path_uq ON mig_new.endpoints USING btree (method, path) WHERE (deleted_at IS NULL);
CREATE INDEX files_tenant_created_idx ON mig_new.files USING btree (tenant_id, created_at DESC) WHERE (deleted_at IS NULL);
CREATE INDEX files_tenant_purpose_idx ON mig_new.files USING btree (tenant_id, purpose) WHERE (deleted_at IS NULL);
CREATE UNIQUE INDEX group_endpoints_uq ON mig_new.group_endpoints USING btree (tenant_id, group_id, endpoint_id) WHERE (deleted_at IS NULL);
CREATE UNIQUE INDEX groups_tenant_name_uq ON mig_new.groups USING btree (tenant_id, lower(name)) WHERE (deleted_at IS NULL);
CREATE UNIQUE INDEX password_resets_hash_uq ON mig_new.password_resets USING btree (token_hash);
CREATE INDEX password_resets_user_ix ON mig_new.password_resets USING btree (tenant_id, user_id);
CREATE UNIQUE INDEX positions_tenant_name_uq ON mig_new.positions USING btree (tenant_id, lower(name)) WHERE (deleted_at IS NULL);
CREATE UNIQUE INDEX tenants_code_uq ON mig_new.tenants USING btree (code) WHERE (deleted_at IS NULL);
CREATE UNIQUE INDEX units_tenant_code_uq ON mig_new.units USING btree (tenant_id, code) WHERE (deleted_at IS NULL);
CREATE INDEX user_groups_group_ix ON mig_new.user_groups USING btree (tenant_id, group_id);
CREATE UNIQUE INDEX user_groups_uq ON mig_new.user_groups USING btree (tenant_id, user_id, group_id) WHERE (deleted_at IS NULL);
CREATE UNIQUE INDEX user_tokens_hash_uq ON mig_new.user_tokens USING btree (token_hash);
CREATE INDEX user_tokens_user_ix ON mig_new.user_tokens USING btree (tenant_id, user_id);
CREATE INDEX user_transfers_user_ix ON mig_new.user_transfers USING btree (tenant_id, user_id, created_at DESC);
CREATE UNIQUE INDEX users_platform_email_uq ON mig_new.users USING btree (lower(email)) WHERE ((deleted_at IS NULL) AND (tenant_id IS NULL));
CREATE UNIQUE INDEX users_platform_username_uq ON mig_new.users USING btree (lower(username)) WHERE ((deleted_at IS NULL) AND (tenant_id IS NULL));
CREATE UNIQUE INDEX users_tenant_email_uq ON mig_new.users USING btree (tenant_id, lower(email)) WHERE ((deleted_at IS NULL) AND (tenant_id IS NOT NULL));
CREATE INDEX users_tenant_group_ix ON mig_new.users USING btree (tenant_id, group_id);
CREATE INDEX users_tenant_position_ix ON mig_new.users USING btree (tenant_id, position_id);
CREATE INDEX users_tenant_unit_ix ON mig_new.users USING btree (tenant_id, unit_id);
CREATE UNIQUE INDEX users_tenant_username_uq ON mig_new.users USING btree (tenant_id, lower(username)) WHERE ((deleted_at IS NULL) AND (tenant_id IS NOT NULL));
ALTER TABLE ONLY mig_new.files
    ADD CONSTRAINT files_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES mig_new.tenants(tenant_id);
ALTER TABLE ONLY mig_new.files
    ADD CONSTRAINT files_uploaded_by_fkey FOREIGN KEY (uploaded_by) REFERENCES mig_new.users(user_id);
ALTER TABLE ONLY mig_new.group_endpoints
    ADD CONSTRAINT group_endpoints_endpoint_id_fkey FOREIGN KEY (endpoint_id) REFERENCES mig_new.endpoints(endpoint_id);
ALTER TABLE ONLY mig_new.group_endpoints
    ADD CONSTRAINT group_endpoints_tenant_id_group_id_fkey FOREIGN KEY (tenant_id, group_id) REFERENCES mig_new.groups(tenant_id, group_id);
ALTER TABLE ONLY mig_new.groups
    ADD CONSTRAINT groups_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES mig_new.tenants(tenant_id);
ALTER TABLE ONLY mig_new.password_resets
    ADD CONSTRAINT password_resets_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES mig_new.tenants(tenant_id);
ALTER TABLE ONLY mig_new.password_resets
    ADD CONSTRAINT password_resets_user_id_fkey FOREIGN KEY (user_id) REFERENCES mig_new.users(user_id);
ALTER TABLE ONLY mig_new.positions
    ADD CONSTRAINT positions_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES mig_new.tenants(tenant_id);
ALTER TABLE ONLY mig_new.units
    ADD CONSTRAINT units_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES mig_new.tenants(tenant_id);
ALTER TABLE ONLY mig_new.user_groups
    ADD CONSTRAINT user_groups_group_same_tenant FOREIGN KEY (tenant_id, group_id) REFERENCES mig_new.groups(tenant_id, group_id);
ALTER TABLE ONLY mig_new.user_groups
    ADD CONSTRAINT user_groups_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES mig_new.tenants(tenant_id);
ALTER TABLE ONLY mig_new.user_groups
    ADD CONSTRAINT user_groups_user_same_tenant FOREIGN KEY (tenant_id, user_id) REFERENCES mig_new.users(tenant_id, user_id) ON DELETE CASCADE;
ALTER TABLE ONLY mig_new.user_tokens
    ADD CONSTRAINT user_tokens_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES mig_new.tenants(tenant_id);
ALTER TABLE ONLY mig_new.user_tokens
    ADD CONSTRAINT user_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES mig_new.users(user_id);
ALTER TABLE ONLY mig_new.user_transfers
    ADD CONSTRAINT user_transfers_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES mig_new.tenants(tenant_id);
ALTER TABLE ONLY mig_new.user_transfers
    ADD CONSTRAINT user_transfers_user_same_tenant FOREIGN KEY (tenant_id, user_id) REFERENCES mig_new.users(tenant_id, user_id) ON DELETE CASCADE;
ALTER TABLE ONLY mig_new.users
    ADD CONSTRAINT users_group_same_tenant FOREIGN KEY (tenant_id, group_id) REFERENCES mig_new.groups(tenant_id, group_id);
ALTER TABLE ONLY mig_new.users
    ADD CONSTRAINT users_position_same_tenant FOREIGN KEY (tenant_id, position_id) REFERENCES mig_new.positions(tenant_id, position_id);
ALTER TABLE ONLY mig_new.users
    ADD CONSTRAINT users_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES mig_new.tenants(tenant_id);
ALTER TABLE ONLY mig_new.users
    ADD CONSTRAINT users_unit_same_tenant FOREIGN KEY (tenant_id, unit_id) REFERENCES mig_new.units(tenant_id, unit_id);
CREATE TRIGGER app_versions_updated_at BEFORE UPDATE ON mig_new.app_versions FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER endpoints_updated_at BEFORE UPDATE ON mig_new.endpoints FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER files_updated_at BEFORE UPDATE ON mig_new.files FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER group_endpoints_updated_at BEFORE UPDATE ON mig_new.group_endpoints FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER groups_updated_at BEFORE UPDATE ON mig_new.groups FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER password_resets_updated_at BEFORE UPDATE ON mig_new.password_resets FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER positions_updated_at BEFORE UPDATE ON mig_new.positions FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER tenants_updated_at BEFORE UPDATE ON mig_new.tenants FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER units_updated_at BEFORE UPDATE ON mig_new.units FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER user_tokens_updated_at BEFORE UPDATE ON mig_new.user_tokens FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE TRIGGER users_updated_at BEFORE UPDATE ON mig_new.users FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();
CREATE POLICY tenant_isolation ON mig_new.files USING ((tenant_id = public.app_tenant())) WITH CHECK ((tenant_id = public.app_tenant()));
CREATE POLICY tenant_isolation ON mig_new.group_endpoints USING ((tenant_id = public.app_tenant())) WITH CHECK ((tenant_id = public.app_tenant()));
CREATE POLICY tenant_isolation ON mig_new.groups USING ((tenant_id = public.app_tenant())) WITH CHECK ((tenant_id = public.app_tenant()));
CREATE POLICY tenant_isolation ON mig_new.password_resets USING (((tenant_id = public.app_tenant()) OR (public.app_level() = 'platform'::text))) WITH CHECK (((tenant_id = public.app_tenant()) OR (public.app_level() = 'platform'::text)));
CREATE POLICY tenant_isolation ON mig_new.positions USING ((tenant_id = public.app_tenant())) WITH CHECK ((tenant_id = public.app_tenant()));
CREATE POLICY tenant_isolation ON mig_new.units USING ((tenant_id = public.app_tenant())) WITH CHECK ((tenant_id = public.app_tenant()));
CREATE POLICY tenant_isolation ON mig_new.user_groups USING ((tenant_id = public.app_tenant())) WITH CHECK ((tenant_id = public.app_tenant()));
CREATE POLICY tenant_isolation ON mig_new.user_tokens USING (((tenant_id = public.app_tenant()) OR (public.app_level() = 'platform'::text))) WITH CHECK (((tenant_id = public.app_tenant()) OR (public.app_level() = 'platform'::text)));
CREATE POLICY tenant_isolation ON mig_new.user_transfers USING ((tenant_id = public.app_tenant())) WITH CHECK ((tenant_id = public.app_tenant()));
CREATE POLICY tenant_isolation ON mig_new.users USING (((tenant_id = public.app_tenant()) OR (public.app_level() = 'platform'::text))) WITH CHECK (((tenant_id = public.app_tenant()) OR (public.app_level() = 'platform'::text)));
COMMENT ON COLUMN mig_new.endpoints.is_public IS 'any authenticated user of the right scope may call it, no group grant needed';
ALTER TABLE ONLY mig_new.files FORCE ROW LEVEL SECURITY;
ALTER TABLE ONLY mig_new.group_endpoints FORCE ROW LEVEL SECURITY;
ALTER TABLE ONLY mig_new.groups FORCE ROW LEVEL SECURITY;
ALTER TABLE ONLY mig_new.password_resets FORCE ROW LEVEL SECURITY;
ALTER TABLE ONLY mig_new.positions FORCE ROW LEVEL SECURITY;
ALTER TABLE ONLY mig_new.units FORCE ROW LEVEL SECURITY;
ALTER TABLE ONLY mig_new.user_groups FORCE ROW LEVEL SECURITY;
ALTER TABLE ONLY mig_new.user_tokens FORCE ROW LEVEL SECURITY;
ALTER TABLE ONLY mig_new.user_transfers FORCE ROW LEVEL SECURITY;
ALTER TABLE ONLY mig_new.users FORCE ROW LEVEL SECURITY;
ALTER TABLE mig_new.files ENABLE ROW LEVEL SECURITY;
ALTER TABLE mig_new.group_endpoints ENABLE ROW LEVEL SECURITY;
ALTER TABLE mig_new.groups ENABLE ROW LEVEL SECURITY;
ALTER TABLE mig_new.password_resets ENABLE ROW LEVEL SECURITY;
ALTER TABLE mig_new.positions ENABLE ROW LEVEL SECURITY;
ALTER TABLE mig_new.units ENABLE ROW LEVEL SECURITY;
ALTER TABLE mig_new.user_groups ENABLE ROW LEVEL SECURITY;
ALTER TABLE mig_new.user_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE mig_new.user_transfers ENABLE ROW LEVEL SECURITY;
ALTER TABLE mig_new.users ENABLE ROW LEVEL SECURITY;

-- Swap: the old tables go (with their foreign keys), the new ones take their place.
DROP TABLE public.app_versions CASCADE;
DROP TABLE public.endpoints CASCADE;
DROP TABLE public.files CASCADE;
DROP TABLE public.group_endpoints CASCADE;
DROP TABLE public.groups CASCADE;
DROP TABLE public.password_resets CASCADE;
DROP TABLE public.positions CASCADE;
DROP TABLE public.tenants CASCADE;
DROP TABLE public.units CASCADE;
DROP TABLE public.user_groups CASCADE;
DROP TABLE public.user_tokens CASCADE;
DROP TABLE public.user_transfers CASCADE;
DROP TABLE public.users CASCADE;
ALTER TABLE mig_new.app_versions SET SCHEMA public;
ALTER TABLE mig_new.endpoints SET SCHEMA public;
ALTER TABLE mig_new.files SET SCHEMA public;
ALTER TABLE mig_new.group_endpoints SET SCHEMA public;
ALTER TABLE mig_new.groups SET SCHEMA public;
ALTER TABLE mig_new.password_resets SET SCHEMA public;
ALTER TABLE mig_new.positions SET SCHEMA public;
ALTER TABLE mig_new.tenants SET SCHEMA public;
ALTER TABLE mig_new.units SET SCHEMA public;
ALTER TABLE mig_new.user_groups SET SCHEMA public;
ALTER TABLE mig_new.user_tokens SET SCHEMA public;
ALTER TABLE mig_new.user_transfers SET SCHEMA public;
ALTER TABLE mig_new.users SET SCHEMA public;
DROP SCHEMA mig_new;
