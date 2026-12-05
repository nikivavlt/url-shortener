package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nikivavlt/url-shortener/gateway/internal/client"
	"github.com/nikivavlt/url-shortener/gateway/internal/config"
	"github.com/nikivavlt/url-shortener/gateway/internal/handler"
	"github.com/nikivavlt/url-shortener/gateway/internal/logging"
	"github.com/nikivavlt/url-shortener/gateway/internal/middleware"
	"github.com/nikivavlt/url-shortener/gateway/internal/tracing"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const shutdownTimeout = 10 * time.Second

func main() {
	slog.SetDefault(logging.New("gateway"))

	cfg, err := config.Load()
	if err != nil {
		fatal("config", err)
	}

	shutdownTracing, err := tracing.Init(context.Background(), "gateway")
	if err != nil {
		fatal("tracing", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := shutdownTracing(ctx); err != nil {
			slog.Error("tracing shutdown", "err", err)
		}
	}()

	userClient, err := client.DialUser(cfg.UserServiceAddr)
	if err != nil {
		fatal("user service client", err)
	}
	defer func() {
		if err := userClient.Close(); err != nil {
			slog.Error("failed to close user client", "err", err)
		}
	}()

	urlClient, err := client.DialURL(cfg.URLServiceAddr)
	if err != nil {
		fatal("url service client", err)
	}
	defer func() {
		if err := urlClient.Close(); err != nil {
			slog.Error("failed to close url client", "err", err)
		}
	}()

	analyticsClient, err := client.DialAnalytics(cfg.AnalyticsServiceAddr)
	if err != nil {
		fatal("analytics service client", err)
	}
	defer func() {
		if err := analyticsClient.Close(); err != nil {
			slog.Error("failed to close analytics client", "err", err)
		}
	}()

	h := handler.New(userClient, urlClient, analyticsClient)
	server := &http.Server{
		Addr:              ":" + cfg.GatewayPort,
		Handler:           otelhttp.NewHandler(h.Router(middleware.NewAuth(userClient)), "gateway"),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.Handler())

	metricsMux.HandleFunc("/debug/pprof/", pprof.Index)
	metricsMux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	metricsMux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	metricsMux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	metricsMux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	metricsServer := &http.Server{
		Addr:              ":" + cfg.MetricsPort,
		Handler:           metricsMux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	serverErrors := make(chan error, 1)
	go func() {
		slog.Info("gateway listening", "addr", server.Addr)
		serverErrors <- server.ListenAndServe()
	}()
	go func() {
		slog.Info("gateway metrics listening", "addr", metricsServer.Addr)
		if err := metricsServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("metrics server error", "err", err)
		}
	}()

	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			fatal("serve", err)
		}
	case <-ctx.Done():
		slog.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			slog.Error("graceful shutdown", "err", err)
		}
		if err := metricsServer.Shutdown(shutdownCtx); err != nil {
			slog.Error("metrics shutdown", "err", err)
		}
	}
}

// fatal logs err and exits. Like log.Fatal, it skips deferred calls.
func fatal(msg string, err error) {
	slog.Error(msg, "err", err)
	os.Exit(1)
}
