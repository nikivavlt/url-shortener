package client

import (
	"context"
	"time"

	analyticsv1 "github.com/nikivavlt/url-shortener/shared/pkg/proto/analytics/v1"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// AnalyticsClient provides access to the analytics gRPC service.
type AnalyticsClient struct {
	api     analyticsv1.AnalyticsServiceClient
	conn    *grpc.ClientConn
	timeout time.Duration
}

// DialAnalytics establishes a connection to the analytics service.
func DialAnalytics(address string) (*AnalyticsClient, error) {
	conn, err := grpc.NewClient(
		address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	)
	if err != nil {
		return nil, err
	}

	return &AnalyticsClient{
		api:     analyticsv1.NewAnalyticsServiceClient(conn),
		conn:    conn,
		timeout: defaultTimeout,
	}, nil
}

// NewAnalytics creates an analytics client using an existing API client.
func NewAnalytics(api analyticsv1.AnalyticsServiceClient) *AnalyticsClient {
	return &AnalyticsClient{
		api:     api,
		timeout: defaultTimeout,
	}
}

// Close closes the underlying gRPC connection.
func (c *AnalyticsClient) Close() error {
	if c.conn == nil {
		return nil
	}

	return c.conn.Close()
}

// GetAnalytics retrieves analytics data from the analytics service.
func (c *AnalyticsClient) GetAnalytics(
	ctx context.Context,
	request *analyticsv1.GetAnalyticsRequest,
) (*analyticsv1.GetAnalyticsResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	return c.api.GetAnalytics(ctx, request)
}
