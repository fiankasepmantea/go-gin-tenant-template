-- WhatsApp number of a user (E.164 digits with a leading +, empty = none) and the one-time codes (OTP) that prove
-- control of an e-mail address or number: forgot password, change password, change e-mail or number.
ALTER TABLE users ADD COLUMN phone text NOT NULL DEFAULT '';
ALTER TABLE users ADD CONSTRAINT users_phone_format CHECK (phone = '' OR phone ~ '^\+[1-9][0-9]{7,14}$');
CREATE UNIQUE INDEX users_tenant_phone_uq ON users (tenant_id, phone) WHERE deleted_at IS NULL AND tenant_id IS NOT NULL AND phone <> '';
CREATE UNIQUE INDEX users_platform_phone_uq ON users (phone) WHERE deleted_at IS NULL AND tenant_id IS NULL AND phone <> '';
COMMENT ON COLUMN users.phone IS 'WhatsApp number in E.164 form (+628...), empty when none';

CREATE TABLE otp_codes (
    otp_code_id     uuid        NOT NULL,
    otp_code_unique bigint      GENERATED ALWAYS AS IDENTITY NOT NULL,
    tenant_id       uuid,
    user_id         uuid        NOT NULL,
    purpose         text        NOT NULL,
    channel         text        NOT NULL,
    destination     text        NOT NULL,
    code_hash       bytea       NOT NULL,
    attempts        integer     NOT NULL DEFAULT 0,
    ip_address      text        NOT NULL DEFAULT '',
    expires_at      timestamptz NOT NULL,
    used_at         timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz,
    CONSTRAINT otp_codes_pkey PRIMARY KEY (otp_code_id),
    CONSTRAINT otp_codes_otp_code_unique_key UNIQUE (otp_code_unique),
    CONSTRAINT otp_codes_purpose_valid CHECK (purpose IN ('forgot_password', 'change_password', 'change_contact')),
    CONSTRAINT otp_codes_channel_valid CHECK (channel IN ('email', 'whatsapp')),
    CONSTRAINT otp_codes_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(tenant_id),
    CONSTRAINT otp_codes_user_same_tenant FOREIGN KEY (tenant_id, user_id) REFERENCES users(tenant_id, user_id) ON DELETE CASCADE
);
CREATE INDEX otp_codes_user_ix ON otp_codes (tenant_id, user_id, purpose, created_at DESC);
CREATE TRIGGER otp_codes_updated_at BEFORE UPDATE ON otp_codes FOR EACH ROW EXECUTE FUNCTION set_updated_at();
ALTER TABLE otp_codes ENABLE ROW LEVEL SECURITY;
ALTER TABLE otp_codes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON otp_codes
    USING (tenant_id = app_tenant() OR app_level() = 'platform')
    WITH CHECK (tenant_id = app_tenant() OR app_level() = 'platform');
