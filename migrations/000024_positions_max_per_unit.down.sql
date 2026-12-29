ALTER TABLE positions DROP CONSTRAINT IF EXISTS positions_max_per_unit_valid;
ALTER TABLE positions ALTER COLUMN max_per_unit DROP DEFAULT;
ALTER TABLE positions ALTER COLUMN max_per_unit TYPE boolean USING (max_per_unit > 0);
ALTER TABLE positions RENAME COLUMN max_per_unit TO unique_per_unit;
ALTER TABLE positions ALTER COLUMN unique_per_unit SET DEFAULT false;
