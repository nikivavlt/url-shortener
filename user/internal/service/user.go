package service

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
)

var (
	// ErrEmailExists indicates that the email is already registered.
	ErrEmailExists = errors.New("email already exists")

	// ErrInvalidEmail indicates that the provided email address is invalid.
	ErrInvalidEmail = errors.New("invalid email")

	// ErrPasswordTooShort indicates that the password does not meet the minimum length.
	ErrPasswordTooShort = errors.New("password too short")

	// ErrUserNotFound indicates that the requested user does not exist.
	ErrUserNotFound = errors.New("user not found")

	// ErrInvalidCredentials indicates that the provided login credentials are invalid.
	ErrInvalidCredentials = errors.New("invalid credentials")

	// ErrUnauthenticated indicates that the user is not authenticated.
	ErrUnauthenticated = errors.New("unauthenticated")
)

const minPasswordLength = 8

// UserRepository defines the persistence operations required by UserService.
type UserRepository interface {
	Create(ctx context.Context, email, passwordHash string) (string, error)
	FindByEmail(ctx context.Context, email string) (userID, passwordHash string, err error)
	CreateSession(ctx context.Context, userID string, expiresAt time.Time) (string, error)
	GetActiveSessionUserID(ctx context.Context, sid string) (string, error)
	RevokeSession(ctx context.Context, sid string) error
	GetSubscriptionLimit(ctx context.Context, userID string) (int32, error)
}

// Cache defines the session caching operations required by UserService.
type Cache interface {
	SetSession(ctx context.Context, sid, userID string, ttl time.Duration) error
	GetSession(ctx context.Context, sid string) (string, error)
	DelSession(ctx context.Context, sid string) error
}

// TokenType represents the type of authentication token.
type TokenType string

const (
	// TokenTypeAccess represents an access token.
	TokenTypeAccess TokenType = "accessToken"

	// TokenTypeRefresh represents a refresh token.
	TokenTypeRefresh TokenType = "refreshToken"
)

// Auth defines the authentication and token operations required by UserService.
type Auth interface {
	HashPassword(password string) (string, error)
	ComparePassword(hash, password string) error
	Sign(userID, sid string, tokenType TokenType) (string, error)
	Parse(token string, tokenType TokenType) (userID, sid string, err error)
}

// UserService provides user registration, authentication, and session management.
type UserService struct {
	userRepository UserRepository
	cache          Cache
	auth           Auth
	accessTTL      time.Duration
	refreshTTL     time.Duration
}

// New creates a new UserService with the provided dependencies and token lifetimes.
func New(repo UserRepository, cache Cache, auth Auth, accessTTL, refreshTTL time.Duration) *UserService {
	return &UserService{
		userRepository: repo,
		cache:          cache,
		auth:           auth,
		accessTTL:      accessTTL,
		refreshTTL:     refreshTTL,
	}
}

// Register creates a new user account using the provided email and password.
func (s *UserService) Register(ctx context.Context, email, password string) (string, error) {
	email = normalizeEmail(email)
	if !validEmail(email) {
		return "", ErrInvalidEmail
	}

	if len(password) < minPasswordLength {
		return "", ErrPasswordTooShort
	}

	hash, err := s.auth.HashPassword(password)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}

	userID, err := s.userRepository.Create(ctx, email, hash)
	if err != nil {
		return "", err
	}

	return userID, nil
}

// Login authenticates a user and returns access and refresh tokens.
func (s *UserService) Login(ctx context.Context, email, password string) (accessToken, refreshToken string, err error) {
	email = normalizeEmail(email)
	if !validEmail(email) {
		return "", "", ErrInvalidCredentials
	}

	if len(password) < minPasswordLength {
		return "", "", ErrInvalidCredentials
	}

	userID, hash, err := s.userRepository.FindByEmail(ctx, email)
	if err != nil {
		return "", "", err
	}

	if err := s.auth.ComparePassword(hash, password); err != nil {
		return "", "", ErrInvalidCredentials
	}

	expiresAt := time.Now().Add(s.refreshTTL)
	sid, err := s.userRepository.CreateSession(ctx, userID, expiresAt)
	if err != nil {
		return "", "", fmt.Errorf("create session: %w", err)
	}

	accessToken, err = s.auth.Sign(userID, sid, TokenTypeAccess)
	if err != nil {
		return "", "", fmt.Errorf("sign access: %w", err)
	}

	refreshToken, err = s.auth.Sign(userID, sid, TokenTypeRefresh)
	if err != nil {
		return "", "", fmt.Errorf("sign refresh: %w", err)
	}

	_ = s.cache.SetSession(ctx, sid, userID, s.accessTTL)

	return accessToken, refreshToken, nil
}

// Logout revokes the user's session.
func (s *UserService) Logout(ctx context.Context, sid string) error {
	if err := s.userRepository.RevokeSession(ctx, sid); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}

	_ = s.cache.DelSession(ctx, sid)

	return nil
}

// ValidateSession validates an access token and returns the associated user ID and session ID.
func (s *UserService) ValidateSession(ctx context.Context, accessToken string) (userID, sid string, err error) {
	_, sid, err = s.auth.Parse(accessToken, TokenTypeAccess)
	if err != nil {
		return "", "", ErrUnauthenticated
	}

	userID, err = s.getActiveSessionUserID(ctx, sid)
	if err != nil {
		return "", "", err
	}

	return userID, sid, nil
}

// RefreshToken generates a new access token using a valid refresh token.
func (s *UserService) RefreshToken(ctx context.Context, refreshToken string) (string, error) {
	_, sid, err := s.auth.Parse(refreshToken, TokenTypeRefresh)
	if err != nil {
		return "", ErrUnauthenticated
	}

	userID, err := s.getActiveSessionUserID(ctx, sid)
	if err != nil {
		return "", err
	}

	accessToken, err := s.auth.Sign(userID, sid, TokenTypeAccess)
	if err != nil {
		return "", fmt.Errorf("sign access: %w", err)
	}

	_ = s.cache.SetSession(ctx, sid, userID, s.accessTTL)

	return accessToken, nil
}

// GetLimit returns the subscription limit for the specified user.
func (s *UserService) GetLimit(ctx context.Context, userID string) (int32, error) {
	limit, err := s.userRepository.GetSubscriptionLimit(ctx, userID)
	if err != nil {
		return 0, err
	}

	return limit, nil
}

func (s *UserService) getActiveSessionUserID(ctx context.Context, sid string) (string, error) {
	if cached, cErr := s.cache.GetSession(ctx, sid); cErr == nil && cached != "" {
		return cached, nil
	}

	userID, err := s.userRepository.GetActiveSessionUserID(ctx, sid)
	if errors.Is(err, ErrUnauthenticated) {
		return "", ErrUnauthenticated
	}

	if err != nil {
		return "", fmt.Errorf("check session: %w", err)
	}

	_ = s.cache.SetSession(ctx, sid, userID, s.accessTTL)

	return userID, nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validEmail(email string) bool {
	_, err := mail.ParseAddress(email)
	return err == nil
}
