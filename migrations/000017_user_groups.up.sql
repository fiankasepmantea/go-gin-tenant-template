-- Extra groups of a user (a person with two roles). users.group_id stays the primary group: it decides the
-- list of users the person sees in a group of visibility "group", and the level (group_rank). The extra groups
-- add their permissions; the widest visibility of all groups wins.

-- Needed for the composite foreign key below, which keeps a row inside one tenant.
ALTER TABLE users ADD CONSTRAINT users_tenant_user_uq UNIQUE (tenant_id, user_id);

CREATE TABLE user_groups (
    user_group_id uuid        PRIMARY KEY,
    tenant_id     uuid        NOT NULL REFERENCES tenants (tenant_id),
    user_id       uuid        NOT NULL,
    group_id      uuid        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT user_groups_uq UNIQUE (tenant_id, user_id, group_id),
    CONSTRAINT user_groups_user_same_tenant FOREIGN KEY (tenant_id, user_id)
        REFERENCES users (tenant_id, user_id) ON DELETE CASCADE,
    CONSTRAINT user_groups_group_same_tenant FOREIGN KEY (tenant_id, group_id)
        REFERENCES groups (tenant_id, group_id)
);
CREATE INDEX user_groups_group_ix ON user_groups (tenant_id, group_id);

ALTER TABLE user_groups ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_groups FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON user_groups
    USING (tenant_id = app_tenant())
    WITH CHECK (tenant_id = app_tenant());
