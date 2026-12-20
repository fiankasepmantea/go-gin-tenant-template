DROP TABLE IF EXISTS user_transfers;
ALTER TABLE users DROP COLUMN IF EXISTS avatar_file_id;
ALTER TABLE groups DROP COLUMN IF EXISTS default_rank;
