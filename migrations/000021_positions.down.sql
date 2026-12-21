ALTER TABLE users
    DROP CONSTRAINT users_position_same_tenant,
    DROP COLUMN position_id;

DROP TABLE positions;
