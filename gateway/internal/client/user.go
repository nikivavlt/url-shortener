package client

import (
	"context"
	"time"

	userv1 "github.com/nikivavlt/url-shortener/shared/pkg/proto/user/v1"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const defaultTimeout = 5 * time.Second

// UserClient provides access to the user management gRPC service.
type UserClient struct {
	api     userv1.UserServiceClient
	conn    *grpc.ClientConn
	timeout time.Duration
}

// DialUser establishes a connection to the user service.
func DialUser(address string) (*UserClient, error) {
	conn, err := grpc.NewClient(
		address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	)
	if err != nil {
		return nil, err
	}

	return &UserClient{
		api:     userv1.NewUserServiceClient(conn),
		conn:    conn,
		timeout: defaultTimeout,
	}, nil
}

// NewUser creates a user client using an existing API client.
func NewUser(api userv1.UserServiceClient) *UserClient {
	return &UserClient{
		api:     api,
		timeout: defaultTimeout,
	}
}

// Close closes the underlying gRPC connection.
func (c *UserClient) Close() error {
	if c.conn == nil {
		return nil
	}

	return c.conn.Close()
}

// Register registers a new user.
func (c *UserClient) Register(
	ctx context.Context,
	request *userv1.RegisterRequest,
) (*userv1.RegisterResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	return c.api.Register(ctx, request)
}

// Login authenticates a user.
func (c *UserClient) Login(
	ctx context.Context,
	request *userv1.LoginRequest,
) (*userv1.LoginResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	return c.api.Login(ctx, request)
}

// Logout logs out a user.
func (c *UserClient) Logout(
	ctx context.Context,
	request *userv1.LogoutRequest,
) (*userv1.LogoutResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	return c.api.Logout(ctx, request)
}

// ValidateSession validates a user's session.
func (c *UserClient) ValidateSession(
	ctx context.Context,
	request *userv1.ValidateSessionRequest,
) (*userv1.ValidateSessionResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	return c.api.ValidateSession(ctx, request)
}

// RefreshToken refreshes a user's authentication token.
func (c *UserClient) RefreshToken(
	ctx context.Context,
	request *userv1.RefreshTokenRequest,
) (*userv1.RefreshTokenResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	return c.api.RefreshToken(ctx, request)
}

func (c *UserClient) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, c.timeout)
}
