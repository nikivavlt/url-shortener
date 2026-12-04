package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/nikivavlt/url-shortener/gateway/internal/client"
	"github.com/nikivavlt/url-shortener/gateway/internal/config"
	"github.com/nikivavlt/url-shortener/gateway/internal/handler"
	"github.com/nikivavlt/url-shortener/gateway/internal/middleware"
	"github.com/nikivavlt/url-shortener/gateway/internal/tracing"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const shutdownTimeout = 10 * time.Second

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	shutdownTracing, err := tracing.Init(context.Background(), "gateway")
	if err != nil {
		log.Fatalf("tracing: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := shutdownTracing(ctx); err != nil {
			log.Printf("tracing shutdown: %v", err)
		}
	}()

	userClient, err := client.DialUser(cfg.UserServiceAddr)
	if err != nil {
		log.Fatalf("user service client: %v", err)
	}
	defer func() {
		if err := userClient.Close(); err != nil {
			log.Printf("failed to close user client: %v", err)
		}
	}()

	urlClient, err := client.DialURL(cfg.URLServiceAddr)
	if err != nil {
		log.Fatalf("url service client: %v", err)
	}
	defer func() {
		if err := urlClient.Close(); err != nil {
			log.Printf("failed to close url client: %v", err)
		}
	}()

	analyticsClient, err := client.DialAnalytics(cfg.AnalyticsServiceAddr)
	if err != nil {
		log.Fatalf("analytics service client: %v", err)
	}
	defer func() {
		if err := analyticsClient.Close(); err != nil {
			log.Printf("failed to close analytics client: %v", err)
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
	metricsServer := &http.Server{
		Addr:              ":" + cfg.MetricsPort,
		Handler:           metricsMux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("gateway listening on %s", server.Addr)
		serverErrors <- server.ListenAndServe()
	}()
	go func() {
		log.Printf("gateway metrics listening on %s", metricsServer.Addr)
		if err := metricsServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("metrics server error: %v", err)
		}
	}()

	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serve: %v", err)
		}
	case <-ctx.Done():
		log.Println("shutting down...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful shutdown: %v", err)
		}
		if err := metricsServer.Shutdown(shutdownCtx); err != nil {
			log.Printf("metrics shutdown: %v", err)
		}
	}
}
