-- The rank of a user inside the group, for groups whose user_visibility is 'group'. A user sees the users of the
-- own group whose rank is lower or equal (a manager sees the staff, the staff does not see the manager). Equal
-- ranks see each other. Everyone starts at 0, so nothing changes until ranks are set.
ALTER TABLE users
    ADD COLUMN group_rank integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT users_group_rank_valid CHECK (group_rank BETWEEN 0 AND 1000);
