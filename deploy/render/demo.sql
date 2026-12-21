-- Executed once, inside the Render migration transaction. Never reset another
-- workspace or a demo whose links changed since the replacement was requested.
SET LOCAL TIME ZONE 'UTC';
SET LOCAL app.tenant_id = '00000000-0000-0000-0000-000000000001';
INSERT INTO tenants (id,name,slug)
VALUES (current_setting('app.tenant_id')::uuid,'Demo Organization','demo')
ON CONFLICT (id) DO NOTHING;

LOCK TABLE links, demo_clicks IN SHARE ROW EXCLUSIVE MODE;
DO $$
DECLARE
    workspace uuid := current_setting('app.tenant_id')::uuid;
    old_ids text;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM tenants WHERE id = workspace AND slug = 'demo') THEN
        RAISE EXCEPTION 'Expected the demo workspace';
    END IF;
    SELECT string_agg(id::text, ',' ORDER BY id) INTO old_ids FROM links WHERE tenant_id = workspace;
    IF old_ids IS NOT NULL THEN
        -- Fingerprint of the five superseded link IDs. Other populated
        -- installations must never be overwritten by this Blueprint.
        IF encode(sha256(convert_to(old_ids, 'UTF8')), 'hex') <>
           '8dda4ed0ba989168761ad7fb253ecee13c4dbc954c5c2759ad83eab78ad4f6be' THEN
            RAISE EXCEPTION 'Demo links changed. Refusing to replace this workspace.';
        END IF;
        CREATE TABLE render_demo_before_devops AS
            SELECT 'links' AS source, to_jsonb(l) AS row_data FROM links l WHERE tenant_id = workspace
            UNION ALL SELECT 'demo_clicks', to_jsonb(c) FROM demo_clicks c WHERE tenant_id = workspace
            UNION ALL SELECT 'audit_log', to_jsonb(a) FROM audit_log a WHERE tenant_id = workspace
            UNION ALL SELECT 'link_notification_targets', to_jsonb(t) FROM link_notification_targets t WHERE tenant_id = workspace
            UNION ALL SELECT 'link_notifications', to_jsonb(n) FROM link_notifications n WHERE tenant_id = workspace
            UNION ALL SELECT 'notification_clicks', to_jsonb(e) FROM notification_clicks e WHERE tenant_id = workspace;
        REVOKE ALL ON render_demo_before_devops FROM PUBLIC, uzip_app;
        DELETE FROM link_notifications WHERE tenant_id = workspace;
        DELETE FROM audit_log WHERE tenant_id = workspace;
        DELETE FROM links WHERE tenant_id = workspace;
    END IF;
END $$;
CREATE TEMP TABLE render_import_clicks (LIKE demo_clicks) ON COMMIT DROP;
