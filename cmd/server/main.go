package main

import (
	"context"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"

	"mahjong/internal/backend"
	botleping "mahjong/internal/bot/leping"
	botriichi "mahjong/internal/bot/riichi"
	"mahjong/internal/observability"
	"mahjong/internal/transport"
	api "mahjong/pkg/engineapi"
	"mahjong/rules/leping"
	riichi "mahjong/rules/riichi"
)

// Register rule engines here; the backend never imports their implementation.
func engines() (*backend.Registry, error) {
	engine, err := riichi.NewEngine(riichi.ImplementationDigest)
	if err != nil {
		return nil, err
	}
	lepingEngine, err := leping.NewEngine(leping.ImplementationDigest)
	if err != nil {
		return nil, err
	}
	return backend.NewRegistry([]api.Engine{engine, lepingEngine})
}

func main() {
	if err := run(); err != nil {
		logger, _ := zap.NewProduction()
		logger.Error("server stopped", zap.Error(err))
		_ = logger.Sync()
		os.Exit(1)
	}
}
func run() (result error) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	configPath := flag.String("config", "", "TOML configuration file")
	flag.Parse()
	c, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	logger, closeLogger, err := newLogger(c.Log)
	if err != nil {
		return err
	}
	defer closeLogger()
	stage := "metrics"
	defer func() {
		if result != nil {
			var e *api.Error
			code := "SERVICE_UNAVAILABLE"
			if errors.As(result, &e) {
				code = e.Code
			}
			fields := []zap.Field{zap.String("stage", stage), zap.String("code", code), zap.String("error_type", fmt.Sprintf("%T", result))}
			var networkError *net.OpError
			if stage == "serve" && errors.As(result, &networkError) {
				fields = append(fields, zap.NamedError("listen_error", networkError))
			}
			logger.Error("server failure", fields...)
			result = fmt.Errorf("%s failed (%s); see server log", stage, code)
		}
	}()
	obs, err := observability.New(logger)
	if err != nil {
		return err
	}
	defer func() {
		shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = obs.Shutdown(shutdown)
	}()
	addr, dev := c.ListenAddr, c.DevLogin
	stage = "storage"
	startup, stop := context.WithTimeout(ctx, 10*time.Second)
	store, closeStore, err := openStore(startup, c.StorageDriver, c.SQLitePath, c.DatabaseURL, dev)
	stop()
	if err != nil {
		return err
	}
	defer func() { _ = closeStore() }()
	stage = "engine_registry"
	registry, err := engines()
	if err != nil {
		return err
	}
	stage = "bootstrap"
	bootstrap, bootstrapDone := context.WithTimeout(ctx, 10*time.Second)
	key, err := hex.DecodeString(c.AuditCheckpointKey)
	if err != nil {
		bootstrapDone()
		return errors.New("AUDIT_CHECKPOINT_KEY must be hexadecimal")
	}
	reuseDelay, err := time.ParseDuration(c.RoomCodes.ReuseDelay)
	if err != nil {
		bootstrapDone()
		return err
	}
	botDelay, err := time.ParseDuration(c.BotDelay)
	if err != nil {
		bootstrapDone()
		return err
	}
	h, err := backend.NewWithRegistry(bootstrap, store, registry, backend.WithAuditCheckpointKey(key), backend.WithRoomCodes(backend.RoomCodeConfig{IssueLength: c.RoomCodes.IssueLength, ReuseDelay: reuseDelay}), backend.WithBotPolicy("riichi", botriichi.Policy{}), backend.WithBotPolicy("leping", botleping.Policy{}), backend.WithBotDelay(botDelay))
	bootstrapDone()
	if err != nil {
		return err
	}
	stage = "recovery"
	if err := h.Recover(ctx); err != nil {
		return err
	}
	if err := obs.ObserveRoomCodes(h.RoomCodeUsage); err != nil {
		return err
	}
	schedulerDone := make(chan struct{})
	go func() {
		defer close(schedulerDone)
		h.Run(ctx, func(err error) { obs.SchedulerFailure(ctx, err) })
	}()
	handler := transport.New(h, dev, transport.WithObservability(obs))
	defer handler.Close()
	srv := &http.Server{Addr: addr, Handler: obs.Handler(handler.Handler()), BaseContext: func(net.Listener) context.Context { return ctx }, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	logger.Info("backend starting", zap.String("listen_addr", addr), zap.Int("engines", len(h.Catalog())))
	stage = "serve"
	err = serve(ctx, srv, handler, schedulerDone, cancel)
	logger.Info("backend stopped", zap.Bool("clean", err == nil))
	return err
}
func serve(ctx context.Context, srv *http.Server, handler *transport.Server, schedulerDone <-chan struct{}, cancel context.CancelFunc) error {
	return serveUsing(ctx, srv, handler, schedulerDone, cancel, srv.ListenAndServe)
}
func serveUsing(ctx context.Context, srv *http.Server, handler *transport.Server, schedulerDone <-chan struct{}, cancel context.CancelFunc, listen func() error) error {
	listenerDone := make(chan error, 1)
	go func() { listenerDone <- listen() }()
	var listenErr error
	select {
	case listenErr = <-listenerDone:
		cancel()
	case <-ctx.Done():
	}
	shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	handler.Close()
	shutdownErr := srv.Shutdown(shutdown)
	select {
	case <-schedulerDone:
	case <-shutdown.Done():
		shutdownErr = errors.Join(shutdownErr, shutdown.Err())
	}
	if listenErr == nil {
		select {
		case listenErr = <-listenerDone:
		case <-shutdown.Done():
			listenErr = shutdown.Err()
		}
	}
	if errors.Is(listenErr, http.ErrServerClosed) {
		listenErr = nil
	}
	return errors.Join(listenErr, shutdownErr)
}
