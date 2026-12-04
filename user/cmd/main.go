package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	user_v1 "github.com/nikivavlt/url-shortener/shared/pkg/proto/user/v1"
	"github.com/nikivavlt/url-shortener/user/internal/auth"
	"github.com/nikivavlt/url-shortener/user/internal/cache"
	"github.com/nikivavlt/url-shortener/user/internal/config"
	"github.com/nikivavlt/url-shortener/user/internal/handler"
	"github.com/nikivavlt/url-shortener/user/internal/metrics"
	"github.com/nikivavlt/url-shortener/user/internal/postgre"
	"github.com/nikivavlt/url-shortener/user/internal/redis"
	"github.com/nikivavlt/url-shortener/user/internal/repository"
	"github.com/nikivavlt/url-shortener/user/internal/service"
	"github.com/nikivavlt/url-shortener/user/internal/tracing"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	shutdownTracing, err := tracing.Init(context.Background(), "user")
	if err != nil {
		log.Fatalf("tracing: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := shutdownTracing(ctx); err != nil {
			log.Printf("tracing shutdown: %v", err)
		}
	}()

	if err := runMigrations(cfg.DatabaseURL); err != nil {
		log.Fatalf("migrations: %v", err)
	}

	pool, err := postgre.NewPool(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	rdb, err := redis.NewClient(cfg.RedisHost, cfg.RedisPort)
	if err != nil {
		log.Fatalf("redis: %v", err)
	}
	defer func() {
		if cerr := rdb.Close(); cerr != nil {
			log.Printf("redis close: %v", cerr)
		}
	}()

	cache := cache.New(rdb)
	repo := repository.New(pool)
	authn := auth.New(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
	svc := service.New(repo, cache, authn, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
	h := handler.New(svc)

	grpcServer := grpc.NewServer(
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.UnaryInterceptor(metrics.UnaryServerInterceptor),
	)
	user_v1.RegisterUserServiceServer(grpcServer, h)
	reflection.Register(grpcServer)

	lis, err := net.Listen("tcp", ":"+cfg.UserServicePort)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	go func() {
		log.Printf("user service listening on :%s", cfg.UserServicePort)
		if err := grpcServer.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			log.Fatalf("serve: %v", err)
		}
	}()

	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.Handler())
	metricsServer := &http.Server{
		Addr:              ":" + cfg.MetricsPort,
		Handler:           metricsMux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Printf("user metrics listening on %s", metricsServer.Addr)

		if err := metricsServer.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			log.Printf("metrics server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	log.Println("shutting down...")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := metricsServer.Shutdown(ctx); err != nil {
		log.Printf("metrics shutdown: %v", err)
	}

	grpcServer.GracefulStop()
}
