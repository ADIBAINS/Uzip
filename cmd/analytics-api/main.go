package main

import (
	"context"
	"github.com/google/uuid"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/adilbains/uzip/internal/analytics"
	"github.com/adilbains/uzip/internal/auth"
	"github.com/adilbains/uzip/internal/config"
	"github.com/adilbains/uzip/internal/httpx"
	"github.com/adilbains/uzip/internal/model"
	"github.com/adilbains/uzip/internal/observability"
	"github.com/adilbains/uzip/internal/store"
)

type analyticsReader interface {
	Ping(context.Context) error
	Summary(context.Context, string, string, time.Time, time.Time) (model.AnalyticsSummary, error)
	TimeSeries(context.Context, string, string, string, time.Time, time.Time) ([]model.TimePoint, error)
	Breakdown(context.Context, string, string, string, time.Time, time.Time) ([]model.Breakdown, error)
}

type api struct{ store analyticsReader }

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "analytics-api")
	slog.SetDefault(logger)
	cfg := config.Load("8083")
	shutdownTracing, err := observability.Setup(context.Background(), "analytics-api")
	if err != nil {
		logger.Error("tracing", "error", err)
		os.Exit(1)
	}
	defer observability.Shutdown(shutdownTracing, logger)
	if err := cfg.ValidateAuth(); err != nil {
		logger.Error("config", "error", err)
		os.Exit(1)
	}
	cache, err := store.OpenCache(cfg.RedisURL)
	if err != nil {
		logger.Error("redis", "error", err)
		os.Exit(1)
	}
	defer cache.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	postgres, err := store.OpenPostgres(ctx, cfg.PostgresURL)
	cancel()
	if err != nil {
		logger.Error("postgres", "error", err)
		os.Exit(1)
	}
	defer postgres.Close()
	app := &api{}
	if cfg.RenderDemo {
		app.store = postgres
	} else {
		db, err := analytics.Open(cfg.ClickHouseAddr, cfg.ClickHouseDB, cfg.ClickHouseUser, cfg.ClickHousePass, cfg.ClickHouseSecure)
		if err != nil {
			logger.Error("clickhouse", "error", err)
			os.Exit(1)
		}
		defer db.Close()
		app.store = db
	}
	mux := http.NewServeMux()
	httpx.Health(mux, func(ctx context.Context) error {
		if !cfg.RenderDemo {
			if err := postgres.Ping(ctx); err != nil {
				return err
			}
		}
		return app.store.Ping(ctx)
	})
	metrics := httpx.NewMetrics()
	mux.Handle("GET /metrics", metrics.Handler())
	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/v1/analytics/summary", app.summary)
	protected.HandleFunc("GET /api/v1/analytics/timeseries", app.timeseries)
	protected.HandleFunc("GET /api/v1/analytics/breakdown/{dimension}", app.breakdown)
	verifier := auth.NewVerifier(cfg.CognitoIssuer, cfg.CognitoAudience, cfg.DevAuth)
	verifier.LookupAPIKey = postgres.AuthenticateAPIKey
	mux.Handle("/api/", verifier.Middleware(auth.RateLimit(protected, cache.RateLimit)))
	root := metrics.Instrument(logger, httpx.CORS(cfg.AllowedOrigins, mux))
	if err := httpx.Serve(cfg.Addr(), root, cfg.ShutdownTimeout, logger); err != nil {
		logger.Error("server", "error", err)
		os.Exit(1)
	}
}

func (a *api) summary(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.Principal(r.Context())
	from, to, ok := rangeFromRequest(w, r)
	if !ok {
		return
	}
	result, err := a.store.Summary(r.Context(), p.TenantID, r.URL.Query().Get("link_id"), from, to)
	if err != nil {
		httpx.Error(w, 500, "query_failed", "could not load analytics")
		return
	}
	httpx.JSON(w, 200, map[string]any{"data": result, "from": from, "to": to})
}

func (a *api) timeseries(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.Principal(r.Context())
	from, to, ok := rangeFromRequest(w, r)
	if !ok {
		return
	}
	switch r.URL.Query().Get("interval") {
	case "", "hour", "day", "week":
	default:
		httpx.Error(w, 422, "invalid_interval", "use hour, day or week")
		return
	}
	result, err := a.store.TimeSeries(r.Context(), p.TenantID, r.URL.Query().Get("link_id"), r.URL.Query().Get("interval"), from, to)
	if err != nil {
		httpx.Error(w, 500, "query_failed", "could not load analytics")
		return
	}
	httpx.JSON(w, 200, map[string]any{"data": result, "from": from, "to": to})
}

func (a *api) breakdown(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.Principal(r.Context())
	from, to, ok := rangeFromRequest(w, r)
	if !ok {
		return
	}
	switch r.PathValue("dimension") {
	case "country", "device", "browser", "os", "referrer":
	default:
		httpx.Error(w, 422, "invalid_dimension", "unsupported dimension")
		return
	}
	result, err := a.store.Breakdown(r.Context(), p.TenantID, r.URL.Query().Get("link_id"), r.PathValue("dimension"), from, to)
	if err != nil {
		httpx.Error(w, 500, "query_failed", "could not load analytics")
		return
	}
	httpx.JSON(w, 200, map[string]any{"data": result, "from": from, "to": to})
}

func rangeFromRequest(w http.ResponseWriter, r *http.Request) (time.Time, time.Time, bool) {
	q := r.URL.Query()
	to := time.Now().UTC()
	var err error
	if value := q.Get("to"); value != "" {
		to, err = time.Parse(time.RFC3339, value)
	}
	from := to.Add(-30 * 24 * time.Hour)
	if value := q.Get("from"); value != "" && err == nil {
		from, err = time.Parse(time.RFC3339, value)
	}
	if err != nil || !from.Before(to) || to.Sub(from) > 400*24*time.Hour {
		httpx.Error(w, 422, "invalid_range", "supply an increasing RFC3339 date range of at most 400 days")
		return from, to, false
	}
	if id := q.Get("link_id"); id != "" && (len(id) != 36 || uuid.Validate(id) != nil) {
		httpx.Error(w, 422, "invalid_link_id", "link_id must be a UUID")
		return from, to, false
	}
	return from.UTC(), to.UTC(), true
}
