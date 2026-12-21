package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/adilbains/uzip/internal/auth"
	"github.com/adilbains/uzip/internal/httpx"
	"github.com/adilbains/uzip/internal/model"
	"github.com/adilbains/uzip/internal/store"
	"github.com/google/uuid"
)

func validID(w http.ResponseWriter, r *http.Request) bool {
	if uuid.Validate(r.PathValue("id")) != nil {
		httpx.Error(w, 422, "invalid_id", "a valid UUID is required")
		return false
	}
	return true
}

func (a *api) linkStats(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.Principal(r.Context())
	stats, err := a.db.LinkStats(r.Context(), p.TenantID)
	if err != nil {
		httpx.Error(w, 500, "query_failed", "could not load link totals")
		return
	}
	httpx.JSON(w, 200, map[string]any{"data": stats})
}

func (a *api) activity(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.Principal(r.Context())
	entries, err := a.db.ListActivity(r.Context(), p.TenantID, clampInt(r.URL.Query().Get("limit"), 50, 1, 100))
	if err != nil {
		httpx.Error(w, 500, "query_failed", "could not load activity")
		return
	}
	httpx.JSON(w, 200, map[string]any{"data": entries})
}

func (a *api) updateLink(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.Principal(r.Context())
	var input model.UpdateLink
	if !validID(w, r) || !httpx.Decode(w, r, &input) {
		return
	}
	if err := validateDestination(input.Destination); err != nil {
		httpx.Error(w, 422, "invalid_destination", err.Error())
		return
	}
	if input.UpdatedAt.IsZero() || (input.Redirect != 301 && input.Redirect != 302) {
		httpx.Error(w, 422, "invalid_link", "supply the last updated_at value and a 301 or 302 redirect")
		return
	}
	if input.ExpiresAt != nil && !input.ExpiresAt.After(time.Now()) {
		httpx.Error(w, 422, "invalid_expiry", "expiry must be in the future")
		return
	}
	link, err := a.db.UpdateLink(r.Context(), p, r.PathValue("id"), input)
	switch {
	case errors.Is(err, store.ErrNotFound):
		httpx.Error(w, 404, "not_found", "link not found")
	case errors.Is(err, store.ErrConflict):
		httpx.Error(w, 409, "link_changed", "This link has changed or was archived. Refresh before editing.")
	case err != nil:
		httpx.Error(w, 500, "update_failed", "could not save link")
	default:
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Second)
		defer cancel()
		if err := a.cache.CacheChangedLink(ctx, link); err != nil {
			slog.Warn("could not propagate updated link", "link_id", link.ID, "error", err)
			httpx.Error(w, 503, "update_not_propagated", "Link saved. Redirects may take a minute to update. Refresh to see your changes.")
			return
		}
		httpx.JSON(w, 200, map[string]any{"data": link})
	}
}
