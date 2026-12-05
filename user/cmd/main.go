package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	user_v1 "github.com/nikivavlt/url-shortener/shared/pkg/proto/user/v1"
	"github.com/nikivavlt/url-shortener/user/internal/auth"
	"github.com/nikivavlt/url-shortener/user/internal/cache"
	"github.com/nikivavlt/url-shortener/user/internal/config"
	"github.com/nikivavlt/url-shortener/user/internal/handler"
	"github.com/nikivavlt/url-shortener/user/internal/logging"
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
	slog.SetDefault(logging.New("user"))

	cfg, err := config.Load()
	if err != nil {
		fatal("config", err)
	}

	shutdownTracing, err := tracing.Init(context.Background(), "user")
	if err != nil {
		fatal("tracing", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := shutdownTracing(ctx); err != nil {
			slog.Error("tracing shutdown", "err", err)
		}
	}()

	if err := runMigrations(cfg.DatabaseURL); err != nil {
		fatal("migrations", err)
	}

	pool, err := postgre.NewPool(cfg.DatabaseURL)
	if err != nil {
		fatal("postgres", err)
	}
	defer pool.Close()

	rdb, err := redis.NewClient(cfg.RedisHost, cfg.RedisPort)
	if err != nil {
		fatal("redis", err)
	}
	defer func() {
		if cerr := rdb.Close(); cerr != nil {
			slog.Error("redis close", "err", cerr)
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
		fatal("listen", err)
	}
	go func() {
		slog.Info("user service listening", "addr", ":"+cfg.UserServicePort)
		if err := grpcServer.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			fatal("serve", err)
		}
	}()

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
	go func() {
		slog.Info("user metrics listening", "addr", metricsServer.Addr)

		if err := metricsServer.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			slog.Error("metrics server error", "err", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	slog.Info("shutting down")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := metricsServer.Shutdown(ctx); err != nil {
		slog.Error("metrics shutdown", "err", err)
	}

	grpcServer.GracefulStop()
}

// fatal logs err and exits. Like log.Fatal, it skips deferred calls.
func fatal(msg string, err error) {
	slog.Error(msg, "err", err)
	os.Exit(1)
}
