-- The column order stays as it is (it is only a convention for reading the tables); the columns this migration added
-- are removed.
ALTER TABLE user_transfers
    DROP CONSTRAINT IF EXISTS user_transfers_kind_valid,
    DROP COLUMN IF EXISTS to_rank,
    DROP COLUMN IF EXISTS from_rank,
    DROP COLUMN IF EXISTS to_position_name,
    DROP COLUMN IF EXISTS from_position_name,
    DROP COLUMN IF EXISTS kind;
ALTER TABLE positions DROP COLUMN IF EXISTS unique_per_unit;
