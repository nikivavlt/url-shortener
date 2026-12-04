package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/joho/godotenv"
)

// Config holds the application configuration loaded from environment variables.
type Config struct {
	DatabaseURL     string
	RedisHost       string
	RedisPort       string
	JWTSecret       string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	UserServicePort string
	MetricsPort     string
}

// Load loads the application configuration from the .env file and environment variables.
func Load() (*Config, error) {
	if err := godotenv.Load("user/.env"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("load .env: %w", err)
	}

	databaseURL, err := envString("DATABASE_URL")
	if err != nil {
		return nil, err
	}

	redisHost, err := envString("REDIS_HOST")
	if err != nil {
		return nil, err
	}

	redisPort, err := envString("REDIS_PORT")
	if err != nil {
		return nil, err
	}

	jwtSecret, err := envString("JWT_SECRET")
	if err != nil {
		return nil, err
	}

	accessTokenTTL, err := envDuration("ACCESS_TOKEN_TTL")
	if err != nil {
		return nil, err
	}

	refreshTokenTTL, err := envDuration("REFRESH_TOKEN_TTL")
	if err != nil {
		return nil, err
	}

	userServicePort, err := envString("USER_SERVICE_PORT")
	if err != nil {
		return nil, err
	}

	metricsPort, err := envString("METRICS_PORT")
	if err != nil {
		return nil, err
	}

	return &Config{
		DatabaseURL:     databaseURL,
		RedisHost:       redisHost,
		RedisPort:       redisPort,
		JWTSecret:       jwtSecret,
		AccessTokenTTL:  accessTokenTTL,
		RefreshTokenTTL: refreshTokenTTL,
		UserServicePort: userServicePort,
		MetricsPort:     metricsPort,
	}, nil
}

func envString(key string) (string, error) {
	value := os.Getenv(key)
	if value == "" {
		return "", fmt.Errorf("environment variable %q is required", key)
	}

	return value, nil
}

func envDuration(key string) (time.Duration, error) {
	value := os.Getenv(key)
	if value == "" {
		return 0, fmt.Errorf("environment variable %q is required", key)
	}

	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("environment variable %q has invalid duration %q: %w", key, value, err)
	}

	return parsed, nil
}
