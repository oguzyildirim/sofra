package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/oguzyildirim/sofra/internal/config"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := config.Load(env(nil))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := time.Date(2026, 8, 20, 12, 0, 0, 0, time.FixedZone("", 3*60*60))
	if !cfg.Now.Equal(want) {
		t.Errorf("Now = %v, want %v", cfg.Now, want)
	}
	if _, off := cfg.Now.Zone(); off != 3*60*60 {
		t.Errorf("Now offset = %d, want +03:00", off)
	}
	if cfg.Model != "claude-opus-5-5" || cfg.APIKey != "" {
		t.Errorf("cfg = model %q, key set %v", cfg.Model, cfg.APIKey != "")
	}
}

func TestLoadFromEnvironment(t *testing.T) {
	t.Parallel()
	cfg, err := config.Load(env(map[string]string{
		"SOFRA_NOW":         "2026-08-21T09:30:00+03:00",
		"SOFRA_MODEL":       "claude-sonnet-5-5",
		"ANTHROPIC_API_KEY": "test-key",
	}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Now.Format(time.RFC3339) != "2026-08-21T09:30:00+03:00" || cfg.Model != "claude-sonnet-5-5" || cfg.APIKey != "test-key" {
		t.Errorf("cfg = %v %q", cfg.Now, cfg.Model)
	}
}

func TestLoadRejectsBadNow(t *testing.T) {
	t.Parallel()
	_, err := config.Load(env(map[string]string{"SOFRA_NOW": "2026-08-20"}))
	if err == nil || !strings.Contains(err.Error(), "SOFRA_NOW") {
		t.Errorf("Load() error = %v, want an error naming SOFRA_NOW", err)
	}
}
