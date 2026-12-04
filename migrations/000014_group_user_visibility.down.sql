ALTER TABLE groups
    DROP CONSTRAINT groups_user_visibility_valid,
    DROP COLUMN user_visibility;
