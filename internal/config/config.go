package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime settings for the HTTP API and background workers.
type Config struct {
	AppEnv                  string
	HTTPAddr                string
	LogLevel                slog.Level
	ShutdownTimeout         time.Duration
	MetricsToken            string
	EnableDocs              bool
	AllowPublicRegistration bool
	RegistrationInviteCode  string
	SuperAdminKey           string
	CookieSecure            bool

	RateLimitRPS       float64
	RateLimitBurst     int
	AuthRateLimitRPS   float64
	AuthRateLimitBurst int
	TrustedProxies     []string

	DatabaseURL          string
	MigrationDatabaseURL string
	RunMigrations        bool
	DBMaxConns           int32
	DBMinConns           int32
	DBMaxConnLifetime    time.Duration
	DBMaxConnIdleTime    time.Duration

	JWTSecret          string
	JWTTTL             time.Duration
	TokenEncryptionKey []byte

	WhatsAppAPIBaseURL         string
	WhatsAppAPIVersion         string
	WhatsAppWebhookVerifyToken string
	WhatsAppAppSecret          string
	WhatsAppTemplateName       string
	WhatsAppTemplateLang       string
	WhatsAppHTTPTimeout        time.Duration

	EmailProvider     string // "smtp", "rest", or "noop"
	EmailFromName     string
	EmailFromAddress  string
	SMTPHost          string
	SMTPPort          int
	SMTPUsername      string
	SMTPPassword      string
	SMTPUseTLS        bool
	EmailRESTEndpoint string
	EmailRESTAPIKey   string

	WorkerConcurrency    int
	WorkerPollInterval   time.Duration
	WorkerLockTimeout    time.Duration
	ReminderPollInterval time.Duration
}

// Load reads configuration from environment variables and validates required values.
func Load() (*Config, error) {
	appEnv := getEnv("APP_ENV", "development")
	isProd := strings.EqualFold(appEnv, "production")

	cfg := &Config{
		AppEnv:                  appEnv,
		HTTPAddr:                getEnv("HTTP_ADDR", ":8080"),
		LogLevel:                parseLogLevel(getEnv("LOG_LEVEL", "info")),
		ShutdownTimeout:         getDuration("SHUTDOWN_TIMEOUT", 15*time.Second),
		MetricsToken:            strings.TrimSpace(os.Getenv("METRICS_TOKEN")),
		EnableDocs:              getBool("ENABLE_DOCS", !isProd),
		AllowPublicRegistration: getBool("ALLOW_PUBLIC_REGISTRATION", !isProd),
		RegistrationInviteCode:  strings.TrimSpace(os.Getenv("REGISTRATION_INVITE_CODE")),
		SuperAdminKey:           strings.TrimSpace(os.Getenv("SUPER_ADMIN_KEY")),
		CookieSecure:            getBool("COOKIE_SECURE", isProd),

		RateLimitRPS:       getFloat("RATE_LIMIT_RPS", 20),
		RateLimitBurst:     getInt("RATE_LIMIT_BURST", 40),
		AuthRateLimitRPS:   getFloat("AUTH_RATE_LIMIT_RPS", 0.5),
		AuthRateLimitBurst: getInt("AUTH_RATE_LIMIT_BURST", 15),
		TrustedProxies:     getCSV("TRUSTED_PROXIES"),

		DatabaseURL:          os.Getenv("DATABASE_URL"),
		MigrationDatabaseURL: os.Getenv("MIGRATION_DATABASE_URL"),
		RunMigrations:        getBool("RUN_MIGRATIONS", false),
		DBMaxConns:           int32(getInt("DB_MAX_CONNS", 20)),
		DBMinConns:           int32(getInt("DB_MIN_CONNS", 2)),
		DBMaxConnLifetime:    getDuration("DB_MAX_CONN_LIFETIME", 30*time.Minute),
		DBMaxConnIdleTime:    getDuration("DB_MAX_CONN_IDLE_TIME", 5*time.Minute),

		JWTSecret: os.Getenv("JWT_SECRET"),
		JWTTTL:    getDuration("JWT_TTL", 24*time.Hour),

		WhatsAppAPIBaseURL:         strings.TrimRight(getEnv("WHATSAPP_API_BASE_URL", "https://graph.facebook.com"), "/"),
		WhatsAppAPIVersion:         getEnv("WHATSAPP_API_VERSION", "v22.0"),
		WhatsAppWebhookVerifyToken: os.Getenv("WHATSAPP_WEBHOOK_VERIFY_TOKEN"),
		WhatsAppAppSecret:          os.Getenv("WHATSAPP_APP_SECRET"),
		WhatsAppTemplateName:       getEnv("WHATSAPP_TEMPLATE_NAME", "appointment_reminder_tr"),
		WhatsAppTemplateLang:       getEnv("WHATSAPP_TEMPLATE_LANG", "tr"),
		WhatsAppHTTPTimeout:        getDuration("WHATSAPP_HTTP_TIMEOUT", 15*time.Second),

		EmailProvider:     strings.ToLower(getEnv("EMAIL_PROVIDER", "smtp")),
		EmailFromName:     getEnv("EMAIL_FROM_NAME", "Salon Randevu Sistemi"),
		EmailFromAddress:  getEnv("EMAIL_FROM_ADDRESS", "bildirim@salon-saas.example.com"),
		SMTPHost:          getEnv("SMTP_HOST", "localhost"),
		SMTPPort:          getInt("SMTP_PORT", 1025),
		SMTPUsername:      os.Getenv("SMTP_USERNAME"),
		SMTPPassword:      os.Getenv("SMTP_PASSWORD"),
		SMTPUseTLS:        getBool("SMTP_USE_TLS", false),
		EmailRESTEndpoint: os.Getenv("EMAIL_REST_ENDPOINT"),
		EmailRESTAPIKey:   os.Getenv("EMAIL_REST_API_KEY"),

		WorkerConcurrency:    getInt("WORKER_CONCURRENCY", 4),
		WorkerPollInterval:   getDuration("WORKER_POLL_INTERVAL", 2*time.Second),
		WorkerLockTimeout:    getDuration("WORKER_LOCK_TIMEOUT", 5*time.Minute),
		ReminderPollInterval: getDuration("REMINDER_POLL_INTERVAL", 5*time.Minute),
	}

	if cfg.DatabaseURL == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	if len(cfg.JWTSecret) < 32 {
		return nil, errors.New("JWT_SECRET must be at least 32 characters")
	}

	encKeyHex := strings.TrimSpace(os.Getenv("TOKEN_ENCRYPTION_KEY_HEX"))
	if encKeyHex == "" {
		return nil, errors.New("TOKEN_ENCRYPTION_KEY_HEX is required (64 hex chars / 32 bytes)")
	}
	encKey, err := hex.DecodeString(encKeyHex)
	if err != nil || len(encKey) != 32 {
		return nil, fmt.Errorf("TOKEN_ENCRYPTION_KEY_HEX must decode to exactly 32 bytes (got %d)", len(encKey))
	}
	cfg.TokenEncryptionKey = encKey

	if cfg.WorkerConcurrency < 1 {
		cfg.WorkerConcurrency = 1
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getCSV(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func getInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getFloat(key string, fallback float64) float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return f
}

func getBool(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func getDuration(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func parseLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
