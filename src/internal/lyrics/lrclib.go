package lyrics

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/eoussama/anusic/src/internal/catalog"
)

// maxResponseBytes caps an LRCLIB response. A search returns up to 20
// records with their lyrics, a few hundred kilobytes at most.
const maxResponseBytes = 4 << 20

// record is a lyrics record of LRCLIB.
type record struct {
	ID           int     `json:"id"`
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Instrumental bool    `json:"instrumental"`
	PlainLyrics  *string `json:"plainLyrics"`
	SyncedLyrics *string `json:"syncedLyrics"`
}

func (r *record) hasLyrics() bool {
	return r.Instrumental || (r.PlainLyrics != nil && *r.PlainLyrics != "") || (r.SyncedLyrics != nil && *r.SyncedLyrics != "")
}

func (r *record) synced() bool {
	return r.SyncedLyrics != nil && *r.SyncedLyrics != ""
}

// lookup finds the LRCLIB record of a song. It returns nil without an error
// when there is none.
//
// It first asks for an exact match, which also makes LRCLIB look for lyrics
// it does not have yet. It then searches by title and performer, then by
// title alone, keeping only records whose title and artist match the song.
func (s *Service) lookup(ctx context.Context, song catalog.Song) (*record, error) {
	// Without a performer, a title alone is too ambiguous to match.
	if song.Title == "" || len(song.Artists) == 0 {
		return nil, nil
	}
	artist := song.Artists[0]

	exact, err := s.get(ctx, song.Title, artist)
	if err != nil {
		return nil, err
	}
	if exact != nil && exact.hasLyrics() && matches(song, exact) {
		return exact, nil
	}

	searches := []url.Values{
		{"track_name": {song.Title}, "artist_name": {artist}},
		{"track_name": {cmp.Or(song.Native, song.Title)}},
	}
	for _, params := range searches {
		results, err := s.search(ctx, params)
		if err != nil {
			return nil, err
		}
		if best := best(song, results); best != nil {
			return best, nil
		}
	}

	return nil, nil
}

// best returns the matching record with lyrics, preferring timed ones.
func best(song catalog.Song, results []record) *record {
	var found *record
	for i := range results {
		r := &results[i]
		if !r.hasLyrics() || !matches(song, r) {
			continue
		}
		if r.synced() {
			return r
		}
		if found == nil {
			found = r
		}
	}
	return found
}

// get asks LRCLIB for an exact match. It returns nil when there is none.
func (s *Service) get(ctx context.Context, track, artist string) (*record, error) {
	var r record
	found, err := s.request(ctx, "/api/get", url.Values{"track_name": {track}, "artist_name": {artist}}, &r)
	if err != nil || !found {
		return nil, err
	}
	return &r, nil
}

// search asks LRCLIB for records matching the parameters.
func (s *Service) search(ctx context.Context, params url.Values) ([]record, error) {
	var results []record
	if _, err := s.request(ctx, "/api/search", params, &results); err != nil {
		return nil, err
	}
	return results, nil
}

// request sends a paced GET request to LRCLIB and decodes the response. It
// reports false when LRCLIB answers 404.
func (s *Service) request(ctx context.Context, path string, params url.Values, out any) (bool, error) {
	if err := s.pace(ctx); err != nil {
		return false, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.endpoint()+path+"?"+params.Encode(), nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", s.UserAgent)

	resp, err := s.httpClient().Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return false, nil
	case resp.StatusCode != http.StatusOK:
		return false, fmt.Errorf("lrclib: unexpected HTTP status %d", resp.StatusCode)
	}

	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(out); err != nil {
		return false, fmt.Errorf("lrclib: decoding response: %w", err)
	}
	return true, nil
}

// pace waits until the minimum interval since the previous request has
// passed. The caller holds the lookup slot.
func (s *Service) pace(ctx context.Context) error {
	interval := s.MinInterval
	if interval == 0 {
		interval = 700 * time.Millisecond
	}

	if wait := interval - time.Since(s.last); interval > 0 && !s.last.IsZero() && wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}

	s.last = time.Now()
	return nil
}

func (s *Service) httpClient() *http.Client {
	if s.HTTP == nil {
		return &http.Client{Timeout: 10 * time.Second}
	}
	return s.HTTP
}
