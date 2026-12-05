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

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/reflection"

	urlv1 "github.com/nikivavlt/url-shortener/shared/pkg/proto/url/v1"
	userv1 "github.com/nikivavlt/url-shortener/shared/pkg/proto/user/v1"

	"github.com/nikivavlt/url-shortener/url/internal/broker"
	"github.com/nikivavlt/url-shortener/url/internal/cache"
	"github.com/nikivavlt/url-shortener/url/internal/client"
	"github.com/nikivavlt/url-shortener/url/internal/config"
	"github.com/nikivavlt/url-shortener/url/internal/handler"
	"github.com/nikivavlt/url-shortener/url/internal/logging"
	"github.com/nikivavlt/url-shortener/url/internal/metrics"
	"github.com/nikivavlt/url-shortener/url/internal/repository"
	"github.com/nikivavlt/url-shortener/url/internal/service"
	"github.com/nikivavlt/url-shortener/url/internal/tracing"
)

const shutdownTimeout = 10 * time.Second

const linkCollectionName = "links"
const quotaCollectionName = "user_quotas"

func main() {
	slog.SetDefault(logging.New("url"))

	cfg, err := config.Load()
	if err != nil {
		fatal("config", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTracing, err := tracing.Init(ctx, "url")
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

	// MongoDB
	mongoClient, err := mongo.Connect(options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		fatal("mongo connect", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		_ = mongoClient.Disconnect(ctx)
	}()

	if err := mongoClient.Ping(ctx, nil); err != nil {
		fatal("mongo ping", err)
	}

	db := mongoClient.Database(cfg.MongoDB)
	if err := initDB(ctx, db, linkCollectionName, quotaCollectionName); err != nil {
		fatal("migrations", err)
	}

	// Redis
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	defer func() {
		if err := rdb.Close(); err != nil {
			slog.Error("failed to close redis client", "err", err)
		}
	}()

	if err := rdb.Ping(ctx).Err(); err != nil {
		fatal("redis ping", err)
	}

	// Kafka
	writer := &kafka.Writer{
		Addr:                   kafka.TCP(cfg.KafkaBrokers...),
		Topic:                  "click_events",
		AllowAutoTopicCreation: true,
	}
	defer func() {
		if err := writer.Close(); err != nil {
			slog.Error("failed to close kafka writer", "err", err)
		}
	}()

	// User service
	userConn, err := grpc.NewClient(
		cfg.UserServiceAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	)
	if err != nil {
		fatal("user service client", err)
	}
	defer func() {
		if err := userConn.Close(); err != nil {
			slog.Error("failed to close user client", "err", err)
		}
	}()

	// Dependencies
	repo := repository.New(db.Collection(linkCollectionName), db.Collection(quotaCollectionName))
	redisCache := cache.New(rdb)
	users := client.New(userv1.NewUserServiceClient(userConn))
	clickBroker := broker.New(writer)
	svc := service.New(repo, redisCache, users, clickBroker, cfg.ShortURLBase)
	h := handler.New(svc)

	// gRPC
	grpcServer := grpc.NewServer(
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.UnaryInterceptor(metrics.UnaryServerInterceptor),
	)

	urlv1.RegisterURLServiceServer(grpcServer, h)
	reflection.Register(grpcServer)

	lis, err := net.Listen("tcp", ":"+cfg.GRPCPort)
	if err != nil {
		fatal("listen", err)
	}

	go func() {
		slog.Info("url service listening", "addr", ":"+cfg.GRPCPort)

		if err := grpcServer.Serve(lis); err != nil &&
			!errors.Is(err, grpc.ErrServerStopped) {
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
		slog.Info("url metrics listening", "addr", metricsServer.Addr)
		if err := metricsServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("metrics server error", "err", err)
		}
	}()

	<-ctx.Done()

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := metricsServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("metrics shutdown", "err", err)
	}

	done := make(chan struct{})
	go func() {
		grpcServer.GracefulStop()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(shutdownTimeout):
		slog.Warn("graceful shutdown timed out")
		grpcServer.Stop()
	}
}

// fatal logs err and exits. Like log.Fatal, it skips deferred calls.
func fatal(msg string, err error) {
	slog.Error(msg, "err", err)
	os.Exit(1)
}
