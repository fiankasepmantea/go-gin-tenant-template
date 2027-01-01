-- password_changes_resets is named password_history: the history of password and contact changes (kind: change,
-- reset, admin, email, phone).
ALTER TABLE password_changes_resets RENAME TO password_history;
ALTER TABLE password_history RENAME COLUMN password_change_reset_id TO password_history_id;
ALTER TABLE password_history RENAME COLUMN password_change_reset_unique TO password_history_unique;
ALTER TABLE password_history RENAME CONSTRAINT password_changes_resets_pkey TO password_history_pkey;
ALTER TABLE password_history RENAME CONSTRAINT password_changes_resets_unique_key TO password_history_unique_key;
ALTER TABLE password_history RENAME CONSTRAINT password_changes_resets_tenant_id_fkey TO password_history_tenant_id_fkey;
ALTER TABLE password_history RENAME CONSTRAINT password_changes_resets_user_same_tenant TO password_history_user_same_tenant;
ALTER TABLE password_history RENAME CONSTRAINT password_changes_resets_kind_valid TO password_history_kind_valid;
ALTER INDEX password_changes_resets_user_ix RENAME TO password_history_user_ix;
ALTER TRIGGER password_changes_resets_updated_at ON password_history RENAME TO password_history_updated_at;
