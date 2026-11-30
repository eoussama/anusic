package catalog

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/eoussama/anusic/src/internal/animethemes"
	"github.com/eoussama/anusic/src/internal/atomicfile"
)

// snapshotVersion is bumped whenever the layout of the snapshot file changes
// in a way older files cannot be read with. Changes to the data fetched from
// AnimeThemes do not need it: the query hash recorded in each snapshot tells
// them apart, so snapshots of an older query are still served until a sync
// replaces them.
const snapshotVersion = 1

// Snapshot is the raw AnimeThemes data persisted on disk, so the catalog
// survives restarts and upstream outages.
type Snapshot struct {
	Version  int                 `json:"version"`
	Query    string              `json:"query"` // animethemes.QueryHash when fetched.
	SyncedAt time.Time           `json:"syncedAt"`
	Source   string              `json:"source"`
	Anime    []animethemes.Anime `json:"anime"`
}

// Outdated reports whether the snapshot was fetched by an older sync query,
// and may therefore lack data the current one fetches.
func (s *Snapshot) Outdated() bool {
	return s.Query != animethemes.QueryHash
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

// SaveSnapshot writes a snapshot to disk atomically, recording the current
// file version and sync query.
func SaveSnapshot(path string, s *Snapshot) error {
	s.Version = snapshotVersion
	s.Query = animethemes.QueryHash

	return atomicfile.Write(path, func(w io.Writer) error {
		return json.NewEncoder(w).Encode(s)
	})
}
