-- Positions (jabatan): the master list of the jobs of a tenant, each with a level. The level of a user comes from
-- the position (users.group_rank keeps the value in use, so the visibility rules read one column). A higher level
-- is more senior. Companies and agencies use the same table: Direktur, Manajer, Staf; or Kapolres, Wakapolres, Kasat.
CREATE TABLE positions (
    position_id     uuid        PRIMARY KEY,
    position_unique bigint      GENERATED ALWAYS AS IDENTITY UNIQUE,
    tenant_id       uuid        NOT NULL REFERENCES tenants (tenant_id),
    name            text        NOT NULL,
    level           integer     NOT NULL,
    description     text        NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz,
    CONSTRAINT positions_level_valid CHECK (level BETWEEN 0 AND 1000),
    -- used by the composite FK of users, so a user cannot point at a position of another tenant
    CONSTRAINT positions_tenant_position_uq UNIQUE (tenant_id, position_id)
);
CREATE UNIQUE INDEX positions_tenant_name_uq ON positions (tenant_id, lower(name)) WHERE deleted_at IS NULL;

CREATE TRIGGER positions_updated_at BEFORE UPDATE ON positions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE positions ENABLE ROW LEVEL SECURITY;
ALTER TABLE positions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON positions
    USING (tenant_id = app_tenant())
    WITH CHECK (tenant_id = app_tenant());

-- The position of a user (NULL: none). The FK is skipped while position_id is NULL.
ALTER TABLE users
    ADD COLUMN position_id uuid,
    ADD CONSTRAINT users_position_same_tenant FOREIGN KEY (tenant_id, position_id)
        REFERENCES positions (tenant_id, position_id);
CREATE INDEX users_tenant_position_ix ON users (tenant_id, position_id);
