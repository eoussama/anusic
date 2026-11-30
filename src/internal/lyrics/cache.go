package lyrics

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/eoussama/anusic/src/internal/atomicfile"
)

// cacheVersion is bumped whenever the cache format changes, so older entries
// are fetched again.
const cacheVersion = 1

// cacheEntry is the cached outcome of a lookup: the lyrics, or none when
// LRCLIB had no match.
type cacheEntry struct {
	Version   int       `json:"version"`
	SongID    int       `json:"songId"`
	FetchedAt time.Time `json:"fetchedAt"`
	Lyrics    *Lyrics   `json:"lyrics,omitempty"`
}

// path returns the cache file of a song. The name only ever comes from the
// numeric ID, so it cannot point outside the cache directory.
func (s *Service) path(songID int) string {
	return filepath.Join(s.Dir, strconv.Itoa(songID)+".json")
}

// load returns the cached entry of a song, or nil when there is no usable
// one, so an unreadable entry is simply fetched again.
func (s *Service) load(songID int) *cacheEntry {
	raw, err := os.ReadFile(s.path(songID))
	if err != nil {
		return nil
	}

	var e cacheEntry
	if err := json.Unmarshal(raw, &e); err != nil || e.Version != cacheVersion || e.SongID != songID {
		return nil
	}
	return &e
}

// save writes an entry atomically.
func (s *Service) save(e *cacheEntry) error {
	e.Version = cacheVersion
	return atomicfile.Write(s.path(e.SongID), func(w io.Writer) error {
		return json.NewEncoder(w).Encode(e)
	})
}
