-- Which users a member of the group sees in the user list.
--   tenant: every user of the tenant (the behaviour before this migration, so existing groups keep it)
--   group:  only the users of the same group
-- Users of another tenant are never visible, whatever the value: RLS and the tenant filter come first.
ALTER TABLE groups
    ADD COLUMN user_visibility text NOT NULL DEFAULT 'tenant',
    ADD CONSTRAINT groups_user_visibility_valid CHECK (user_visibility IN ('tenant', 'group'));
