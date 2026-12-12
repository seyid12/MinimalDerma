package config

import (
	"testing"
)

func TestLoad_ValidationAndDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://salon_app:secret@localhost:5432/salon_saas")
	t.Setenv("JWT_SECRET", "this-is-a-very-secure-jwt-secret-key-at-least-32-chars")
	t.Setenv("TOKEN_ENCRYPTION_KEY_HEX", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("expected default HTTPAddr :8080, got %s", cfg.HTTPAddr)
	}
	if len(cfg.TokenEncryptionKey) != 32 {
		t.Fatalf("expected 32-byte key, got %d", len(cfg.TokenEncryptionKey))
	}
	if cfg.ReminderPollInterval.Minutes() != 5 {
		t.Fatalf("expected default 5m reminder interval, got %v", cfg.ReminderPollInterval)
	}

	// Invalid encryption key length must fail.
	t.Setenv("TOKEN_ENCRYPTION_KEY_HEX", "deadbeef")
	if _, err := Load(); err == nil {
		t.Fatalf("expected error for invalid TOKEN_ENCRYPTION_KEY_HEX")
	}
}
