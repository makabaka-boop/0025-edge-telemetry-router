package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("TELEMETRY_PORT", "")
	t.Setenv("TELEMETRY_DB_PATH", "")
	c := Load()
	if c.Port != DefaultPort {
		t.Fatalf("port = %d, want %d", c.Port, DefaultPort)
	}
	if c.DBPath != DefaultDBPath {
		t.Fatalf("db path = %q", c.DBPath)
	}
	if c.ExpireWindow != 300*time.Second {
		t.Fatalf("expire window = %v", c.ExpireWindow)
	}
}

func TestValidateOK(t *testing.T) {
	c := Load()
	if err := c.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestValidateBadPort(t *testing.T) {
	c := Load()
	c.Port = 0
	if err := c.Validate(); err == nil {
		t.Fatal("expected error for port 0")
	}
	c.Port = 70000
	if err := c.Validate(); err == nil {
		t.Fatal("expected error for port 70000")
	}
}

func TestValidateEmptyPaths(t *testing.T) {
	c := Load()
	c.DBPath = ""
	if err := c.Validate(); err == nil {
		t.Fatal("expected error for empty db path")
	}
	c = Load()
	c.EventStreamDir = ""
	if err := c.Validate(); err == nil {
		t.Fatal("expected error for empty stream dir")
	}
}

func TestValidateNonPositiveWindows(t *testing.T) {
	c := Load()
	c.ExpireWindow = 0
	if err := c.Validate(); err == nil {
		t.Fatal("expected error for zero expire window")
	}
}
