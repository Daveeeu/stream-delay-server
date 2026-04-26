package config

import (
	"log"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	AppAddr             string
	DatabasePath        string
	HLSRoot             string
	SRSAPIURL           string
	DefaultDelaySeconds int
	AdminEmail          string
	AdminPassword       string
	SessionKey          string
	PublicHTTPBaseURL   string
	PublicRTMPBaseURL   string
	EnablePublishHook   bool
}

func MustLoad() Config {
	cfg := Config{
		AppAddr:             getenv("APP_ADDR", ":8081"),
		DatabasePath:        getenv("DB_PATH", "/data/app.db"),
		HLSRoot:             getenv("HLS_ROOT", "/data/hls/live"),
		SRSAPIURL:           getenv("SRS_API_URL", "http://srs:1985"),
		DefaultDelaySeconds: getenvInt("DELAY_SECONDS", 300),
		AdminEmail:          getenv("ADMIN_EMAIL", "admin@example.com"),
		AdminPassword:       getenv("ADMIN_PASSWORD", "change-me-now"),
		SessionKey:          getenv("SESSION_KEY", "replace-this-session-key-with-32-bytes"),
		PublicHTTPBaseURL:   strings.TrimRight(getenv("PUBLIC_HTTP_BASE_URL", "http://localhost"), "/"),
		PublicRTMPBaseURL:   strings.TrimRight(getenv("PUBLIC_RTMP_BASE_URL", "rtmp://localhost/live"), "/"),
		EnablePublishHook:   getenvBool("ENABLE_PUBLISH_HOOK", false),
	}

	if len(cfg.SessionKey) < 32 {
		log.Fatal("SESSION_KEY must be at least 32 characters")
	}

	return cfg
}

func getenv(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func getenvInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	parsed, err := strconv.Atoi(value)
	if err != nil {
		log.Fatalf("%s must be an integer: %v", key, err)
	}
	return parsed
}

func getenvBool(key string, fallback bool) bool {
	value := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if value == "" {
		return fallback
	}
	return value == "1" || value == "true" || value == "yes" || value == "on"
}
