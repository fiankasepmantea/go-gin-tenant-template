-- History of password changes, apart from password_resets (which holds only the "forgot password" requests).
-- kind: change = the user changed it while signed in; reset = set with the e-mailed link of a forgot-password
-- request; admin = set by an administrator.
CREATE TABLE password_changes (
    password_change_id     uuid        NOT NULL,
    password_change_unique bigint      GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id              uuid,
    user_id                uuid        NOT NULL,
    changed_by             uuid,
    kind                   text        NOT NULL,
    ip_address             text        NOT NULL DEFAULT '',
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    deleted_at             timestamptz,
    CONSTRAINT password_changes_pkey PRIMARY KEY (password_change_id),
    CONSTRAINT password_changes_password_change_unique_key UNIQUE (password_change_unique),
    CONSTRAINT password_changes_kind_valid CHECK (kind IN ('change', 'reset', 'admin')),
    CONSTRAINT password_changes_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(tenant_id),
    CONSTRAINT password_changes_user_same_tenant FOREIGN KEY (tenant_id, user_id) REFERENCES users(tenant_id, user_id) ON DELETE CASCADE
);
CREATE INDEX password_changes_user_ix ON password_changes (tenant_id, user_id, created_at DESC);
CREATE TRIGGER password_changes_updated_at BEFORE UPDATE ON password_changes FOR EACH ROW EXECUTE FUNCTION set_updated_at();
ALTER TABLE password_changes ENABLE ROW LEVEL SECURITY;
ALTER TABLE password_changes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON password_changes
    USING (tenant_id = app_tenant() OR app_level() = 'platform')
    WITH CHECK (tenant_id = app_tenant() OR app_level() = 'platform');
