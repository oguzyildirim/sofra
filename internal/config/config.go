// Package config reads the program's settings from the environment.
package config

import (
	"fmt"
	"time"
)

// DefaultNow is the case's reference time: noon in Istanbul, so the date is
// the same in Istanbul and UTC.
const DefaultNow = "2026-08-20T12:00:00+03:00"

// DefaultModel is the Claude model used when SOFRA_MODEL is not set.
const DefaultModel = "claude-opus-5-5"

// Config holds the settings.
type Config struct {
	// Now is where the program clock starts. All time rules use it.
	Now    time.Time
	Model  string
	APIKey string
}

// Load reads SOFRA_NOW (RFC 3339), SOFRA_MODEL and ANTHROPIC_API_KEY.
// A missing API key is not an error here; only the Claude adapter needs it.
func Load(getenv func(string) string) (Config, error) {
	nowText := getenv("SOFRA_NOW")
	if nowText == "" {
		nowText = DefaultNow
	}
	now, err := time.Parse(time.RFC3339, nowText)
	if err != nil {
		return Config{}, fmt.Errorf("SOFRA_NOW must be an RFC 3339 time like %s: %w", DefaultNow, err)
	}
	model := getenv("SOFRA_MODEL")
	if model == "" {
		model = DefaultModel
	}
	return Config{Now: now, Model: model, APIKey: getenv("ANTHROPIC_API_KEY")}, nil
}
