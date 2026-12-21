package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/codes"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/adilbains/uzip/internal/analytics"
	"github.com/adilbains/uzip/internal/config"
	"github.com/adilbains/uzip/internal/enrichment"
	"github.com/adilbains/uzip/internal/events"
	"github.com/adilbains/uzip/internal/httpx"
	"github.com/adilbains/uzip/internal/model"
	"github.com/adilbains/uzip/internal/observability"
	"github.com/adilbains/uzip/internal/store"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	oteltrace "go.opentelemetry.io/otel/trace"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "event-processor")
	slog.SetDefault(logger)
	cfg := config.Load("8082")
	shutdownTracing, err := observability.Setup(context.Background(), "event-processor")
	if err != nil {
		logger.Error("tracing", "error", err)
		os.Exit(1)
	}
	defer observability.Shutdown(shutdownTracing, logger)
	clickHouse, err := analytics.Open(cfg.ClickHouseAddr, cfg.ClickHouseDB, cfg.ClickHouseUser, cfg.ClickHousePass, cfg.ClickHouseSecure)
	if err != nil {
		logger.Error("clickhouse", "error", err)
		os.Exit(1)
	}
	defer clickHouse.Close()
	enricher, err := enrichment.Open(cfg.GeoIPDatabase)
	if err != nil {
		logger.Error("geoip", "error", err)
		os.Exit(1)
	}
	defer enricher.Close()
	consumer := events.NewConsumer(events.Config{Brokers: cfg.KafkaBrokers, Topic: cfg.KafkaTopic, Group: cfg.KafkaGroup, IAM: cfg.KafkaIAM, Region: cfg.AWSRegion})
	defer consumer.Close()
	dlq := events.NewPublisher(events.Config{Brokers: cfg.KafkaBrokers, Topic: cfg.KafkaDLQTopic, IAM: cfg.KafkaIAM, Region: cfg.AWSRegion})
	defer dlq.Close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	dbCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	db, err := store.OpenPostgres(dbCtx, cfg.PostgresURL)
	cancel()
	if err != nil {
		logger.Error("notification postgres", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	notificationConsumer := events.NewConsumer(events.Config{Brokers: cfg.KafkaBrokers, Topic: cfg.KafkaTopic,
		Group: cfg.KafkaGroup + "-notifications", IAM: cfg.KafkaIAM, Region: cfg.AWSRegion})
	defer notificationConsumer.Close()
	metrics := httpx.NewMetrics()
	metrics.TrackProcessor()
	notificationDone := make(chan struct{})
	go func() {
		defer close(notificationDone)
		consumeNotificationClicks(ctx, notificationConsumer, db, logger, metrics)
	}()
	defer func() {
		stop()
		<-notificationDone
	}()
	health := http.NewServeMux()
	httpx.Health(health, func(ctx context.Context) error {
		if err := db.Ping(ctx); err != nil {
			return err
		}
		return clickHouse.Ping(ctx)
	})
	health.Handle("GET /metrics", metrics.Handler())
	server := &http.Server{Addr: cfg.Addr(), Handler: health, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("health server", "error", err)
			stop()
		}
	}()
	defer server.Close()
	logger.Info("event processor started", "topic", cfg.KafkaTopic, "group", cfg.KafkaGroup)
	for {
		message, err := consumer.Fetch(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			metrics.Clicks.WithLabelValues("fetch_error").Inc()
			logger.Error("fetch", "error", err)
			time.Sleep(time.Second)
			continue
		}
		carrier := propagation.MapCarrier{}
		var event model.ClickEvent
		decodeErr := decodeClick(message.Value, &event)
		if decodeErr == nil {
			carrier.Set("traceparent", event.TraceParent)
		}
		eventContext := otel.GetTextMapPropagator().Extract(ctx, carrier)
		eventContext, span := otel.Tracer("event-processor").Start(eventContext, "process click", oteltrace.WithSpanKind(oteltrace.SpanKindConsumer))
		log := logger.With("trace_id", span.SpanContext().TraceID().String())
		sendToDLQ := decodeErr != nil
		if sendToDLQ {
			log.Error("invalid event", "error", decodeErr, "offset", message.Offset)
			span.RecordError(decodeErr)
		} else {
			enricher.Apply(&event)
			for attempt := 1; attempt <= 3; attempt++ {
				insertCtx, cancel := context.WithTimeout(eventContext, 5*time.Second)
				insertCtx, child := otel.Tracer("event-processor").Start(insertCtx, "clickhouse insert", oteltrace.WithSpanKind(oteltrace.SpanKindClient))
				start := time.Now()
				insertErr := clickHouse.Insert(insertCtx, event)
				metrics.Insert.Observe(time.Since(start).Seconds())
				if insertErr != nil {
					child.SetStatus(codes.Error, "insert failed")
				}
				child.End()
				cancel()
				sendToDLQ = insertErr != nil
				if !sendToDLQ {
					metrics.Clicks.WithLabelValues("stored").Inc()
					metrics.Age.Observe(max(0, time.Since(event.OccurredAt).Seconds()))
					break
				}
				if attempt < 3 {
					metrics.Clicks.WithLabelValues("retry").Inc()
				}
				log.Error("insert failed", "error", insertErr, "event_id", event.EventID, "attempt", attempt)
				span.RecordError(insertErr)
				if attempt < 3 && !waitForRetry(ctx, time.Duration(attempt)*time.Second) {
					span.End()
					return
				}
			}
		}
		if sendToDLQ && !retryKafka(eventContext, log, metrics.Clicks.WithLabelValues("dlq_error"), "dlq publish failed", func() error {
			if decodeErr != nil {
				return dlq.PublishBytes(eventContext, message.Key, message.Value)
			}
			return dlq.Publish(eventContext, event)
		}) {
			span.End()
			return
		}
		if sendToDLQ {
			metrics.Clicks.WithLabelValues("dlq").Inc()
			span.SetStatus(codes.Error, "sent to dead letter topic")
		}
		// A later commit on this partition would also advance past this message.
		committed := retryKafka(eventContext, log, metrics.Clicks.WithLabelValues("commit_error"), "commit failed", func() error {
			return consumer.Commit(eventContext, message)
		})
		span.End()
		if !committed {
			return
		}
	}
}

