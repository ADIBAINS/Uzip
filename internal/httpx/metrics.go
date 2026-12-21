package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// Each server owns a registry. Only route templates and fixed operation names
// belong in labels. Tenant IDs, destination URLs and aliases must stay out.
type Metrics struct {
	registry *prometheus.Registry
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	active   prometheus.Gauge
	Cache    *prometheus.CounterVec
	Clicks   *prometheus.CounterVec
	Insert   prometheus.Histogram
	Age      prometheus.Histogram
}

func NewMetrics() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "uzip_http_requests_total", Help: "Completed application requests, excluding probes and scrapes.",
		}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "uzip_http_request_duration_seconds", Help: "Application request duration in seconds.",
			Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
		}, []string{"method", "route"}),
		active: prometheus.NewGauge(prometheus.GaugeOpts{Name: "uzip_http_active_requests", Help: "In-flight application requests."}),
		Cache:  prometheus.NewCounterVec(prometheus.CounterOpts{Name: "uzip_redirect_cache_total", Help: "Redirect cache lookups by result."}, []string{"result"}),
		Clicks: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "uzip_click_events_total", Help: "Click pipeline transitions by outcome."}, []string{"outcome"}),
		Insert: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "uzip_click_insert_duration_seconds", Help: "Duration of each ClickHouse insert attempt."}),
		Age:    prometheus.NewHistogram(prometheus.HistogramOpts{Name: "uzip_click_age_seconds", Help: "Time from redirect to successful analytics storage.", Buckets: []float64{.05, .1, .25, .5, 1, 2, 5, 10, 30, 60, 300, 900}}),
	}
	m.registry.MustRegister(m.requests, m.duration, m.active, m.Cache, m.Clicks,
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return m
}

func (m *Metrics) TrackProcessor() {
	m.registry.MustRegister(m.Insert, m.Age)
	for _, outcome := range []string{"stored", "retry", "dlq", "fetch_error", "commit_error", "dlq_error", "notification_error"} {
		m.Clicks.WithLabelValues(outcome)
	}
}

func (m *Metrics) TrackRedirect(queueLength func() float64) {
	m.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "uzip_click_queue_depth", Help: "Clicks waiting in the local redirect queue.",
	}, queueLength))
	for _, outcome := range []string{"queued", "dropped", "publish_error", "delivery_error"} {
		m.Clicks.WithLabelValues(outcome)
	}
	for _, result := range []string{"hit", "miss", "error"} {
		m.Cache.WithLabelValues(result)
	}
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{EnableOpenMetrics: true})
}

type response struct {
	http.ResponseWriter
	status int
}

func (w *response) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *response) WriteHeader(status int) {
	if w.status == 0 && status >= 200 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *response) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func methodName(method string) string {
	switch method {
	case "GET", "HEAD", "POST", "PUT", "DELETE", "PATCH", "OPTIONS":
		return method
	default:
		return "OTHER"
	}
}

// Instrument uses only the matched ServeMux pattern. Avoid exporting raw
// targets, credentials, query strings or visitor addresses to the collector.
func (m *Metrics) Instrument(logger *slog.Logger, next http.Handler) http.Handler {
	safe := Recover(logger, next)
	tracer := otel.Tracer("uzip/http")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/metrics", "/live", "/ready":
			safe.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		m.active.Inc()
		defer m.active.Dec()
		method := methodName(r.Method)
		parent := otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := tracer.Start(parent, method, trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		r = r.WithContext(ctx)
		id := span.SpanContext().TraceID().String()
		if span.SpanContext().IsValid() {
			w.Header().Set("X-Trace-ID", id)
		}
		rec := &response{ResponseWriter: w}
		safe.ServeHTTP(rec, r)
		elapsed := time.Since(start)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		route := r.Pattern
		if _, path, ok := strings.Cut(route, " "); ok {
			route = path
		}
		if route == "" {
			route = "unmatched"
		}
		span.SetName(method + " " + route)
		span.SetAttributes(attribute.String("http.request.method", method), attribute.String("http.route", route), attribute.Int("http.response.status_code", rec.status))
		if rec.status >= 500 {
			span.SetStatus(codes.Error, http.StatusText(rec.status))
		}
		m.requests.WithLabelValues(method, route, strconv.Itoa(rec.status)).Inc()
		observe(ctx, m.duration.WithLabelValues(method, route), elapsed.Seconds())
		logger.InfoContext(ctx, "request", "method", method, "route", route, "status", rec.status, "duration_ms", float64(elapsed)/float64(time.Millisecond), "trace_id", id)
	})
}

func observe(ctx context.Context, histogram prometheus.Observer, seconds float64) {
	sc := trace.SpanContextFromContext(ctx)
	if observer, ok := histogram.(prometheus.ExemplarObserver); ok && sc.IsSampled() {
		observer.ObserveWithExemplar(seconds, prometheus.Labels{"trace_id": sc.TraceID().String()})
		return
	}
	histogram.Observe(seconds)
}
