package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

// Config holds the URL service configuration.
type Config struct {
	MongoURI        string
	MongoDB         string
	RedisAddr       string
	UserServiceAddr string
	GRPCPort        string
	ShortURLBase    string
	KafkaBrokers    []string
	MetricsPort     string
}

// Load reads the configuration from the environment and url/.env, failing if any required variable is missing.
func Load() (*Config, error) {
	if err := godotenv.Load("url/.env"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("load .env: %w", err)
	}

	var missing []string
	get := func(key string) string {
		v := os.Getenv(key)
		if v == "" {
			missing = append(missing, key)
		}
		return v
	}

	cfg := &Config{
		MongoURI:        get("MONGO_URI"),
		MongoDB:         get("MONGO_DB"),
		UserServiceAddr: get("USER_SERVICE_ADDR"),
		GRPCPort:        get("URL_SERVICE_PORT"),
		ShortURLBase:    get("SHORT_URL_BASE"),
		KafkaBrokers:    splitBrokers(get("KAFKA_BROKERS")),
		MetricsPort:     get("METRICS_PORT"),
	}
	redisHost, redisPort := get("REDIS_HOST"), get("REDIS_PORT")

	if len(missing) > 0 {
		return nil, fmt.Errorf("required environment variables are not set: %v", missing)
	}

	cfg.RedisAddr = net.JoinHostPort(redisHost, redisPort)
	return cfg, nil
}

func splitBrokers(value string) []string {
	brokers := strings.Split(value, ",")
	for i := range brokers {
		brokers[i] = strings.TrimSpace(brokers[i])
	}
	return brokers
}
