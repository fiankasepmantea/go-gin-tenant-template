-- positions.unique_per_unit (yes or no) becomes positions.max_per_unit: the most holders of the position in one
-- unit, 0 for no limit (1 for the head of a unit, 2 for "at most two deputies"). The column is changed in place, so it
-- keeps its place in the table.
ALTER TABLE positions ALTER COLUMN unique_per_unit DROP DEFAULT;
ALTER TABLE positions ALTER COLUMN unique_per_unit TYPE integer USING (CASE WHEN unique_per_unit THEN 1 ELSE 0 END);
ALTER TABLE positions RENAME COLUMN unique_per_unit TO max_per_unit;
ALTER TABLE positions ALTER COLUMN max_per_unit SET DEFAULT 0;
ALTER TABLE positions ADD CONSTRAINT positions_max_per_unit_valid CHECK (max_per_unit BETWEEN 0 AND 1000);
