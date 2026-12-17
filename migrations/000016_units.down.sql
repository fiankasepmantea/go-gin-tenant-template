-- Groups that show their unit tree go back to showing their own group.
UPDATE groups SET user_visibility = 'group' WHERE user_visibility = 'unit';
ALTER TABLE groups
    DROP CONSTRAINT groups_user_visibility_valid,
    ADD CONSTRAINT groups_user_visibility_valid CHECK (user_visibility IN ('tenant', 'group'));

ALTER TABLE users
    DROP CONSTRAINT users_unit_same_tenant,
    DROP COLUMN unit_id;

DROP TABLE units;
