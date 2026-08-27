// Package config loads environment-driven configuration with sane defaults.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds all tunable settings for the telemetry router.
type Config struct {
	Port               int
	DBPath             string
	EventStreamDir     string
	ExpireWindow       time.Duration
	OfflineWindow      time.Duration
	StreamCriticalFile string
	ReadHeaderTimeout  time.Duration
	ReadTimeout        time.Duration
	WriteTimeout       time.Duration
	IdleTimeout        time.Duration
}

// Defaults applied when environment variables are absent.
const (
	DefaultPort             = 8080
	DefaultDBPath           = "data/telemetry.db"
	DefaultEventStreamDir   = "data/streams"
	DefaultExpireSeconds    = 300
	DefaultOfflineSeconds   = 3600
	DefaultCriticalFile     = "critical.log"
	DefaultReadHeaderSecond = 5
	DefaultReadSecond       = 10
	DefaultWriteSecond      = 10
	DefaultIdleSecond       = 60
)

// Load reads the environment and returns a fully populated Config.
func Load() Config {
	return Config{
		Port:               getInt("TELEMETRY_PORT", DefaultPort),
		DBPath:             getString("TELEMETRY_DB_PATH", DefaultDBPath),
		EventStreamDir:     getString("TELEMETRY_STREAM_DIR", DefaultEventStreamDir),
		ExpireWindow:       time.Duration(getInt("TELEMETRY_EXPIRE_SECONDS", DefaultExpireSeconds)) * time.Second,
		OfflineWindow:      time.Duration(getInt("TELEMETRY_OFFLINE_SECONDS", DefaultOfflineSeconds)) * time.Second,
		StreamCriticalFile: getString("TELEMETRY_CRITICAL_FILE", DefaultCriticalFile),
		ReadHeaderTimeout:  time.Duration(getInt("TELEMETRY_READ_HEADER_SECONDS", DefaultReadHeaderSecond)) * time.Second,
		ReadTimeout:        time.Duration(getInt("TELEMETRY_READ_SECONDS", DefaultReadSecond)) * time.Second,
		WriteTimeout:       time.Duration(getInt("TELEMETRY_WRITE_SECONDS", DefaultWriteSecond)) * time.Second,
		IdleTimeout:        time.Duration(getInt("TELEMETRY_IDLE_SECONDS", DefaultIdleSecond)) * time.Second,
	}
}

// Validate checks that the loaded configuration is internally consistent. It
// returns an error for the first problem found so main can fail fast before
// opening any resources.
func (c Config) Validate() error {
	if c.Port < 1 || c.Port > 65535 {
		return errf("port %d out of range 1..65535", c.Port)
	}
	if c.DBPath == "" {
		return errf("db path must not be empty")
	}
	if c.EventStreamDir == "" {
		return errf("event stream dir must not be empty")
	}
	if c.ExpireWindow <= 0 {
		return errf("expire window must be positive")
	}
	if c.OfflineWindow <= 0 {
		return errf("offline window must be positive")
	}
	if c.StreamCriticalFile == "" {
		return errf("critical stream file must not be empty")
	}
	return nil
}

// ListenAddr returns the ":port" address for the HTTP server.
func (c Config) ListenAddr() string {
	return ":" + strconv.Itoa(c.Port)
}

func getString(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// errf builds a configuration validation error with a formatted message.
func errf(format string, args ...any) error {
	return errors.New("config: " + fmt.Sprintf(format, args...))
}

func getInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}
