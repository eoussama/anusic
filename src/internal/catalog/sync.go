package catalog

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"sync/atomic"
	"time"

	"github.com/eoussama/anusic/src/internal/animethemes"
	"github.com/eoussama/anusic/src/internal/pace"
)

// retryDelay is how long the syncer waits after a failed sync.
const retryDelay = 15 * time.Minute

// Fetcher fetches the whole AnimeThemes catalog.
type Fetcher interface {
	FetchAll(ctx context.Context) ([]animethemes.Anime, error)
}

// Store holds the current catalog and swaps it atomically on every sync.
type Store struct {
	current atomic.Pointer[Catalog]
}

// Catalog returns the current catalog, or nil if none is loaded yet.
func (s *Store) Catalog() *Catalog {
	return s.current.Load()
}

// Set replaces the current catalog.
func (s *Store) Set(c *Catalog) {
	s.current.Store(c)
}

// Syncer keeps the catalog in sync with AnimeThemes and persists every
// successful sync to disk.
type Syncer struct {
	Fetcher  Fetcher
	Store    *Store
	Path     string        // Where the snapshot is persisted.
	Source   string        // Recorded in the snapshot, for reference.
	Interval time.Duration // Zero disables periodic syncs.
	Logger   *slog.Logger
}

// outdated is the age reported for a snapshot fetched by an older sync query,
// so it is replaced right away.
const outdated = time.Duration(math.MaxInt64)

// Restore loads the snapshot from disk, if any, and returns its age. It
// reports false when there is no usable snapshot.
//
// A snapshot fetched by an older sync query is still served, since it is
// better than nothing, but reported as outdated so a sync replaces it.
func (s *Syncer) Restore() (time.Duration, bool) {
	snap, err := LoadSnapshot(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		s.Logger.Info("no snapshot found, a full sync is needed", "path", s.Path)
		return 0, false
	}
	if err != nil {
		s.Logger.Warn("ignoring unreadable snapshot", "path", s.Path, "error", err)
		return 0, false
	}

	c := Build(snap.Anime, snap.SyncedAt)
	s.Store.Set(c)
	s.Logger.Info("catalog restored from snapshot", "anime", c.Len(), "franchises", c.FranchiseCount(), "syncedAt", snap.SyncedAt)

	if snap.Outdated() {
		s.Logger.Info("the snapshot predates the current sync query, syncing now")
		return outdated, true
	}
	return time.Since(snap.SyncedAt), true
}

// Run restores the snapshot, then syncs whenever the data gets older than the
// interval, until ctx is done.
func (s *Syncer) Run(ctx context.Context) {
	age, restored := s.Restore()

	next := time.Duration(0)
	if restored {
		if s.Interval <= 0 && age != outdated {
			return
		}
		next = max(s.Interval-age, 0)
	}

	for {
		if err := pace.Sleep(ctx, next); err != nil {
			return
		}

		err := s.Sync(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			next = retryDelay
			if s.Interval > 0 {
				next = min(next, s.Interval)
			}
			s.Logger.Error("sync failed, keeping the current catalog", "error", err, "retryIn", next.String())
		case s.Interval <= 0:
			return
		default:
			next = s.Interval
		}
	}
}

// Sync fetches the whole catalog, swaps it in, and persists it.
func (s *Syncer) Sync(ctx context.Context) error {
	start := time.Now()
	s.Logger.Info("sync started")

	anime, err := s.Fetcher.FetchAll(ctx)
	if err != nil {
		return err
	}

	if videos, series := truncated(anime); videos > 0 || series > 0 {
		s.Logger.Warn("some lists were longer than fetched", "entriesWithMoreVideos", videos, "animeWithMoreSeries", series)
	}

	syncedAt := time.Now().UTC()
	c := Build(anime, syncedAt)

	// Guard against a broken upstream wiping out a healthy catalog.
	if current := s.Store.Catalog(); current != nil && c.Len() < current.Len()/2 {
		return fmt.Errorf("the new catalog has %d anime, less than half of the current %d; refusing to replace it", c.Len(), current.Len())
	}

	s.Store.Set(c)

	if err := SaveSnapshot(s.Path, &Snapshot{SyncedAt: syncedAt, Source: s.Source, Anime: anime}); err != nil {
		s.Logger.Error("could not persist the snapshot", "path", s.Path, "error", err)
	}

	s.Logger.Info("sync finished", "anime", c.Len(), "franchises", c.FranchiseCount(), "skipped", c.Skipped(), "took", time.Since(start).Round(time.Millisecond).String())
	return nil
}

// truncated counts the theme entries whose videos, and the anime whose
// series, did not fit in a single page.
func truncated(anime []animethemes.Anime) (videos, series int) {
	for _, a := range anime {
		if a.Series.PageInfo.HasNextPage {
			series++
		}
		for _, t := range a.Themes {
			for _, e := range t.Entries {
				if e.Videos.PageInfo.HasNextPage {
					videos++
				}
			}
		}
	}
	return videos, series
}
