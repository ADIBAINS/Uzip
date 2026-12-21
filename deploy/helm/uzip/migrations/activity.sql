CREATE INDEX IF NOT EXISTS audit_log_tenant_time_idx ON audit_log (tenant_id, created_at DESC, id DESC);
-- Application services append to the audit log and can read their tenant's records.
REVOKE UPDATE, DELETE, TRUNCATE ON audit_log FROM uzip_app;
