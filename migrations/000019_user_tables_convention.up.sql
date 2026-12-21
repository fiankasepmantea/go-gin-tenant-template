-- user_groups (000017) and user_transfers (000018) follow the convention of every other table: <table>_id is the
-- primary key, <table>_unique is a number that only grows (for people and reports that need a short reference),
-- and created_at, updated_at, deleted_at are there. The history is kept, so rows are marked deleted, not removed.

-- user_groups
ALTER TABLE user_groups
    ADD COLUMN user_group_unique bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN deleted_at timestamptz;
-- A user can get a group again after it was taken away, so only the rows that are not deleted must be unique.
ALTER TABLE user_groups DROP CONSTRAINT user_groups_uq;
CREATE UNIQUE INDEX user_groups_uq ON user_groups (tenant_id, user_id, group_id) WHERE deleted_at IS NULL;

-- user_transfers
ALTER TABLE user_transfers RENAME COLUMN transfer_id TO user_transfer_id;
ALTER TABLE user_transfers
    ADD COLUMN user_transfer_unique bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN deleted_at timestamptz;
