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

// What a record holds, from the least to the most useful.
const (
	rankNothing = iota
	rankInstrumental
	rankPlain
	rankSynced
)

// rank tells what a record holds. A nil record holds nothing.
func (r *record) rank() int {
	switch {
	case r == nil:
		return rankNothing
	case r.SyncedLyrics != nil && *r.SyncedLyrics != "":
		return rankSynced
	case r.PlainLyrics != nil && *r.PlainLyrics != "":
		return rankPlain
	case r.Instrumental:
		return rankInstrumental
	default:
		return rankNothing
	}
}

// lookup finds the LRCLIB record of a song. It returns nil without an error
// when there is none.
//
// It first asks for an exact match, which also makes LRCLIB look for lyrics
// it does not have yet. It then searches by title and performer, then by
// title alone, keeping only records whose title and artist match the song.
// The song has a title, romaji or native, and at least one performer.
//
// Lyrics end the lookup. A record marking the song as instrumental does not,
// in case another record has lyrics: it is only kept if none does. For the
// same reason, a failed search fails the lookup even with such a record.
//
// A failed exact match does not stop the searches, but if they find nothing,
// the lookup fails with its error rather than reporting a miss: only the
// exact match makes LRCLIB look elsewhere, so the miss would not be certain.
func (s *Service) lookup(ctx context.Context, song catalog.Song) (*record, error) {
	title := cmp.Or(song.Title, song.Native)
	artist := song.Artists[0]

	exact, exactErr := s.get(ctx, title, artist)
	var found *record
	if exact.rank() > rankNothing && matches(song, exact) {
		found = exact
	}

	searches := []url.Values{
		{"track_name": {title}, "artist_name": {artist}},
		{"track_name": {cmp.Or(song.Native, song.Title)}},
	}
	for _, params := range searches {
		if found.rank() >= rankPlain {
			break
		}
		results, err := s.search(ctx, params)
		if err != nil {
			return nil, err
		}
		if r := best(song, results); r.rank() > found.rank() {
			found = r
		}
	}

	if found == nil && exactErr != nil {
		return nil, exactErr
	}
	return found, nil
}

// best returns the matching record that holds the most, the first one on a
// tie. It returns nil when no record matches or holds anything.
func best(song catalog.Song, results []record) *record {
	var found *record
	for i := range results {
		if r := &results[i]; r.rank() > found.rank() && matches(song, r) {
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
// reports false when LRCLIB answers 404. The caller holds the lookup slot,
// which guards the pacer.
func (s *Service) request(ctx context.Context, path string, params url.Values, out any) (bool, error) {
	s.pacer.Interval = cmp.Or(s.MinInterval, 700*time.Millisecond)
	if err := s.pacer.Wait(ctx); err != nil {
		return false, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.endpoint()+path+"?"+params.Encode(), nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", s.UserAgent)

	resp, err := httpClient.Do(req)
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

// httpClient sends the requests of every service.
var httpClient = &http.Client{Timeout: 10 * time.Second}
