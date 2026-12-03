package metrics

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
)

var GRPCRequestsTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "grpc_requests_total",
		Help: "Total number of gRPC requests.",
	},
	[]string{"method", "status"},
)

var GRPCRequestDuration = prometheus.NewHistogramVec(
	prometheus.HistogramOpts{
		Name: "grpc_request_duration_seconds",
		Help: "gRPC request duration in seconds.",
	},
	[]string{"method", "status"},
)

var UserRegistrationsTotal = prometheus.NewCounter(
	prometheus.CounterOpts{
		Name: "user_registrations_total",
		Help: "Total number of successfully registered users.",
	},
)

var LoginAttemptsTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "login_attempts_total",
		Help: "Total number of login attempts.",
	},
	[]string{"result"},
)

func init() {
	prometheus.MustRegister(
		GRPCRequestsTotal,
		GRPCRequestDuration,
		UserRegistrationsTotal,
		LoginAttemptsTotal,
	)
}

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
	GRPCRequestDuration.WithLabelValues(info.FullMethod, code).Observe(time.Since(started).Seconds())

	return resp, err
}