func consumeNotificationClicks(ctx context.Context, consumer *events.Consumer, db *store.Postgres, logger *slog.Logger, metrics *httpx.Metrics) {
	for ctx.Err() == nil {
		message, err := consumer.Fetch(ctx)
		if err != nil {
			if ctx.Err() == nil {
				metrics.Clicks.WithLabelValues("notification_error").Inc()
				logger.Error("fetch notification click", "error", err)
				waitForRetry(ctx, time.Second)
			}
			continue
		}
		var event model.ClickEvent
		if err := decodeClick(message.Value, &event); err == nil && !enrichment.IsBot(event.UserAgent) {
			if !retryKafka(ctx, logger, metrics.Clicks.WithLabelValues("notification_error"), "record notification click", func() error {
				queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				return db.RecordNotificationClick(queryCtx, event)
			}) {
				return
			}
		}
		if !retryKafka(ctx, logger, metrics.Clicks.WithLabelValues("notification_error"), "commit notification click", func() error {
			return consumer.Commit(ctx, message)
		}) {
			return
		}
	}
}

func retryKafka(ctx context.Context, logger *slog.Logger, failures prometheus.Counter, failure string, operation func() error) bool {
	for ctx.Err() == nil {
		err := operation()
		if err == nil {
			return true
		}
		failures.Inc()
		logger.Error(failure, "error", err)
		oteltrace.SpanFromContext(ctx).RecordError(err)
		if !waitForRetry(ctx, time.Second) {
			break
		}
	}
	return false
}

func waitForRetry(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func decodeClick(data []byte, event *model.ClickEvent) error {
	if err := json.Unmarshal(data, event); err != nil {
		return err
	}
	if event.SchemaVersion != 1 || uuid.Validate(event.EventID) != nil || uuid.Validate(event.TenantID) != nil ||
		uuid.Validate(event.LinkID) != nil || event.OccurredAt.IsZero() || len(event.VisitorID) != 32 {
		return errors.New("invalid click schema or fields")
	}
	return nil
}
