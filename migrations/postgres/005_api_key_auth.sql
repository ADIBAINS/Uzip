-- Authenticate one active key by its full digest before the tenant is known.
-- The setting is transaction-local, and the ordinary tenant policies still
-- govern key management.
DROP POLICY IF EXISTS api_keys_auth_select ON api_keys;
CREATE POLICY api_keys_auth_select ON api_keys FOR SELECT TO uzip_app
    USING (
        revoked_at IS NULL
        AND key_hash = decode(nullif(current_setting('app.api_key_hash', true), ''), 'hex')
    );

DROP POLICY IF EXISTS api_keys_auth_update ON api_keys;
CREATE POLICY api_keys_auth_update ON api_keys FOR UPDATE TO uzip_app
    USING (
        revoked_at IS NULL
        AND key_hash = decode(nullif(current_setting('app.api_key_hash', true), ''), 'hex')
    )
    WITH CHECK (
        revoked_at IS NULL
        AND key_hash = decode(nullif(current_setting('app.api_key_hash', true), ''), 'hex')
    );
