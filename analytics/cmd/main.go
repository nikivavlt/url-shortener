package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/nikivavlt/url-shortener/analytics/internal/client"
	"github.com/nikivavlt/url-shortener/analytics/internal/config"
	"github.com/nikivavlt/url-shortener/analytics/internal/consumer"
	"github.com/nikivavlt/url-shortener/analytics/internal/handler"
	"github.com/nikivavlt/url-shortener/analytics/internal/metrics"
	"github.com/nikivavlt/url-shortener/analytics/internal/repository"
	"github.com/nikivavlt/url-shortener/analytics/internal/service"
	"github.com/nikivavlt/url-shortener/analytics/internal/tracing"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/segmentio/kafka-go"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	analytics_v1 "github.com/nikivavlt/url-shortener/shared/pkg/proto/analytics/v1"
)

const (
	shutdownTimeout = 10 * time.Second
	batchSize       = 100
	flushInterval   = 5 * time.Second
	processTimeout  = 10 * time.Second
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTracing, err := tracing.Init(ctx, "analytics")
	if err != nil {
		return fmt.Errorf("tracing: %w", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := shutdownTracing(ctx); err != nil {
			log.Printf("tracing shutdown: %v", err)
		}
	}()

	// gRPC client
	urlClient, err := client.DialURL(cfg.URLServiceAddr)
	if err != nil {
		return fmt.Errorf("url service client: %w", err)
	}
	defer func() {
		if err := urlClient.Close(); err != nil {
			log.Printf("failed to close url client: %v", err)
		}
	}()

	// ClickHouse
	conn, err := clickhouse.Open(&clickhouse.Options{
		Addr: []string{cfg.ClickHouseAddr},
		Auth: clickhouse.Auth{
			Database: cfg.ClickHouseDB,
			Username: cfg.ClickHouseUsername,
			Password: cfg.ClickHousePassword,
		},
		DialTimeout: 5 * time.Second,
	})
	if err != nil {
		return fmt.Errorf("clickhouse open: %w", err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			log.Printf("failed to close clickhouse connection: %v", err)
		}
	}()

	initCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := conn.Ping(initCtx); err != nil {
		return fmt.Errorf("clickhouse ping: %w", err)
	}

	repo := repository.New(conn)
	if err := repo.Init(initCtx); err != nil {
		return err
	}

	// Kafka
	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:  cfg.KafkaBrokers,
		Topic:    "click_events",
		GroupID:  "analytics-service",
		MinBytes: 1,
		MaxBytes: 10 << 20,
		MaxWait:  time.Second,
	})
	defer func() {
		if err := reader.Close(); err != nil {
			log.Printf("failed to close kafka reader: %v", err)
		}
	}()

	// Dependencies
	cons := consumer.New(reader, repo, batchSize, flushInterval, processTimeout)
	svc := service.New(repo, urlClient)
	h := handler.New(svc)

	// gRPC server
	grpcServer := grpc.NewServer(
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.UnaryInterceptor(metrics.UnaryServerInterceptor),
	)
	analytics_v1.RegisterAnalyticsServiceServer(grpcServer, h)
	reflection.Register(grpcServer)

	lis, err := net.Listen("tcp", ":"+cfg.GRPCPort)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.Handler())
	metricsServer := &http.Server{
		Addr:              ":" + cfg.MetricsPort,
		Handler:           metricsMux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Printf("analytics metrics listening on %s", metricsServer.Addr)
		if err := metricsServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("metrics server error: %v", err)
		}
	}()

	// Run consumer
	consumerDone := make(chan struct{})
	var consumerErr error
	go func() {
		defer close(consumerDone)
		consumerErr = cons.Run(ctx)
	}()

	serverErr := make(chan error, 1)
	go func() {
		log.Printf("analytics service listening on :%s", cfg.GRPCPort)
		serverErr <- grpcServer.Serve(lis)
	}()

	var runErr error
	select {
	case <-ctx.Done():
		log.Println("shutting down...")
	case err := <-serverErr:
		runErr = fmt.Errorf("grpc serve: %w", err)
	case <-consumerDone:
		if consumerErr != nil {
			runErr = fmt.Errorf("consumer: %w", consumerErr)
		} else {
			runErr = fmt.Errorf("consumer stopped unexpectedly")
		}
	}

	stop()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := metricsServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("metrics shutdown: %v", err)
	}

	grpcDone := make(chan struct{})
	go func() {
		grpcServer.GracefulStop()
		close(grpcDone)
	}()

	select {
	case <-grpcDone:
		log.Println("grpc server stopped gracefully")
	case <-shutdownCtx.Done():
		log.Println("grpc graceful shutdown timed out")
		grpcServer.Stop()
	}

	select {
	case <-consumerDone:
		log.Println("consumer stopped gracefully")
	case <-shutdownCtx.Done():
		log.Println("consumer shutdown timed out")
	}

	return runErr
}
