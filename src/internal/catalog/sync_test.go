package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eoussama/anusic/src/internal/animethemes"
)

type fakeFetcher struct {
	anime []animethemes.Anime
	err   error
	calls int
}

func (f *fakeFetcher) FetchAll(context.Context) ([]animethemes.Anime, error) {
	f.calls++
	return f.anime, f.err
}

func newSyncer(t *testing.T, f Fetcher) *Syncer {
	t.Helper()
	return &Syncer{
		Fetcher: f,
		Store:   &Store{},
		Path:    filepath.Join(t.TempDir(), "data", "catalog.json"),
		Source:  "test",
		Logger:  slog.New(slog.DiscardHandler),
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "catalog.json")
	syncedAt := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	if err := SaveSnapshot(path, &Snapshot{SyncedAt: syncedAt, Source: "test", Anime: fixture()}); err != nil {
		t.Fatal(err)
	}

	snap, err := LoadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if !snap.SyncedAt.Equal(syncedAt) || snap.Source != "test" || len(snap.Anime) != len(fixture()) {
		t.Fatalf("got %v %q with %d anime", snap.SyncedAt, snap.Source, len(snap.Anime))
	}
	if *snap.Anime[0].Themes[0].Sequence != 1 {
		t.Error("nested fields were not preserved")
	}

	// No temporary files are left behind.
	files, _ := os.ReadDir(filepath.Dir(path))
	if len(files) != 1 {
		t.Errorf("found %d files next to the snapshot, want 1", len(files))
	}
}

func TestLoadSnapshotErrors(t *testing.T) {
	dir := t.TempDir()

	if _, err := LoadSnapshot(filepath.Join(dir, "missing.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want fs.ErrNotExist", err)
	}

	stale := filepath.Join(dir, "stale.json")
	if err := os.WriteFile(stale, []byte(`{"version":0,"anime":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSnapshot(stale); err == nil {
		t.Error("expected an error for an outdated snapshot version")
	}
}

func TestSyncReplacesAndPersistsTheCatalog(t *testing.T) {
	f := &fakeFetcher{anime: fixture()}
	s := newSyncer(t, f)

	if err := s.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}

	c := s.Store.Catalog()
	if c == nil || c.Len() != 4 {
		t.Fatalf("catalog = %v, want 4 anime", c)
	}

	// A new syncer restores the persisted catalog without fetching.
	restored := &Syncer{Store: &Store{}, Path: s.Path, Logger: s.Logger}
	age, ok := restored.Restore()
	if !ok || restored.Store.Catalog().Len() != 4 || age > time.Minute {
		t.Fatalf("Restore = %v, %v, want a fresh catalog of 4 anime", age, ok)
	}
}

func TestSyncKeepsTheCatalogWhenUpstreamFails(t *testing.T) {
	f := &fakeFetcher{anime: fixture()}
	s := newSyncer(t, f)
	if err := s.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := s.Store.Catalog()

	f.err = errors.New("upstream is down")
	if err := s.Sync(t.Context()); err == nil {
		t.Fatal("expected an error")
	}
	if s.Store.Catalog() != before {
		t.Error("the catalog was replaced after a failed sync")
	}
}

func TestSyncRefusesToShrinkTheCatalog(t *testing.T) {
	f := &fakeFetcher{anime: fixture()}
	s := newSyncer(t, f)
	if err := s.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := s.Store.Catalog()

	f.anime = fixture()[:1]
	if err := s.Sync(t.Context()); err == nil {
		t.Fatal("expected an error when upstream loses most of the catalog")
	}
	if s.Store.Catalog() != before {
		t.Error("the catalog was replaced by a much smaller one")
	}
}

func TestRunSyncsOnceWithoutSnapshotWhenPeriodicSyncIsDisabled(t *testing.T) {
	f := &fakeFetcher{anime: fixture()}
	s := newSyncer(t, f)

	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(t.Context())
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}

	if f.calls != 1 || s.Store.Catalog() == nil {
		t.Fatalf("calls = %d, want a single sync", f.calls)
	}
}

func TestRunSkipsSyncWhenSnapshotIsFresh(t *testing.T) {
	f := &fakeFetcher{anime: fixture()}
	s := newSyncer(t, f)
	if err := SaveSnapshot(s.Path, &Snapshot{SyncedAt: time.Now(), Anime: fixture()}); err != nil {
		t.Fatal(err)
	}
	s.Interval = time.Hour

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	s.Run(ctx)

	if f.calls != 0 {
		t.Errorf("calls = %d, want no sync for a fresh snapshot", f.calls)
	}
	if s.Store.Catalog() == nil {
		t.Error("the snapshot was not restored")
	}
}

func TestRunSyncsWhenSnapshotIsStale(t *testing.T) {
	f := &fakeFetcher{anime: fixture()}
	s := newSyncer(t, f)
	if err := SaveSnapshot(s.Path, &Snapshot{SyncedAt: time.Now().Add(-2 * time.Hour), Anime: fixture()}); err != nil {
		t.Fatal(err)
	}
	s.Interval = time.Hour

	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	s.Run(ctx)

	if f.calls != 1 {
		t.Errorf("calls = %d, want one sync for a stale snapshot", f.calls)
	}
}

// writeSnapshotWithoutQuery writes a fresh snapshot in the layout used before
// snapshots recorded their sync query.
func writeSnapshotWithoutQuery(t *testing.T, path string) {
	t.Helper()

	raw, err := json.Marshal(map[string]any{"version": 1, "syncedAt": time.Now(), "source": "test", "anime": fixture()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreServesSnapshotsOfAnOlderQuery(t *testing.T) {
	s := newSyncer(t, &fakeFetcher{})
	writeSnapshotWithoutQuery(t, s.Path)

	if age, ok := s.Restore(); !ok || age != outdated {
		t.Errorf("Restore = %v, %v, want an outdated snapshot", age, ok)
	}
	if c := s.Store.Catalog(); c == nil || c.Len() != 4 {
		t.Error("the snapshot is not served")
	}
}

func TestRunRefreshesSnapshotsOfAnOlderQuery(t *testing.T) {
	f := &fakeFetcher{anime: fixture()}
	s := newSyncer(t, f) // Periodic syncs are disabled.
	writeSnapshotWithoutQuery(t, s.Path)

	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(t.Context())
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}

	if f.calls != 1 {
		t.Errorf("calls = %d, want an immediate sync", f.calls)
	}
	if snap, err := LoadSnapshot(s.Path); err != nil || snap.Outdated() {
		t.Errorf("LoadSnapshot = %v, %v, want a snapshot of the current query", snap, err)
	}
}
