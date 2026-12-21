package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"math/big"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adilbains/uzip/internal/auth"
	"github.com/adilbains/uzip/internal/config"
	"github.com/adilbains/uzip/internal/httpx"
	"github.com/adilbains/uzip/internal/model"
	"github.com/adilbains/uzip/internal/notifications"
	"github.com/adilbains/uzip/internal/observability"
	"github.com/adilbains/uzip/internal/store"
	"github.com/jackc/pgx/v5/pgconn"
)

type api struct {
	db      *store.Postgres
	cache   *store.Cache
	baseURL string
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "control-api")
	slog.SetDefault(logger)
	cfg := config.Load("8080")
	shutdownTracing, err := observability.Setup(context.Background(), "control-api")
	if err != nil {
		logger.Error("tracing", "error", err)
		os.Exit(1)
	}
	defer observability.Shutdown(shutdownTracing, logger)
	if err := cfg.ValidateAuth(); err != nil {
		logger.Error("config", "error", err)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := store.OpenPostgres(ctx, cfg.PostgresURL)
	if err != nil {
		logger.Error("postgres", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	cache, err := store.OpenCache(cfg.RedisURL)
	if err != nil {
		logger.Error("redis", "error", err)
		os.Exit(1)
	}
	defer cache.Close()
	if cfg.DevAuth {
		if err := db.EnsureDevelopmentTenant(ctx); err != nil {
			logger.Error("seed development team", "error", err)
			os.Exit(1)
		}
	}
	worker, err := notifications.NewWorker(db, os.Getenv("NOTIFICATION_WEBHOOK_URL"),
		os.Getenv("NOTIFICATION_WEBHOOK_TOKEN"), os.Getenv("NOTIFICATION_WEBHOOK_FORMAT"), logger)
	if err != nil {
		logger.Error("notification worker", "error", err)
		os.Exit(1)
	}
	workerCtx, stopWorker := context.WithCancel(context.Background())
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Run(workerCtx)
	}()
	defer func() {
		stopWorker()
		<-workerDone
	}()

	handler := &api{db: db, cache: cache, baseURL: cfg.RedirectBaseURL}
	mux := http.NewServeMux()
	httpx.Health(mux, db.Ping)
	metrics := httpx.NewMetrics()
	mux.Handle("GET /metrics", metrics.Handler())
	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/v1/links", handler.listLinks)
	protected.HandleFunc("GET /api/v1/links/stats", handler.linkStats)
	admin := auth.RequireRole("owner", "admin")
	protected.Handle("GET /api/v1/activity", admin(http.HandlerFunc(handler.activity)))
	protected.Handle("PUT /api/v1/links/{id}", admin(http.HandlerFunc(handler.updateLink)))
	protected.HandleFunc("GET /api/v1/session", auth.RequireUser(handler.session))
	protected.HandleFunc("GET /api/v1/notifications", auth.RequireUser(handler.listNotifications))
	protected.HandleFunc("POST /api/v1/links", handler.createLink)
	protected.HandleFunc("GET /api/v1/links/{id}", handler.getLink)
	protected.Handle("DELETE /api/v1/links/{id}", admin(http.HandlerFunc(handler.archiveLink)))
	protected.Handle("GET /api/v1/api-keys", admin(http.HandlerFunc(handler.listAPIKeys)))
	protected.Handle("POST /api/v1/api-keys", admin(http.HandlerFunc(handler.createAPIKey)))
	protected.Handle("DELETE /api/v1/api-keys/{id}", admin(http.HandlerFunc(handler.revokeAPIKey)))
	verifier := auth.NewVerifier(cfg.CognitoIssuer, cfg.CognitoAudience, cfg.DevAuth)
	verifier.LookupAPIKey = db.AuthenticateAPIKey
	mux.Handle("/api/", verifier.Middleware(auth.RateLimit(protected, cache.RateLimit)))
	root := metrics.Instrument(logger, httpx.CORS(cfg.AllowedOrigins, mux))
	if err := httpx.Serve(cfg.Addr(), root, cfg.ShutdownTimeout, logger); err != nil {
		logger.Error("server", "error", err)
		os.Exit(1)
	}
}

func (a *api) createAPIKey(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.Principal(r.Context())
	var input struct {
		Name string `json:"name"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 80 {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_name", "name must contain 1-80 characters")
		return
	}
	raw := make([]byte, auth.APIKeyBytes)
	if _, err := rand.Read(raw); err != nil {
		httpx.Error(w, 500, "key_generation_failed", "could not generate API key")
		return
	}
	secret := auth.APIKeyPrefix + base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(secret))
	key, err := a.db.CreateAPIKey(r.Context(), principal, input.Name, secret[:12], digest[:])
	if err != nil {
		httpx.Error(w, 500, "create_failed", "could not create API key")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusCreated, map[string]any{"data": key, "secret": secret})
}

func (a *api) listAPIKeys(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.Principal(r.Context())
	keys, err := a.db.ListAPIKeys(r.Context(), principal.TenantID)
	if err != nil {
		httpx.Error(w, 500, "query_failed", "could not list API keys")
		return
	}
	httpx.JSON(w, 200, map[string]any{"data": keys})
}

func (a *api) revokeAPIKey(w http.ResponseWriter, r *http.Request) {
	if !validID(w, r) {
		return
	}
	principal, _ := auth.Principal(r.Context())
	err := a.db.RevokeAPIKey(r.Context(), principal, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		httpx.Error(w, 404, "not_found", "API key not found")
		return
	}
	if err != nil {
		httpx.Error(w, 500, "revoke_failed", "could not revoke API key")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) createLink(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.Principal(r.Context())
	var input model.CreateLink
	if !httpx.Decode(w, r, &input) {
		return
	}
	if err := validateDestination(input.Destination); err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_destination", err.Error())
		return
	}
	if input.Redirect == 0 {
		input.Redirect = http.StatusFound
	}
	if input.Redirect != http.StatusMovedPermanently && input.Redirect != http.StatusFound {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_redirect", "redirect_type must be 301 or 302")
		return
	}
	if input.ExpiresAt != nil && !input.ExpiresAt.After(time.Now()) {
		httpx.Error(w, 422, "invalid_expiry", "expiry must be in the future")
		return
	}
	if input.Alias == "" {
		input.Alias = randomAlias(7)
	}
	input.Alias = strings.ToLower(strings.TrimSpace(input.Alias))
	if !validAlias(input.Alias) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_alias", "alias must contain 3-64 lowercase letters, numbers, hyphens, or underscores")
		return
	}
	link, err := a.db.CreateLink(r.Context(), principal, input)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if principal.UserID != "" {
				if err := a.db.RecordCreationFailure(r.Context(), principal, input.Alias); err != nil {
					slog.Warn("record link creation failure", "error", err)
				}
			}
			httpx.Error(w, http.StatusConflict, "alias_taken", "alias already exists")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "create_failed", "could not create link")
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"data": link, "short_url": strings.TrimRight(a.baseURL, "/") + "/" + link.Alias})
}

func (a *api) session(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.Principal(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]string{"sub": p.UserID, "email": p.Email, "custom:tenant_id": p.TenantID, "custom:role": p.Role})
}

func (a *api) listNotifications(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.Principal(r.Context())
	entries, err := a.db.ListNotifications(r.Context(), p)
	if err != nil {
		httpx.Error(w, 500, "query_failed", "could not list notifications")
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"data": entries})
}

func (a *api) listLinks(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.Principal(r.Context())
	limit := clampInt(r.URL.Query().Get("limit"), 20, 1, 100)
	offset := clampInt(r.URL.Query().Get("offset"), 0, 0, 100000)
	search := strings.TrimSpace(r.URL.Query().Get("query"))
	if len(search) > 512 || !utf8.ValidString(search) || strings.ContainsRune(search, 0) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_query", "search must be valid text of at most 512 bytes")
		return
	}
	links, err := a.db.ListLinks(r.Context(), principal.TenantID, search, limit, offset)
	if err != nil {
		httpx.Error(w, 500, "query_failed", "could not list links")
		return
	}
	httpx.JSON(w, 200, map[string]any{"data": links, "pagination": map[string]int{"limit": limit, "offset": offset}})
}

func (a *api) getLink(w http.ResponseWriter, r *http.Request) {
	if !validID(w, r) {
		return
	}
	principal, _ := auth.Principal(r.Context())
	link, err := a.db.GetLink(r.Context(), principal.TenantID, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		httpx.Error(w, 404, "not_found", "link not found")
		return
	}
	if err != nil {
		httpx.Error(w, 500, "query_failed", "could not retrieve link")
		return
	}
	httpx.JSON(w, 200, map[string]any{"data": link})
}

func (a *api) archiveLink(w http.ResponseWriter, r *http.Request) {
	if !validID(w, r) {
		return
	}
	principal, _ := auth.Principal(r.Context())
	link, err := a.db.ArchiveLink(r.Context(), principal, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		httpx.Error(w, 404, "not_found", "link not found")
		return
	}
	if err != nil {
		httpx.Error(w, 500, "archive_failed", "could not archive link")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Second)
	defer cancel()
	if err := a.cache.CacheChangedLink(ctx, link); err != nil {
		slog.Warn("could not invalidate archived link", "link_id", link.ID, "error", err)
		httpx.Error(w, http.StatusServiceUnavailable, "archive_not_propagated", "Archive saved. The short URL may still redirect briefly. Retry to confirm.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validateDestination(raw string) error {
	parsed, err := url.ParseRequestURI(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return errors.New("destination must be an absolute HTTP(S) URL")
	}
	if len(raw) > 8192 || parsed.User != nil || strings.ContainsAny(raw, "\\ ") {
		return errors.New("use a URL without credentials, spaces or backslashes, up to 8192 bytes")
	}
	if port := parsed.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return errors.New("invalid destination port")
		}
	}
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	ip, parseErr := netip.ParseAddr(host)
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		(parseErr == nil && (!ip.Unmap().IsGlobalUnicast() || ip.Unmap().IsPrivate())) {
		return errors.New("local destinations are not allowed")
	}
	return nil
}

func validAlias(alias string) bool {
	if alias == "live" || alias == "ready" || alias == "metrics" {
		return false
	}
	if len(alias) < 3 || len(alias) > 64 {
		return false
	}
	for _, ch := range alias {
		if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func randomAlias(length int) string {
	const alphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	result := make([]byte, length)
	for i := range result {
		value, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		result[i] = alphabet[value.Int64()]
	}
	return strings.ToLower(string(result))
}

func clampInt(raw string, fallback, min, max int) int {
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}
