package config

import (
	"os"
	"strconv"
	"time"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Port             string
	DBPath           string
	StaticDir        string
	SessionCookie    string
	SessionTTL       time.Duration
	CookieSecure     bool
	WebAuthnRPID     string
	WebAuthnRPName   string
	WebAuthnOrigin   string
	SchedulerInterval time.Duration
	LLMBaseURL       string
	LLMAPIKey        string
	LLMModel         string
}

// Load reads configuration from environment variables with sensible self-hosted defaults.
func Load() Config {
	return Config{
		Port:              getEnv("PORT", "8080"),
		DBPath:            getEnv("DB_PATH", "./data/medtracker.db"),
		StaticDir:         getEnv("STATIC_DIR", "./frontend/dist"),
		SessionCookie:     getEnv("SESSION_COOKIE_NAME", "medtracker_session"),
		SessionTTL:        time.Duration(getEnvInt("SESSION_TTL_HOURS", 24*30)) * time.Hour,
		CookieSecure:      getEnvBool("COOKIE_SECURE", false),
		WebAuthnRPID:      getEnv("WEBAUTHN_RP_ID", "localhost"),
		WebAuthnRPName:    getEnv("WEBAUTHN_RP_NAME", "Medicine Tracker"),
		WebAuthnOrigin:    getEnv("WEBAUTHN_ORIGIN", "http://localhost:8080"),
		SchedulerInterval: time.Duration(getEnvInt("SCHEDULER_INTERVAL_MINUTES", 60)) * time.Minute,
		LLMBaseURL:        getEnv("LLM_BASE_URL", ""),
		LLMAPIKey:         getEnv("LLM_API_KEY", ""),
		LLMModel:          getEnv("LLM_MODEL", ""),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	if v := os.Getenv(key); v != "" {
		if parsed, err := strconv.ParseBool(v); err == nil {
			return parsed
		}
	}
	return fallback
}
