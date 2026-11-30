package lyrics

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"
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

// load returns the cached entry of a song, or nil when there is none.
func (s *Service) load(songID int) (*cacheEntry, error) {
	raw, err := os.ReadFile(s.path(songID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	var e cacheEntry
	if err := json.Unmarshal(raw, &e); err != nil || e.Version != cacheVersion || e.SongID != songID {
		return nil, err
	}
	return &e, nil
}

// save writes an entry atomically, so a crash never leaves a truncated file.
func (s *Service) save(e *cacheEntry) (err error) {
	e.Version = cacheVersion
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(s.Dir, strconv.Itoa(e.SongID)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(tmp.Name()))
		}
	}()

	if _, err := tmp.Write(raw); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path(e.SongID))
}
