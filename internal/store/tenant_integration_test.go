//go:build integration

package store

import (
	"context"
	"crypto/sha256"
	"os"
	"testing"

	"github.com/adilbains/uzip/internal/model"
	"github.com/google/uuid"
)

func TestTenantRowLevelSecurity(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	db, err := OpenPostgres(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	tenantA, tenantB := uuid.NewString(), uuid.NewString()
	adminURL := os.Getenv("TEST_DATABASE_ADMIN_URL")
	admin, err := OpenPostgres(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := admin.Pool.Exec(ctx, `INSERT INTO tenants(id,name,slug) VALUES ($1::uuid,'A',$1::text),($2::uuid,'B',$2::text)`, tenantA, tenantB); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Pool.Exec(ctx, `DELETE FROM tenants WHERE id IN ($1,$2)`, tenantA, tenantB) })

	link, err := db.CreateLink(ctx, model.Principal{TenantID: tenantA}, model.CreateLink{Alias: "rls-" + tenantA[:8], Destination: "https://example.com", Redirect: 302})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetLink(ctx, tenantB, link.ID); err != ErrNotFound {
		t.Fatalf("tenant B accessed tenant A link: %v", err)
	}
	if _, err := db.ArchiveLink(ctx, model.Principal{TenantID: tenantB}, link.ID); err != ErrNotFound {
		t.Fatalf("tenant B mutated tenant A link: %v", err)
	}

	digest := sha256.Sum256([]byte(uuid.NewString()))
	key, err := db.CreateAPIKey(ctx, model.Principal{TenantID: tenantA}, "integration", "uz_live_test", digest[:])
	if err != nil {
		t.Fatal(err)
	}
	principal, err := db.AuthenticateAPIKey(ctx, digest[:])
	if err != nil || principal.TenantID != tenantA || principal.APIKeyID != key.ID || principal.UserID != "" {
		t.Fatalf("key authentication = %+v, %v", principal, err)
	}
	keys, err := db.ListAPIKeys(ctx, tenantA)
	if err != nil || len(keys) != 1 || keys[0].LastUsedAt == nil {
		t.Fatalf("key use was not recorded: %+v, %v", keys, err)
	}
	keys, err = db.ListAPIKeys(ctx, tenantB)
	if err != nil || len(keys) != 0 {
		t.Fatalf("tenant B accessed tenant A's key: %+v, %v", keys, err)
	}
	if err := db.RevokeAPIKey(ctx, model.Principal{TenantID: tenantA}, key.ID); err != nil {
		t.Fatal(err)
	}
	if principal, err := db.AuthenticateAPIKey(ctx, digest[:]); err != nil || principal != (model.Principal{}) {
		t.Fatalf("revoked key authentication = %+v, %v", principal, err)
	}

	for _, query := range []string{"RLS-", "EXAMPLE.COM"} {
		matches, err := db.ListLinks(ctx, tenantA, query, 20, 0)
		if err != nil || len(matches) != 1 || matches[0].ID != link.ID {
			t.Fatalf("tenant A search %q = %v, %v", query, matches, err)
		}
		matches, err = db.ListLinks(ctx, tenantB, query, 20, 0)
		if err != nil || len(matches) != 0 {
			t.Fatalf("tenant B search %q = %v, %v", query, matches, err)
		}
	}
	if matches, err := db.ListLinks(ctx, tenantA, "%", 20, 0); err != nil || len(matches) != 0 {
		t.Fatalf("literal percent search = %v, %v", matches, err)
	}
	archived, err := db.ArchiveLink(ctx, model.Principal{TenantID: tenantA}, link.ID)
	if err != nil || archived.ArchivedAt == nil {
		t.Fatalf("archive = %v, %v", archived, err)
	}
	again, err := db.ArchiveLink(ctx, model.Principal{TenantID: tenantA}, link.ID)
	if err != nil || again.ArchivedAt == nil || !again.ArchivedAt.Equal(*archived.ArchivedAt) {
		t.Fatalf("repeated archive = %v, %v", again, err)
	}
}

func TestLinkEditVersionAndActivity(t *testing.T) {
	ctx := context.Background()
	db, err := OpenPostgres(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	admin, err := OpenPostgres(ctx, os.Getenv("TEST_DATABASE_ADMIN_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	p := model.Principal{TenantID: uuid.NewString(), UserID: uuid.NewString()}
	other := model.Principal{TenantID: uuid.NewString()}
	if _, err = admin.Pool.Exec(ctx, `INSERT INTO tenants(id,name,slug) VALUES($1,'A',$2)`, p.TenantID, p.TenantID); err != nil {
		t.Fatal(err)
	}
	defer admin.Pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, p.TenantID)
	link, err := db.CreateLink(ctx, p, model.CreateLink{Alias: "edit-" + p.TenantID, Destination: "https://example.com", Redirect: 302})
	if err != nil {
		t.Fatal(err)
	}
	input := model.UpdateLink{Destination: "https://example.org/new", Redirect: 301, UpdatedAt: link.UpdatedAt}
	if _, err = db.UpdateLink(ctx, other, link.ID, input); err != ErrNotFound {
		t.Fatalf("cross-tenant edit: %v", err)
	}
	edited, err := db.UpdateLink(ctx, p, link.ID, input)
	if err != nil || edited.Destination != input.Destination || edited.Redirect != 301 || edited.Alias != link.Alias {
		t.Fatalf("update: %+v %v", edited, err)
	}
	if _, err = db.UpdateLink(ctx, p, link.ID, input); err != ErrConflict {
		t.Fatalf("stale edit: %v", err)
	}
	for range 2 {
		if _, err = db.ArchiveLink(ctx, p, link.ID); err != nil {
			t.Fatal(err)
		}
	}
	input.UpdatedAt = edited.UpdatedAt
	if _, err = db.UpdateLink(ctx, p, link.ID, input); err != ErrConflict {
		t.Fatalf("archived edit: %v", err)
	}
	stats, err := db.LinkStats(ctx, p.TenantID)
	if err != nil || stats.Archived != 1 || stats.Active != 0 {
		t.Fatalf("totals: %+v %v", stats, err)
	}
	log, err := db.ListActivity(ctx, p.TenantID, 20)
	if err != nil || len(log) != 3 || log[0].Action != "archived" || log[1].Action != "updated" || log[2].Action != "created" || log[0].ActorID == nil || *log[0].ActorID != p.UserID {
		t.Fatalf("activity: %+v %v", log, err)
	}
	if log, err = db.ListActivity(ctx, other.TenantID, 20); err != nil || len(log) != 0 {
		t.Fatalf("cross-tenant activity: %+v %v", log, err)
	}
}
