package store

import (
	"context"
	"errors"

	"github.com/adilbains/uzip/internal/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrConflict = errors.New("link has changed or is archived")

// Log in the same transaction as the mutation. Only store a safe resource
// label (alias or key prefix), never a destination, secret or hash.
func audit(ctx context.Context, tx pgx.Tx, p model.Principal, action, resource, id, label string) error {
	actor := p.UserID
	if p.APIKeyID != "" {
		actor = p.APIKeyID
	}
	if uuid.Validate(actor) != nil {
		actor = ""
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit_log(tenant_id,actor_id,action,resource_type,resource_id,metadata)
		VALUES($1,nullif($2,'')::uuid,$3,$4,$5,jsonb_build_object('label',$6::text))`,
		p.TenantID, actor, action, resource, id, label)
	return err
}

func (p *Postgres) ListActivity(ctx context.Context, tenantID string, limit int) ([]model.AuditEntry, error) {
	tx, err := p.tenantTx(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,actor_id,action,resource_type,coalesce(resource_id,''),coalesce(metadata->>'label',''),created_at
		FROM audit_log WHERE tenant_id=$1 ORDER BY created_at DESC,id DESC LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[model.AuditEntry])
}

func (p *Postgres) LinkStats(ctx context.Context, tenantID string) (model.LinkStats, error) {
	var stats model.LinkStats
	tx, err := p.tenantTx(ctx, tenantID)
	if err != nil {
		return stats, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE archived_at IS NULL AND (expires_at IS NULL OR expires_at > now())),
		count(*) FILTER (WHERE archived_at IS NOT NULL),
		count(*) FILTER (WHERE archived_at IS NULL AND expires_at <= now())
		FROM links WHERE tenant_id=$1`, tenantID).Scan(&stats.Active, &stats.Archived, &stats.Expired)
	return stats, err
}

func (p *Postgres) UpdateLink(ctx context.Context, principal model.Principal, id string, input model.UpdateLink) (model.Link, error) {
	tx, err := p.tenantTx(ctx, principal.TenantID)
	if err != nil {
		return model.Link{}, err
	}
	defer tx.Rollback(ctx)
	current, err := scanLink(tx.QueryRow(ctx, `SELECT id,tenant_id,alias,destination,redirect_type,expires_at,archived_at,created_at,updated_at
		FROM links WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, principal.TenantID, id))
	if err != nil {
		return model.Link{}, err
	}
	if current.ArchivedAt != nil || !current.UpdatedAt.Equal(input.UpdatedAt) {
		return model.Link{}, ErrConflict
	}
	link, err := scanLink(tx.QueryRow(ctx, `UPDATE links SET destination=$3,redirect_type=$4,expires_at=$5,
		updated_at=greatest(clock_timestamp(),updated_at+interval '1 microsecond')
		WHERE tenant_id=$1 AND id=$2
		RETURNING id,tenant_id,alias,destination,redirect_type,expires_at,archived_at,created_at,updated_at`,
		principal.TenantID, id, input.Destination, input.Redirect, input.ExpiresAt))
	if err != nil {
		return model.Link{}, err
	}
	// Supersede the old reminder only when the expiry itself changed.
	tag, err := tx.Exec(ctx, `UPDATE link_notification_targets SET expires_at=$3,expiry_notified=false
		WHERE tenant_id=$1 AND link_id=$2 AND expires_at IS DISTINCT FROM $3`, principal.TenantID, id, input.ExpiresAt)
	if err != nil {
		return model.Link{}, err
	}
	if tag.RowsAffected() > 0 {
		if _, err = tx.Exec(ctx, `DELETE FROM link_notifications WHERE tenant_id=$1 AND link_id=$2 AND kind='expiring'`, principal.TenantID, id); err != nil {
			return model.Link{}, err
		}
	}
	if err = audit(ctx, tx, principal, "updated", "link", id, link.Alias); err != nil {
		return model.Link{}, err
	}
	return link, tx.Commit(ctx)
}
