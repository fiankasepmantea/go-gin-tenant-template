-- Units: the organisation tree of a tenant (for example Mabes > Polda > Polres > Polsek). The tree is carried by the
-- code: the code of a child starts with the code of its parent (1 > 123 > 12345 > 1234567), so "this unit and
-- everything below it" is "codes that start with this code". Codes are digits only and never change.
CREATE TABLE units (
    unit_id     uuid        PRIMARY KEY,
    unit_unique bigint      GENERATED ALWAYS AS IDENTITY UNIQUE,
    tenant_id   uuid        NOT NULL REFERENCES tenants (tenant_id),
    code        text        NOT NULL,
    name        text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz,
    CONSTRAINT units_code_valid CHECK (code ~ '^[0-9]{1,30}$'),
    -- used by the composite FK of users, so a user cannot point at a unit of another tenant
    CONSTRAINT units_tenant_unit_uq UNIQUE (tenant_id, unit_id)
);
CREATE UNIQUE INDEX units_tenant_code_uq ON units (tenant_id, code) WHERE deleted_at IS NULL;

CREATE TRIGGER units_updated_at BEFORE UPDATE ON units
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE units ENABLE ROW LEVEL SECURITY;
ALTER TABLE units FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON units
    USING (tenant_id = app_tenant())
    WITH CHECK (tenant_id = app_tenant());

-- The unit of a user (NULL: none). The FK is skipped while unit_id is NULL.
ALTER TABLE users
    ADD COLUMN unit_id uuid,
    ADD CONSTRAINT users_unit_same_tenant FOREIGN KEY (tenant_id, unit_id)
        REFERENCES units (tenant_id, unit_id);
CREATE INDEX users_tenant_unit_ix ON users (tenant_id, unit_id);

-- A group can now also show its members "their unit and the units below".
ALTER TABLE groups
    DROP CONSTRAINT groups_user_visibility_valid,
    ADD CONSTRAINT groups_user_visibility_valid CHECK (user_visibility IN ('tenant', 'group', 'unit'));
