-- Three small additions around the user.
--
-- groups.default_rank: the rank a new user gets when added to the group (the form fills it in; the rank of a
-- user can still be set by hand). 0-1000 like users.group_rank.
-- users.avatar_file_id: the picture of the user, a file of the same tenant (see the file module). No foreign
-- key: the service checks that the file belongs to the tenant, and a deleted file only leaves the id behind,
-- which clients show as "no picture".
-- user_transfers: the history of the moves of a user between units and groups (who, when, from where to where).
-- The names are copied into the row, so the history stays readable after a unit or a group is renamed or deleted.

ALTER TABLE groups ADD COLUMN default_rank integer NOT NULL DEFAULT 0
    CONSTRAINT groups_default_rank_range CHECK (default_rank BETWEEN 0 AND 1000);

ALTER TABLE users ADD COLUMN avatar_file_id uuid;

CREATE TABLE user_transfers (
    transfer_id     uuid        PRIMARY KEY,
    tenant_id       uuid        NOT NULL REFERENCES tenants (tenant_id),
    user_id         uuid        NOT NULL,
    changed_by      uuid,
    from_unit_code  text,
    from_unit_name  text,
    to_unit_code    text,
    to_unit_name    text,
    from_group_name text,
    to_group_name   text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT user_transfers_user_same_tenant FOREIGN KEY (tenant_id, user_id)
        REFERENCES users (tenant_id, user_id) ON DELETE CASCADE
);
CREATE INDEX user_transfers_user_ix ON user_transfers (tenant_id, user_id, created_at DESC);

ALTER TABLE user_transfers ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_transfers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON user_transfers
    USING (tenant_id = app_tenant())
    WITH CHECK (tenant_id = app_tenant());
