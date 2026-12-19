// Package config reads the settings from the environment.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	AppPort string

	DBHost    string
	DBPort    string
	DBUser    string
	DBPass    string
	DBName    string
	DBSSLMode string

	KafkaBroker  string
	KafkaGroupID string

	APIKeys        []string // Empty disables the authentication.
	AllowedOrigins []string // "*" allows every origin.
	RateLimitRPS   int      // Requests per second of each IP. Zero disables the limit.
}

func Load() (Config, error) {
	rps, err := strconv.Atoi(getEnv("RATE_LIMIT_RPS", "60"))
	if err != nil || rps < 0 {
		return Config{}, fmt.Errorf("RATE_LIMIT_RPS must be a number from zero up, got %q", os.Getenv("RATE_LIMIT_RPS"))
	}

	return Config{
		AppPort:   getEnv("APP_PORT", "8000"),
		DBHost:    getEnv("DB_HOST", "localhost"),
		DBPort:    getEnv("DB_PORT", "5432"),
		DBUser:    getEnv("DB_USER", "pix"),
		DBPass:    getEnv("DB_PASSWORD", "pix"),
		DBName:    getEnv("DB_NAME", "pix"),
		DBSSLMode: getEnv("DB_SSLMODE", "disable"),

		KafkaBroker:  getEnv("KAFKA_BROKER", "localhost:9092"),
		KafkaGroupID: getEnv("KAFKA_GROUP_ID", "pix-consumer-group"),

		APIKeys:        splitList(getEnv("API_KEYS", "")),
		AllowedOrigins: splitList(getEnv("ALLOWED_ORIGINS", "*")),
		RateLimitRPS:   rps,
	}, nil
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// splitList reads values separated by commas.
func splitList(raw string) []string {
	var values []string
	for _, value := range strings.Split(raw, ",") {
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	return values
}
