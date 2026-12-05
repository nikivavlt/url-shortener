package metrics

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

// KafkaMessagesConsumedTotal counts click events consumed from Kafka.
var KafkaMessagesConsumedTotal = prometheus.NewCounter(
	prometheus.CounterOpts{
		Name: "kafka_messages_consumed_total",
		Help: "Total number of Kafka messages successfully consumed.",
	},
)

// ClickHouseBatchInsertDuration measures how long batch inserts into ClickHouse take.
var ClickHouseBatchInsertDuration = prometheus.NewHistogram(
	prometheus.HistogramOpts{
		Name: "clickhouse_batch_insert_duration_seconds",
		Help: "ClickHouse batch insert duration in seconds.",
	},
)

// GRPCRequestsTotal counts gRPC requests by method and status code.
var GRPCRequestsTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "grpc_requests_total",
		Help: "Total number of gRPC requests.",
	},
	[]string{"method", "status"},
)

// GRPCRequestDuration measures gRPC request latency by method and status code.
var GRPCRequestDuration = prometheus.NewHistogramVec(
	prometheus.HistogramOpts{
		Name: "grpc_request_duration_seconds",
		Help: "gRPC request duration in seconds.",
	},
	[]string{"method", "status"},
)

func init() {
	prometheus.MustRegister(
		KafkaMessagesConsumedTotal,
		ClickHouseBatchInsertDuration,
		GRPCRequestsTotal,
		GRPCRequestDuration,
	)
}

// UnaryServerInterceptor records request count and duration metrics for each unary gRPC call.
func UnaryServerInterceptor(
	ctx context.Context,
	req any,
	info *grpc.UnaryServerInfo,
	handler grpc.UnaryHandler,
) (any, error) {
	started := time.Now()

	resp, err := handler(ctx, req)

	code := status.Code(err).String()
	GRPCRequestsTotal.WithLabelValues(info.FullMethod, code).Inc()
	GRPCRequestDuration.WithLabelValues(info.FullMethod, code).
		Observe(time.Since(started).Seconds())

	return resp, err
}
