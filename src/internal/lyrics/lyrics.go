// Package lyrics finds the lyrics of songs on LRCLIB (https://lrclib.net), a
// free and open lyrics database, and caches them on disk, apart from the
// catalog.
package lyrics

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/eoussama/anusic/src/internal/catalog"
	"github.com/eoussama/anusic/src/internal/pace"
)

// DefaultEndpoint is the base URL of LRCLIB.
const DefaultEndpoint = "https://lrclib.net"

// How long lookups are trusted before LRCLIB is asked again. Misses are
// retried sooner, since LRCLIB keeps adding lyrics.
const (
	foundTTL = 90 * 24 * time.Hour
	missTTL  = 7 * 24 * time.Hour
)

// lookupTimeout bounds a lookup, which may take a few paced requests. It runs
// to the end even when its caller stops waiting, so its result is cached.
const lookupTimeout = 30 * time.Second

var (
	// ErrNotFound means LRCLIB has no lyrics matching the song.
	ErrNotFound = errors.New("lyrics: not found")

	// ErrUnavailable means LRCLIB could not be asked, so the song may still
	// have lyrics.
	ErrUnavailable = errors.New("lyrics: source unavailable")
)

// Lyrics are the lyrics of a song, as served by the v1 API.
type Lyrics struct {
	SongID       int          `json:"songId" doc:"AnimeThemes ID of the song." example:"5279"`
	Instrumental bool         `json:"instrumental" doc:"Whether the song has no lyrics."`
	Plain        string       `json:"plain,omitempty" doc:"Lyrics as plain text. Omitted for instrumental songs."`
	Synced       string       `json:"synced,omitempty" doc:"Lyrics timed line by line in the LRC format, each line starting with its time such as [00:12.34]. Omitted when unavailable."`
	Source       LyricsSource `json:"source" doc:"Where the lyrics come from. They remain the property of their authors."`
}

// LyricsSource credits the origin of lyrics.
type LyricsSource struct {
	Name   string `json:"name" example:"LRCLIB"`
	URL    string `json:"url" doc:"Link to the lyrics record on the source." format:"uri" example:"https://lrclib.net/api/get/1038130"`
	Track  string `json:"track" doc:"Title of the song on the source." example:"Guren no Yumiya"`
	Artist string `json:"artist" doc:"Artist of the song on the source." example:"Linked Horizon"`
}

// Service finds lyrics, one LRCLIB lookup at a time.
type Service struct {
	// Endpoint is the base URL of LRCLIB. Defaults to DefaultEndpoint.
	Endpoint string

	// UserAgent identifies Anusic, as LRCLIB requires.
	UserAgent string

	// Dir is where lyrics are cached, one file per song.
	Dir string

	// MinInterval is the minimum delay between two requests to LRCLIB, which
	// allows about 90 per minute. Defaults to 700 milliseconds; a negative
	// value disables pacing.
	MinInterval time.Duration

	// Logger receives lookup failures.
	Logger *slog.Logger

	// Now returns the current time. Defaults to time.Now.
	Now func() time.Time

	once  sync.Once
	slot  chan struct{}
	pacer pace.Pacer // Guarded by slot.
}

// Find returns the lyrics of a song, from the cache when it is fresh and from
// LRCLIB otherwise. It returns ErrNotFound when LRCLIB has none, and
// ErrUnavailable when LRCLIB cannot be asked or ctx is done first. A lookup
// that has started still completes when ctx is done, and caches its result.
func (s *Service) Find(ctx context.Context, song catalog.Song) (*Lyrics, error) {
	// Without a performer, a title alone is too ambiguous to match, so such
	// songs are never looked up.
	if cmp.Or(song.Title, song.Native) == "" || len(song.Artists) == 0 {
		return nil, ErrNotFound
	}

	cached := s.load(song.ID)
	if fresh := s.fresh(cached); fresh != nil {
		return fresh.result()
	}

	// Look up one song at a time, both to pace requests to LRCLIB and so that
	// concurrent requests for the same song cost a single lookup.
	if err := s.acquire(ctx); err != nil {
		return stale(cached, err)
	}

	// The lookup carries on when the caller stops waiting, so the requests
	// already sent to LRCLIB are not wasted: the next caller finds the result
	// in the cache.
	type result struct {
		lyrics *Lyrics
		err    error
	}
	done := make(chan result, 1)
	go func() {
		defer s.release()
		l, err := s.fetch(context.WithoutCancel(ctx), song)
		done <- result{l, err}
	}()

	select {
	case r := <-done:
		return r.lyrics, r.err
	case <-ctx.Done():
		return stale(cached, ctx.Err())
	}
}

// fetch looks a song up on LRCLIB and caches the result. The caller holds the
// lookup slot.
func (s *Service) fetch(ctx context.Context, song catalog.Song) (*Lyrics, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()

	// Another lookup may have cached the song while this one waited.
	cached := s.load(song.ID)
	if fresh := s.fresh(cached); fresh != nil {
		return fresh.result()
	}

	record, err := s.lookup(ctx, song)
	if err != nil {
		s.logger().Warn("lyrics lookup failed", "song", song.ID, "error", err)
		return stale(cached, err)
	}

	entry := &cacheEntry{SongID: song.ID, FetchedAt: s.now()}
	if record != nil {
		entry.Lyrics = s.convert(song.ID, record)
	}
	if err := s.save(entry); err != nil {
		s.logger().Warn("could not cache lyrics", "song", song.ID, "error", err)
	}

	return entry.result()
}

// fresh returns the cached entry if it has not expired yet.
func (s *Service) fresh(e *cacheEntry) *cacheEntry {
	if e == nil {
		return nil
	}
	ttl := missTTL
	if e.Lyrics != nil {
		ttl = foundTTL
	}
	if s.now().Sub(e.FetchedAt) > ttl {
		return nil
	}
	return e
}

// stale falls back to expired lyrics when LRCLIB cannot be asked. A cached
// miss is not served, since the song may have lyrics by now.
func stale(e *cacheEntry, err error) (*Lyrics, error) {
	if e != nil && e.Lyrics != nil {
		return e.Lyrics, nil
	}
	return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
}

func (e *cacheEntry) result() (*Lyrics, error) {
	if e.Lyrics == nil {
		return nil, ErrNotFound
	}
	return e.Lyrics, nil
}

func (s *Service) convert(songID int, r *record) *Lyrics {
	l := &Lyrics{
		SongID:       songID,
		Instrumental: r.Instrumental,
		Source: LyricsSource{
			Name:   "LRCLIB",
			URL:    s.endpoint() + "/api/get/" + strconv.Itoa(r.ID),
			Track:  r.TrackName,
			Artist: r.ArtistName,
		},
	}
	if r.PlainLyrics != nil {
		l.Plain = *r.PlainLyrics
	}
	if r.SyncedLyrics != nil {
		l.Synced = *r.SyncedLyrics
	}
	return l
}

// acquire waits for the lookup slot, or until ctx is done. A caller that has
// already given up never gets the slot, so it starts no lookup.
func (s *Service) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.slots() <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) release() {
	<-s.slots()
}

func (s *Service) slots() chan struct{} {
	s.once.Do(func() { s.slot = make(chan struct{}, 1) })
	return s.slot
}

func (s *Service) endpoint() string {
	return cmp.Or(s.Endpoint, DefaultEndpoint)
}

func (s *Service) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

func (s *Service) logger() *slog.Logger {
	if s.Logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return s.Logger
}
