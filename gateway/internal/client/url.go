package client

import (
	"context"
	"time"

	urlv1 "github.com/nikivavlt/url-shortener/shared/pkg/proto/url/v1"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// URLClient provides access to the URL management gRPC service.
type URLClient struct {
	api     urlv1.URLServiceClient
	conn    *grpc.ClientConn
	timeout time.Duration
}

// DialURL establishes a connection to the URL service.
func DialURL(address string) (*URLClient, error) {
	conn, err := grpc.NewClient(
		address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	)
	if err != nil {
		return nil, err
	}

	return &URLClient{
		api:     urlv1.NewURLServiceClient(conn),
		conn:    conn,
		timeout: defaultTimeout,
	}, nil
}

// NewURL creates a URL client using an existing API client.
func NewURL(api urlv1.URLServiceClient) *URLClient {
	return &URLClient{
		api:     api,
		timeout: defaultTimeout,
	}
}

// Close closes the underlying gRPC connection.
func (c *URLClient) Close() error {
	if c.conn == nil {
		return nil
	}

	return c.conn.Close()
}

// CreateShortURL creates a shortened URL.
func (c *URLClient) CreateShortURL(
	ctx context.Context,
	request *urlv1.CreateShortURLRequest,
) (*urlv1.CreateShortURLResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	return c.api.CreateShortURL(ctx, request)
}

// ListUserURLs retrieves the URLs belonging to a user.
func (c *URLClient) ListUserURLs(
	ctx context.Context,
	request *urlv1.ListUserURLsRequest,
) (*urlv1.ListUserURLsResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	return c.api.ListUserURLs(ctx, request)
}

// DeleteURL deletes a shortened URL.
func (c *URLClient) DeleteURL(
	ctx context.Context,
	request *urlv1.DeleteURLRequest,
) (*urlv1.DeleteURLResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	return c.api.DeleteURL(ctx, request)
}

// Redirect resolves a shortened URL to its original destination.
func (c *URLClient) Redirect(
	ctx context.Context,
	request *urlv1.RedirectRequest,
) (*urlv1.RedirectResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	return c.api.Redirect(ctx, request)
}

func (c *URLClient) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, c.timeout)
}
