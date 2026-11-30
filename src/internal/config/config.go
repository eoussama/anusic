// Package config reads the configuration of Anusic from the environment.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is the runtime configuration of Anusic.
type Config struct {
	// Port is the port the HTTP server listens on.
	Port int

	// DataDir is where the catalog snapshot is persisted.
	DataDir string

	// SyncInterval is how often the catalog is refreshed. Zero disables
	// periodic syncs.
	SyncInterval time.Duration

	// StaleAfter is the age after which the catalog is reported as stale by
	// the health check. Zero disables the check. When neither the environment
	// nor the defaults set it, it is twice SyncInterval, so the catalog is
	// stale once it misses a sync.
	StaleAfter time.Duration

	// UpstreamURL is the AnimeThemes GraphQL endpoint.
	UpstreamURL string

	// UserAgent identifies Anusic to AnimeThemes and LRCLIB.
	UserAgent string
}

// SnapshotPath returns the path of the catalog snapshot.
func (c Config) SnapshotPath() string {
	return filepath.Join(c.DataDir, "catalog.json")
}

// LyricsDir returns the directory where lyrics are cached.
func (c Config) LyricsDir() string {
	return filepath.Join(c.DataDir, "lyrics")
}

// Load reads the configuration from environment variables, falling back to
// the given defaults.
func Load(getenv func(string) string, defaults Config) (Config, error) {
	cfg := defaults
	var errs []error

	if v := getenv("PORT"); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			errs = append(errs, fmt.Errorf("PORT: %q is not a valid port", v))
		}
		cfg.Port = port
	}

	if v := getenv("ANUSIC_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}

	if v := getenv("ANUSIC_SYNC_INTERVAL"); v != "" {
		d, err := parseDuration(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("ANUSIC_SYNC_INTERVAL: %w", err))
		}
		cfg.SyncInterval = d
	}

	if v := getenv("ANUSIC_STALE_AFTER"); v != "" {
		d, err := parseDuration(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("ANUSIC_STALE_AFTER: %w", err))
		}
		cfg.StaleAfter = d
	} else if cfg.StaleAfter == 0 {
		// Capped, so that a huge interval cannot overflow.
		cfg.StaleAfter = 2 * min(cfg.SyncInterval, math.MaxInt64/2)
	}

	// A threshold within the sync interval would flag a healthy catalog as
	// stale between two regular syncs.
	if len(errs) == 0 && cfg.StaleAfter > 0 && cfg.SyncInterval > 0 && cfg.StaleAfter <= cfg.SyncInterval {
		errs = append(errs, fmt.Errorf("ANUSIC_STALE_AFTER (%s) must be longer than ANUSIC_SYNC_INTERVAL (%s)", cfg.StaleAfter, cfg.SyncInterval))
	}

	if v := getenv("ANUSIC_UPSTREAM_URL"); v != "" {
		cfg.UpstreamURL = v
	}

	if v := getenv("ANUSIC_USER_AGENT"); v != "" {
		cfg.UserAgent = v
	}

	return cfg, errors.Join(errs...)
}

// LoadDotEnv reads KEY=VALUE pairs from a .env file into the environment,
// without overriding variables that are already set. A missing file is not
// an error.
func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for n := 1; scanner.Scan(); n++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, value, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		if !ok {
			return fmt.Errorf("%s:%d: expected KEY=VALUE", path, n)
		}

		key = strings.TrimSpace(key)
		value = unquote(strings.TrimSpace(value))

		if _, set := os.LookupEnv(key); set {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("%s:%d: %w", path, n, err)
		}
	}
	return scanner.Err()
}

// parseDuration parses a non-negative duration, such as 24h.
func parseDuration(s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("%q is not a valid duration, such as 24h", s)
	}
	return d, nil
}

// unquote strips matching single or double quotes around a value.
func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}
