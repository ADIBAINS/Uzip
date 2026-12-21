package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/adilbains/uzip/internal/config"
	"github.com/adilbains/uzip/internal/enrichment"
	"github.com/adilbains/uzip/internal/events"
	"github.com/adilbains/uzip/internal/httpx"
	"github.com/adilbains/uzip/internal/model"
	"github.com/adilbains/uzip/internal/observability"
	"github.com/adilbains/uzip/internal/store"
	"github.com/google/uuid"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type redirector struct {
	db         *store.Postgres
	cache      *store.Cache
	clicks     chan model.ClickEvent
	metrics    *httpx.Metrics
	trustProxy bool
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "redirect")
	slog.SetDefault(logger)
	cfg := config.Load("8081")
	shutdownTracing, err := observability.Setup(context.Background(), "redirect")
	if err != nil {
		logger.Error("tracing", "error", err)
		os.Exit(1)
	}
	defer observability.Shutdown(shutdownTracing, logger)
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
	metrics := httpx.NewMetrics()
	app := &redirector{db: db, cache: cache, clicks: make(chan model.ClickEvent, 1024), metrics: metrics, trustProxy: cfg.TrustProxy}
	metrics.TrackRedirect(func() float64 { return float64(len(app.clicks)) })
	var publish func(context.Context, model.ClickEvent) error
	if cfg.RenderDemo {
		enricher, err := enrichment.Open("")
		if err != nil {
			logger.Error("enrichment", "error", err)
			os.Exit(1)
		}
		defer enricher.Close()
		publish = func(ctx context.Context, event model.ClickEvent) error {
			enricher.Apply(&event)
			event.Referrer = ""
			return db.RecordDemoClick(ctx, event)
		}
	} else {
		publisher := events.NewPublisher(events.Config{
			Brokers: cfg.KafkaBrokers, Topic: cfg.KafkaTopic, IAM: cfg.KafkaIAM, Region: cfg.AWSRegion, Async: true,
			OnDeliveryError: func(count int, err error) {
				metrics.Clicks.WithLabelValues("delivery_error").Add(float64(count))
				logger.Warn("click delivery failed", "count", count, "error", err)
			},
		})
		defer publisher.Close()
		publish = publisher.Publish
	}
	clickContext, stopClicks := context.WithCancel(context.Background())
	defer stopClicks()
	drained := make(chan struct{})
	go app.publishClicks(clickContext, drained, publish, logger)
	mux := http.NewServeMux()
	httpx.Health(mux, db.Ping)
	mux.Handle("GET /metrics", metrics.Handler())
	mux.HandleFunc("GET /{alias}", app.redirect)
	root := metrics.Instrument(logger, mux)
	if err := httpx.Serve(cfg.Addr(), root, cfg.ShutdownTimeout, logger); err != nil {
		logger.Error("server", "error", err)
		os.Exit(1)
	}
	close(app.clicks)
	timer := time.NewTimer(cfg.ShutdownTimeout)
	defer timer.Stop()
	select {
	case <-drained:
	case <-timer.C:
		stopClicks()
		<-drained
	}
}

func (a *redirector) redirect(w http.ResponseWriter, r *http.Request) {
	alias := strings.ToLower(r.PathValue("alias"))
	cacheCtx, cancel := context.WithTimeout(r.Context(), 150*time.Millisecond)
	defer cancel()
	delay, rateErr := a.cache.RateLimit(cacheCtx, "redirect:"+a.clientIP(r), 300, time.Minute)
	if rateErr == nil && httpx.RateLimited(w, delay) {
		return
	}
	link, found, err := a.cache.GetLink(cacheCtx, alias)
	switch {
	case err != nil:
		a.metrics.Cache.WithLabelValues("error").Inc()
	case found:
		a.metrics.Cache.WithLabelValues("hit").Inc()
	default:
		a.metrics.Cache.WithLabelValues("miss").Inc()
	}
	if !found {
		ctx, span := otel.Tracer("uzip/redirect").Start(r.Context(), "postgres resolve alias")
		link, err = a.db.ResolveAlias(ctx, alias)
		span.End()
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			httpx.Error(w, 503, "resolution_failed", "link resolution unavailable")
			return
		}
		if err := cacheCtx.Err(); err == nil {
			_ = a.cache.CacheResolvedLink(cacheCtx, link)
		}
	}
	if !link.Active(time.Now()) {
		httpx.Error(w, http.StatusGone, "link_inactive", "link is expired or archived")
		return
	}
	a.serveLink(w, r, link)
}

func (a *redirector) serveLink(w http.ResponseWriter, r *http.Request, link model.Link) {
	if r.Method == http.MethodGet {
		a.recordClick(r, link)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, link.Destination, link.Redirect)
}

func (a *redirector) recordClick(r *http.Request, link model.Link) {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(r.Context(), carrier)
	event := model.ClickEvent{
		SchemaVersion: 1, EventID: uuid.NewString(), OccurredAt: time.Now().UTC(), TenantID: link.TenantID,
		LinkID: link.ID, Alias: link.Alias, VisitorID: a.visitorID(r), IPAddress: a.clientIP(r),
		UserAgent: r.UserAgent(), Referrer: r.Referer(), TraceParent: carrier.Get("traceparent"),
	}
	select {
	case a.clicks <- event:
		a.metrics.Clicks.WithLabelValues("queued").Inc()
	default:
		a.metrics.Clicks.WithLabelValues("dropped").Inc()
	}
}

func (a *redirector) publishClicks(ctx context.Context, drained chan<- struct{}, publish func(context.Context, model.ClickEvent) error, logger *slog.Logger) {
	defer close(drained)
	for event := range a.clicks {
		if ctx.Err() != nil {
			return
		}
		parent := otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier{"traceparent": event.TraceParent})
		eventContext, cancel := context.WithTimeout(parent, 750*time.Millisecond)
		eventContext, span := otel.Tracer("uzip/redirect").Start(eventContext, "publish click", trace.WithSpanKind(trace.SpanKindProducer))
		carrier := propagation.MapCarrier{}
		otel.GetTextMapPropagator().Inject(eventContext, carrier)
		event.TraceParent = carrier.Get("traceparent")
		err := publish(eventContext, event)
		if err != nil {
			span.SetStatus(codes.Error, "publish failed")
		}
		span.End()
		cancel()
		if err != nil {
			a.metrics.Clicks.WithLabelValues("publish_error").Inc()
			logger.Warn("could not queue click for delivery", "event_id", event.EventID, "error", err)
		}
	}
}

func (a *redirector) clientIP(r *http.Request) string {
	// Only trust the entry added by the directly connected reverse proxy.
	if a.trustProxy {
		forwarded := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
		last := strings.TrimSpace(forwarded[strings.LastIndexByte(forwarded, ',')+1:])
		if ip := net.ParseIP(last); ip != nil {
			return ip.String()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func (a *redirector) visitorID(r *http.Request) string {
	sum := sha256.Sum256([]byte(a.clientIP(r) + "|" + r.UserAgent() + "|" + time.Now().UTC().Format("2006-01-02")))
	return hex.EncodeToString(sum[:16])
}
