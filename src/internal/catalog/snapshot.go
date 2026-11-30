package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/eoussama/anusic/src/internal/animethemes"
)

// snapshotVersion is bumped whenever the snapshot format changes, so older
// snapshots are discarded and a full sync fetches the missing data. Version 2
// added series, which make up franchises, and version 3 song IDs, which key
// lyrics.
const snapshotVersion = 3

// Snapshot is the raw AnimeThemes data persisted on disk, so the catalog
// survives restarts and upstream outages.
type Snapshot struct {
	Version  int                 `json:"version"`
	SyncedAt time.Time           `json:"syncedAt"`
	Source   string              `json:"source"`
	Anime    []animethemes.Anime `json:"anime"`
}

// LoadSnapshot reads a snapshot from disk. It returns an error satisfying
// errors.Is(err, fs.ErrNotExist) when there is none yet.
func LoadSnapshot(path string) (*Snapshot, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var s Snapshot
	if err := json.NewDecoder(f).Decode(&s); err != nil {
		return nil, fmt.Errorf("decoding snapshot %s: %w", path, err)
	}
	if s.Version != snapshotVersion {
		return nil, fmt.Errorf("snapshot %s has version %d, expected %d", path, s.Version, snapshotVersion)
	}
	return &s, nil
}

// SaveSnapshot writes a snapshot to disk atomically, so a crash mid-write
// never leaves a truncated file behind.
func SaveSnapshot(path string, s *Snapshot) (err error) {
	s.Version = snapshotVersion

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(tmp.Name()))
		}
	}()

	if err := json.NewEncoder(tmp).Encode(s); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Sync(); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
