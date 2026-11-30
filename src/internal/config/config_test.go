package config

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func env(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

var defaults = Config{Port: 8000, DataDir: "data", SyncInterval: 24 * time.Hour, UpstreamURL: "https://upstream", UserAgent: "anusic"}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(nil), defaults)
	if err != nil {
		t.Fatal(err)
	}

	want := defaults
	want.StaleAfter = 48 * time.Hour // Twice the sync interval.
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}

	if got := cfg.SnapshotPath(); got != filepath.Join("data", "catalog.json") {
		t.Errorf("SnapshotPath = %q", got)
	}
	if got := cfg.LyricsDir(); got != filepath.Join("data", "lyrics") {
		t.Errorf("LyricsDir = %q", got)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"PORT":                 "9000",
		"ANUSIC_DATA_DIR":      "/data",
		"ANUSIC_SYNC_INTERVAL": "6h",
		"ANUSIC_STALE_AFTER":   "12h",
		"ANUSIC_UPSTREAM_URL":  "https://elsewhere",
		"ANUSIC_USER_AGENT":    "custom",
	}), defaults)
	if err != nil {
		t.Fatal(err)
	}

	want := Config{Port: 9000, DataDir: "/data", SyncInterval: 6 * time.Hour, StaleAfter: 12 * time.Hour, UpstreamURL: "https://elsewhere", UserAgent: "custom"}
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestLoadDisablesPeriodicSync(t *testing.T) {
	cfg, err := Load(env(map[string]string{"ANUSIC_SYNC_INTERVAL": "0"}), defaults)
	if err != nil || cfg.SyncInterval != 0 {
		t.Errorf("got %v, %v, want a zero interval", cfg.SyncInterval, err)
	}
}

func TestLoadStaleAfter(t *testing.T) {
	for _, tt := range []struct {
		vars map[string]string
		want time.Duration
	}{
		// By default, the threshold follows the sync interval.
		{nil, 48 * time.Hour},
		{map[string]string{"ANUSIC_SYNC_INTERVAL": "72h"}, 144 * time.Hour},
		{map[string]string{"ANUSIC_SYNC_INTERVAL": "0"}, 0},
		{map[string]string{"ANUSIC_STALE_AFTER": "0"}, 0},
		{map[string]string{"ANUSIC_STALE_AFTER": "36h"}, 36 * time.Hour},
		// Without periodic syncs, any threshold is allowed.
		{map[string]string{"ANUSIC_SYNC_INTERVAL": "0", "ANUSIC_STALE_AFTER": "1h"}, time.Hour},
		// A huge interval does not overflow into a disabled check.
		{map[string]string{"ANUSIC_SYNC_INTERVAL": "2000000h"}, math.MaxInt64 - 1},
	} {
		cfg, err := Load(env(tt.vars), defaults)
		if err != nil || cfg.StaleAfter != tt.want {
			t.Errorf("Load(%v) = %v, %v, want %v", tt.vars, cfg.StaleAfter, err, tt.want)
		}
	}
}

func TestLoadKeepsADefaultStaleAfter(t *testing.T) {
	withDefault := defaults
	withDefault.StaleAfter = 36 * time.Hour

	if cfg, err := Load(env(nil), withDefault); err != nil || cfg.StaleAfter != 36*time.Hour {
		t.Errorf("Load = %v, %v, want the default of 36h", cfg.StaleAfter, err)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	for _, vars := range []map[string]string{
		{"PORT": "http"},
		{"PORT": "70000"},
		{"ANUSIC_SYNC_INTERVAL": "daily"},
		{"ANUSIC_SYNC_INTERVAL": "-1h"},
		{"ANUSIC_STALE_AFTER": "soon"},
		{"ANUSIC_STALE_AFTER": "-1h"},
		// The default sync interval is 24h, so a 24h threshold is too short.
		{"ANUSIC_STALE_AFTER": "24h"},
		{"ANUSIC_SYNC_INTERVAL": "72h", "ANUSIC_STALE_AFTER": "48h"},
	} {
		if _, err := Load(env(vars), defaults); err == nil {
			t.Errorf("Load(%v) succeeded, want an error", vars)
		}
	}
}

func TestLoadDotEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := "# Comment\n\nANUSIC_TEST_PLAIN=plain\nANUSIC_TEST_QUOTED = \"quoted value\"\nexport ANUSIC_TEST_EXPORTED='exported'\nANUSIC_TEST_PRESET=from-file\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"ANUSIC_TEST_PLAIN", "ANUSIC_TEST_QUOTED", "ANUSIC_TEST_EXPORTED"} {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
	t.Setenv("ANUSIC_TEST_PRESET", "from-env")

	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}

	for key, want := range map[string]string{
		"ANUSIC_TEST_PLAIN":    "plain",
		"ANUSIC_TEST_QUOTED":   "quoted value",
		"ANUSIC_TEST_EXPORTED": "exported",
		"ANUSIC_TEST_PRESET":   "from-env",
	} {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestLoadDotEnvErrors(t *testing.T) {
	if err := LoadDotEnv(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Errorf("a missing file should be ignored, got %v", err)
	}

	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("NOT A PAIR\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := LoadDotEnv(path); err == nil {
		t.Error("expected an error for a malformed line")
	}
}
