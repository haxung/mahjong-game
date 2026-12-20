package observability

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/felixge/httpsnoop"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel/attribute"
	exporter "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	sdk "go.opentelemetry.io/otel/sdk/metric"
	"go.uber.org/zap"

	"mahjong/internal/backend"
	api "mahjong/pkg/engineapi"
)

type Observer struct {
	logger    *zap.Logger
	provider  *sdk.MeterProvider
	metrics   http.Handler
	requests  metric.Int64Counter
	duration  metric.Float64Histogram
	commands  metric.Int64Counter
	scheduler metric.Int64Counter
}

func New(logger *zap.Logger) (*Observer, error) {
	registry := prometheus.NewRegistry()
	if err := registry.Register(collectors.NewGoCollector()); err != nil {
		return nil, err
	}
	if err := registry.Register(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{})); err != nil {
		return nil, err
	}
	reader, err := exporter.New(exporter.WithRegisterer(registry))
	if err != nil {
		return nil, err
	}
	provider := sdk.NewMeterProvider(sdk.WithReader(reader))
	meter := provider.Meter("mahjong/server")
	requests, e1 := meter.Int64Counter("mahjong.http.requests", metric.WithDescription("Completed HTTP requests; WS counts after disconnect"))
	duration, e2 := meter.Float64Histogram("mahjong.http.duration", metric.WithUnit("s"))
	commands, e3 := meter.Int64Counter("mahjong.commands", metric.WithDescription("Decoded HTTP and WS command outcomes"))
	scheduler, e4 := meter.Int64Counter("mahjong.scheduler.errors")
	if err := errors.Join(e1, e2, e3, e4); err != nil {
		_ = provider.Shutdown(context.Background())
		return nil, err
	}
	return &Observer{logger: logger, provider: provider, metrics: promhttp.HandlerFor(registry, promhttp.HandlerOpts{}), requests: requests, duration: duration, commands: commands, scheduler: scheduler}, nil
}
func (o *Observer) Shutdown(ctx context.Context) error { return o.provider.Shutdown(ctx) }
func (o *Observer) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" && r.Method == http.MethodGet {
			o.metrics.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		result := httpsnoop.CaptureMetrics(next, w, r)
		route := r.Pattern
		if route == "" {
			route = "unmatched"
		}
		method := r.Method
		switch method {
		case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS":
		default:
			method = "OTHER"
		}
		attrs := metric.WithAttributes(attribute.String("route", route), attribute.String("method", method), attribute.Int("status", result.Code))
		o.requests.Add(r.Context(), 1, attrs)
		o.duration.Record(r.Context(), time.Since(start).Seconds(), attrs)
		o.logger.Info("http request", zap.String("route", route), zap.String("method", method), zap.Int("status", result.Code), zap.Duration("duration", result.Duration))
	})
}
func (o *Observer) Command(ctx context.Context, kind, code string) {
	switch kind {
	case "room.create", "room.bots", "room.seat", "room.swap.accept", "room.swap.cancel", "room.join", "room.leave", "room.ready", "room.start", "room.dissolve", "match.join", "match.cancel", "match.confirm", "game.action", "game.continue":
	default:
		kind = "unknown"
	}
	// Codes originate from the host, never from request payloads.
	o.commands.Add(ctx, 1, metric.WithAttributes(attribute.String("command", kind), attribute.String("code", code)))
	o.logger.Info("command result", zap.String("command", kind), zap.String("code", code))
}
func (o *Observer) SchedulerFailure(ctx context.Context, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	code := "SERVICE_UNAVAILABLE"
	var business *api.Error
	if errors.As(err, &business) {
		code = business.Code
	}
	o.scheduler.Add(ctx, 1)
	o.logger.Error("scheduler failed; retrying committed state", zap.String("code", code), zap.String("error_type", strings.TrimPrefix(fmt.Sprintf("%T", err), "*")))
}

func (o *Observer) ObserveRoomCodes(source func(context.Context) ([]backend.RoomCodeUsage, error)) error {
	meter := o.provider.Meter("mahjong/server")
	gauge, err := meter.Int64ObservableGauge("mahjong.room_codes", metric.WithDescription("Room codes by length and allocation state"))
	if err != nil {
		return err
	}
	conflicts, err := meter.Int64ObservableCounter("mahjong.room_code.conflicts", metric.WithDescription("Room creation CAS retries by issuance length"))
	if err != nil {
		return err
	}
	_, err = meter.RegisterCallback(func(ctx context.Context, observer metric.Observer) error {
		usages, err := source(ctx)
		if err != nil {
			return err
		}
		for _, usage := range usages {
			observer.ObserveInt64(conflicts, usage.Conflicts, metric.WithAttributes(attribute.Int("length", usage.Length)))
			for state, count := range map[string]int64{"fresh": usage.Fresh, "active": usage.Active, "cooling": usage.Cooling, "reusable": usage.Reusable} {
				observer.ObserveInt64(gauge, count, metric.WithAttributes(attribute.Int("length", usage.Length), attribute.String("state", state)))
			}
		}
		return nil
	}, gauge, conflicts)
	return err
}
