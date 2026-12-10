package config

import (
	"errors"
	"testing"
)

func TestValidateAPIRequiresKey(t *testing.T) {
	for _, key := range []string{"", "   "} {
		if err := (Config{APIKey: key}).ValidateAPI(); !errors.Is(err, ErrMissingAPIKey) {
			t.Fatalf("key %q: expected ErrMissingAPIKey, got %v", key, err)
		}
	}
}

func TestValidateAPIAcceptsKey(t *testing.T) {
	if err := (Config{APIKey: "dev-api-key"}).ValidateAPI(); err != nil {
		t.Fatalf("expected valid config, got %v", err)
	}
}

func TestLoadTrimsAPIKey(t *testing.T) {
	t.Setenv("API_KEY", " dev-api-key\r\n")
	if got := Load().APIKey; got != "dev-api-key" {
		t.Fatalf("expected trimmed key, got %q", got)
	}
}

func TestLoadHasNoAPIKeyFallback(t *testing.T) {
	t.Setenv("API_KEY", "")
	if got := Load().APIKey; got != "" {
		t.Fatalf("expected no fallback key, got %q", got)
	}
}
