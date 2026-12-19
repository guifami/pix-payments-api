package config_test

import (
	"slices"
	"testing"

	"github.com/guifami/pix-payments-api/internal/infrastructure/config"
)

func TestLoad(t *testing.T) {
	t.Setenv("API_KEYS", " one , two,,")
	t.Setenv("RATE_LIMIT_RPS", "10")
	t.Setenv("DB_HOST", "postgres")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.APIKeys, []string{"one", "two"}) || cfg.RateLimitRPS != 10 || cfg.DBHost != "postgres" || cfg.AppPort != "8000" {
		t.Errorf("config = %+v", cfg)
	}
}

func TestLoadRefusesAnInvalidLimit(t *testing.T) {
	for _, value := range []string{"many", "-1"} {
		t.Setenv("RATE_LIMIT_RPS", value)
		if _, err := config.Load(); err == nil {
			t.Errorf("%q was accepted", value)
		}
	}
}
