-- One history table for everything that changes the sign-in data of a user, renamed from password_changes.
-- kind: change = the user changed the password while signed in; reset = forgot password (e-mailed link or one-time
-- code); admin = set by an administrator; email / phone = the user changed the e-mail address / WhatsApp number.
-- changed_by is the user who did it (the user themselves for change, reset, email and phone; the administrator for
-- admin). password_resets is not this history: it only holds the one-time links that are waiting to be used.
ALTER TABLE password_changes RENAME TO password_changes_resets;
ALTER TABLE password_changes_resets RENAME COLUMN password_change_id TO password_change_reset_id;
ALTER TABLE password_changes_resets RENAME COLUMN password_change_unique TO password_change_reset_unique;
ALTER TABLE password_changes_resets RENAME CONSTRAINT password_changes_pkey TO password_changes_resets_pkey;
ALTER TABLE password_changes_resets RENAME CONSTRAINT password_changes_password_change_unique_key TO password_changes_resets_unique_key;
ALTER TABLE password_changes_resets RENAME CONSTRAINT password_changes_tenant_id_fkey TO password_changes_resets_tenant_id_fkey;
ALTER TABLE password_changes_resets RENAME CONSTRAINT password_changes_user_same_tenant TO password_changes_resets_user_same_tenant;
ALTER TABLE password_changes_resets DROP CONSTRAINT password_changes_kind_valid;
ALTER TABLE password_changes_resets ADD CONSTRAINT password_changes_resets_kind_valid CHECK (kind IN ('change', 'reset', 'admin', 'email', 'phone'));
ALTER INDEX password_changes_user_ix RENAME TO password_changes_resets_user_ix;
ALTER TRIGGER password_changes_updated_at ON password_changes_resets RENAME TO password_changes_resets_updated_at;
ALTER SEQUENCE IF EXISTS password_changes_password_change_unique_seq RENAME TO password_changes_resets_unique_seq;

-- A reset through the e-mailed link or a code was recorded without changed_by: it was the user who did it.
UPDATE password_changes_resets SET changed_by = user_id WHERE kind IN ('reset', 'change') AND changed_by IS NULL;
