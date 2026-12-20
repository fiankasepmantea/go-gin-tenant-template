ALTER TABLE user_transfers
    DROP COLUMN IF EXISTS deleted_at,
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS user_transfer_unique;
ALTER TABLE user_transfers RENAME COLUMN user_transfer_id TO transfer_id;

DROP INDEX IF EXISTS user_groups_uq;
-- Rows that were marked deleted would break the old constraint: remove them first.
DELETE FROM user_groups WHERE deleted_at IS NOT NULL;
ALTER TABLE user_groups ADD CONSTRAINT user_groups_uq UNIQUE (tenant_id, user_id, group_id);
ALTER TABLE user_groups
    DROP COLUMN IF EXISTS deleted_at,
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS user_group_unique;
