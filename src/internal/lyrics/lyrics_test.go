package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eoussama/anusic/src/internal/catalog"
)

func ptr(s string) *string { return &s }

var gurenNoYumiya = catalog.Song{ID: 5279, Title: "Guren no Yumiya", Artists: []string{"Linked Horizon"}}

// fakeLRCLIB answers like LRCLIB, from the given functions.
type fakeLRCLIB struct {
	t      *testing.T
	calls  atomic.Int32
	get    func(q url.Values) (int, any)
	search func(q url.Values) (int, any)
}

func (f *fakeLRCLIB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls.Add(1)
	if got := r.Header.Get("User-Agent"); got != "anusic-test" {
		f.t.Errorf("User-Agent = %q, want anusic-test", got)
	}

	status, body := http.StatusNotFound, any(map[string]string{"name": "TrackNotFound"})
	switch {
	case r.URL.Path == "/api/get" && f.get != nil:
		status, body = f.get(r.URL.Query())
	case r.URL.Path == "/api/search" && f.search != nil:
		status, body = f.search(r.URL.Query())
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// newService returns a service backed by the fake, and its clock.
func newService(t *testing.T, f *fakeLRCLIB) (*Service, *time.Time) {
	t.Helper()
	f.t = t

	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)

	clock := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return &Service{
		Endpoint:    srv.URL,
		UserAgent:   "anusic-test",
		Dir:         t.TempDir(),
		MinInterval: -1,
		Now:         func() time.Time { return clock },
	}, &clock
}

func TestFindUsesTheExactMatchAndCachesIt(t *testing.T) {
	f := &fakeLRCLIB{get: func(q url.Values) (int, any) {
		if q.Get("track_name") != "Guren no Yumiya" || q.Get("artist_name") != "Linked Horizon" {
			t.Errorf("get(%v)", q)
		}
		return http.StatusOK, record{ID: 1038130, TrackName: "Guren no Yumiya", ArtistName: "Linked Horizon", PlainLyrics: ptr("Lyrics"), SyncedLyrics: ptr("[00:01.00] Lyrics")}
	}}
	s, _ := newService(t, f)

	l, err := s.Find(t.Context(), gurenNoYumiya)
	if err != nil {
		t.Fatal(err)
	}
	if l.SongID != 5279 || l.Plain != "Lyrics" || l.Synced == "" || l.Instrumental {
		t.Errorf("lyrics = %+v", l)
	}
	if want := s.Endpoint + "/api/get/1038130"; l.Source.Name != "LRCLIB" || l.Source.URL != want || l.Source.Track != "Guren no Yumiya" || l.Source.Artist != "Linked Horizon" {
		t.Errorf("source = %+v, want a link to %s", l.Source, want)
	}

	// The second request is answered from the cache.
	if _, err := s.Find(t.Context(), gurenNoYumiya); err != nil || f.calls.Load() != 1 {
		t.Errorf("second Find: %v after %d calls, want a single call", err, f.calls.Load())
	}
}

func TestFindSearchesWhenThereIsNoExactMatch(t *testing.T) {
	song := catalog.Song{ID: 1, Title: "Suiren", Artists: []string{"Nana Mizuki"}}
	f := &fakeLRCLIB{search: func(q url.Values) (int, any) {
		// Every result is scanned: the first is by someone else, and timed
		// lyrics are preferred.
		return http.StatusOK, []record{
			{ID: 1, TrackName: "Suiren", ArtistName: "Someone Else", PlainLyrics: ptr("Wrong")},
			{ID: 2, TrackName: "Suiren (Understanding Love)", ArtistName: "Mizuki Nana", PlainLyrics: ptr("Plain")},
			{ID: 3, TrackName: "Suiren", ArtistName: "Mizuki Nana", PlainLyrics: ptr("Plain"), SyncedLyrics: ptr("[00:01.00] Timed")},
		}
	}}
	s, _ := newService(t, f)

	l, err := s.Find(t.Context(), song)
	if err != nil {
		t.Fatal(err)
	}
	if l.Synced != "[00:01.00] Timed" {
		t.Errorf("lyrics = %+v, want the timed record", l)
	}
}

func TestFindSearchesByNativeTitle(t *testing.T) {
	song := catalog.Song{ID: 1, Title: "Uchuu no Fushigi", Native: "うちゅうのふしぎ", Artists: []string{"Mugendai Mewtype"}}
	f := &fakeLRCLIB{search: func(q url.Values) (int, any) {
		if q.Get("track_name") != "うちゅうのふしぎ" {
			return http.StatusOK, []record{}
		}
		if q.Has("artist_name") {
			t.Errorf("the title-only search filtered by artist: %v", q)
		}
		return http.StatusOK, []record{{ID: 9, TrackName: "うちゅうのふしぎ", ArtistName: "Mugendai MewType", PlainLyrics: ptr("Lyrics")}}
	}}
	s, _ := newService(t, f)

	if l, err := s.Find(t.Context(), song); err != nil || l.Source.Track != "うちゅうのふしぎ" {
		t.Fatalf("Find = %+v, %v", l, err)
	}
}

func TestFindRejectsOtherSongsAndCachesTheMiss(t *testing.T) {
	song := catalog.Song{ID: 1, Title: "GO!!!", Artists: []string{"FLOW"}}
	wrong := record{ID: 7, TrackName: "Go! Go! Drinkers", ArtistName: "FLOW", PlainLyrics: ptr("Wrong")}
	f := &fakeLRCLIB{
		get:    func(url.Values) (int, any) { return http.StatusOK, wrong },
		search: func(url.Values) (int, any) { return http.StatusOK, []record{wrong} },
	}
	s, clock := newService(t, f)

	if _, err := s.Find(t.Context(), song); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	calls := f.calls.Load()

	// The miss is cached for a week, then LRCLIB is asked again.
	if _, err := s.Find(t.Context(), song); !errors.Is(err, ErrNotFound) || f.calls.Load() != calls {
		t.Errorf("cached miss: %v, %d calls, want no new call", err, f.calls.Load()-calls)
	}
	*clock = clock.Add(8 * 24 * time.Hour)
	if _, err := s.Find(t.Context(), song); !errors.Is(err, ErrNotFound) || f.calls.Load() == calls {
		t.Errorf("expired miss: %v, want LRCLIB to be asked again", err)
	}
}

func TestFindDoesNotCacheFailures(t *testing.T) {
	f := &fakeLRCLIB{get: func(url.Values) (int, any) { return http.StatusTooManyRequests, nil }}
	s, _ := newService(t, f)

	for range 2 {
		if _, err := s.Find(t.Context(), gurenNoYumiya); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
	}
	if f.calls.Load() != 2 {
		t.Errorf("calls = %d, want LRCLIB to be asked each time", f.calls.Load())
	}
	if _, err := os.Stat(s.path(gurenNoYumiya.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a failure was cached: %v", err)
	}
}

func TestFindServesStaleLyricsWhenTheSourceFails(t *testing.T) {
	healthy := true
	f := &fakeLRCLIB{get: func(url.Values) (int, any) {
		if !healthy {
			return http.StatusInternalServerError, nil
		}
		return http.StatusOK, record{ID: 1, TrackName: "Guren no Yumiya", ArtistName: "Linked Horizon", PlainLyrics: ptr("Lyrics")}
	}}
	s, clock := newService(t, f)

	if _, err := s.Find(t.Context(), gurenNoYumiya); err != nil {
		t.Fatal(err)
	}

	healthy = false
	*clock = clock.Add(91 * 24 * time.Hour)
	if l, err := s.Find(t.Context(), gurenNoYumiya); err != nil || l.Plain != "Lyrics" {
		t.Errorf("Find = %+v, %v, want the expired lyrics", l, err)
	}
}

func TestFindNeedsAPerformer(t *testing.T) {
	f := &fakeLRCLIB{}
	s, _ := newService(t, f)

	if _, err := s.Find(t.Context(), catalog.Song{ID: 1, Title: "Untitled"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if f.calls.Load() != 0 {
		t.Errorf("calls = %d, want none", f.calls.Load())
	}
}

func TestFindStopsWhenCanceled(t *testing.T) {
	s, _ := newService(t, &fakeLRCLIB{})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := s.Find(ctx, gurenNoYumiya); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
	if _, err := os.Stat(s.path(gurenNoYumiya.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a canceled lookup was cached: %v", err)
	}
}
