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

var (
	gurenNoYumiya = catalog.Song{ID: 5279, Title: "Guren no Yumiya", Artists: []string{"Linked Horizon"}}
	gurenRecord   = record{ID: 1, TrackName: "Guren no Yumiya", ArtistName: "Linked Horizon", PlainLyrics: new("Lyrics")}
)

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
		return http.StatusOK, record{ID: 1038130, TrackName: "Guren no Yumiya", ArtistName: "Linked Horizon", PlainLyrics: new("Lyrics"), SyncedLyrics: new("[00:01.00] Lyrics")}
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
			{ID: 1, TrackName: "Suiren", ArtistName: "Someone Else", PlainLyrics: new("Wrong")},
			{ID: 2, TrackName: "Suiren (Understanding Love)", ArtistName: "Mizuki Nana", PlainLyrics: new("Plain")},
			{ID: 3, TrackName: "Suiren", ArtistName: "Mizuki Nana", PlainLyrics: new("Plain"), SyncedLyrics: new("[00:01.00] Timed")},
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

func TestFindSearchesWhenTheExactMatchFails(t *testing.T) {
	f := &fakeLRCLIB{
		get:    func(url.Values) (int, any) { return http.StatusInternalServerError, nil },
		search: func(url.Values) (int, any) { return http.StatusOK, []record{gurenRecord} },
	}
	s, _ := newService(t, f)

	if l, err := s.Find(t.Context(), gurenNoYumiya); err != nil || l.Plain != "Lyrics" {
		t.Errorf("Find = %+v, %v, want the lyrics found by searching", l, err)
	}
}

func TestFindNeverServesAnInstrumentalVersion(t *testing.T) {
	instrumental := record{ID: 2, TrackName: "Guren no Yumiya (Instrumental)", ArtistName: "Linked Horizon", Instrumental: true}
	f := &fakeLRCLIB{
		get:    func(url.Values) (int, any) { return http.StatusOK, instrumental },
		search: func(url.Values) (int, any) { return http.StatusOK, []record{instrumental} },
	}
	s, _ := newService(t, f)

	if l, err := s.Find(t.Context(), gurenNoYumiya); !errors.Is(err, ErrNotFound) {
		t.Errorf("Find = %+v, %v, want ErrNotFound", l, err)
	}
}

func TestFindPrefersLyricsToAnInstrumentalRecord(t *testing.T) {
	f := &fakeLRCLIB{
		get: func(url.Values) (int, any) {
			return http.StatusOK, record{ID: 2, TrackName: "Guren no Yumiya", ArtistName: "Linked Horizon", Instrumental: true}
		},
		search: func(url.Values) (int, any) { return http.StatusOK, []record{gurenRecord} },
	}
	s, _ := newService(t, f)

	l, err := s.Find(t.Context(), gurenNoYumiya)
	if err != nil {
		t.Fatal(err)
	}
	if l.Instrumental || l.Plain != "Lyrics" {
		t.Errorf("lyrics = %+v, want the record with lyrics", l)
	}
}

func TestFindServesInstrumentalSongs(t *testing.T) {
	song := catalog.Song{ID: 1, Title: "Tank!", Artists: []string{"The Seatbelts"}}
	f := &fakeLRCLIB{search: func(url.Values) (int, any) {
		return http.StatusOK, []record{{ID: 1, TrackName: "Tank!", ArtistName: "The Seatbelts", Instrumental: true}}
	}}
	s, _ := newService(t, f)

	if l, err := s.Find(t.Context(), song); err != nil || !l.Instrumental || l.Plain != "" {
		t.Errorf("Find = %+v, %v, want an instrumental song", l, err)
	}
}

func TestFindLooksUpSongsWithOnlyANativeTitle(t *testing.T) {
	song := catalog.Song{ID: 1, Native: "残響散歌", Artists: []string{"Aimer"}}
	f := &fakeLRCLIB{get: func(q url.Values) (int, any) {
		if q.Get("track_name") != "残響散歌" {
			t.Errorf("get(%v), want the native title", q)
		}
		return http.StatusOK, record{ID: 1, TrackName: "残響散歌", ArtistName: "Aimer", PlainLyrics: new("Lyrics")}
	}}
	s, _ := newService(t, f)

	if l, err := s.Find(t.Context(), song); err != nil || l.Plain != "Lyrics" {
		t.Errorf("Find = %+v, %v, want the lyrics", l, err)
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
		return http.StatusOK, []record{{ID: 9, TrackName: "うちゅうのふしぎ", ArtistName: "Mugendai MewType", PlainLyrics: new("Lyrics")}}
	}}
	s, _ := newService(t, f)

	if l, err := s.Find(t.Context(), song); err != nil || l.Source.Track != "うちゅうのふしぎ" {
		t.Fatalf("Find = %+v, %v", l, err)
	}
}

func TestFindRejectsOtherSongsAndCachesTheMiss(t *testing.T) {
	song := catalog.Song{ID: 1, Title: "GO!!!", Artists: []string{"FLOW"}}
	wrong := record{ID: 7, TrackName: "Go! Go! Drinkers", ArtistName: "FLOW", PlainLyrics: new("Wrong")}
	f := &fakeLRCLIB{
		get:    func(url.Values) (int, any) { return http.StatusOK, wrong },
		search: func(url.Values) (int, any) { return http.StatusOK, []record{wrong} },
	}
	s, clock := newService(t, f)

	if _, err := s.Find(t.Context(), song); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	calls := f.calls.Load()

	// The miss is cached until missTTL, then LRCLIB is asked again.
	if _, err := s.Find(t.Context(), song); !errors.Is(err, ErrNotFound) || f.calls.Load() != calls {
		t.Errorf("cached miss: %v, %d calls, want no new call", err, f.calls.Load()-calls)
	}
	*clock = clock.Add(missTTL + time.Hour)
	if _, err := s.Find(t.Context(), song); !errors.Is(err, ErrNotFound) || f.calls.Load() == calls {
		t.Errorf("expired miss: %v, want LRCLIB to be asked again", err)
	}
}

func TestFindDoesNotCacheFailures(t *testing.T) {
	// The searches find nothing, but the exact match failed, so the song may
	// still have lyrics.
	f := &fakeLRCLIB{get: func(url.Values) (int, any) { return http.StatusTooManyRequests, nil }}
	s, _ := newService(t, f)

	var calls [2]int32
	for i := range calls {
		if _, err := s.Find(t.Context(), gurenNoYumiya); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
		calls[i] = f.calls.Load()
	}
	if calls[1] != 2*calls[0] {
		t.Errorf("calls = %v, want LRCLIB to be asked again", calls)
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
		return http.StatusOK, gurenRecord
	}}
	s, clock := newService(t, f)

	if _, err := s.Find(t.Context(), gurenNoYumiya); err != nil {
		t.Fatal(err)
	}

	healthy = false
	*clock = clock.Add(foundTTL + time.Hour)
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

func TestFindStartsNoLookupWhenCanceled(t *testing.T) {
	f := &fakeLRCLIB{}
	s, _ := newService(t, f)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := s.Find(ctx, gurenNoYumiya); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
	if f.calls.Load() != 0 {
		t.Errorf("calls = %d, want none", f.calls.Load())
	}
}

func TestFindFinishesLookupsItStopsWaitingFor(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	f := &fakeLRCLIB{get: func(url.Values) (int, any) {
		close(started)
		<-release
		return http.StatusOK, gurenRecord
	}}
	s, _ := newService(t, f)

	// The caller gives up while LRCLIB is answering.
	ctx, cancel := context.WithCancel(t.Context())
	errs := make(chan error, 1)
	go func() {
		_, err := s.Find(ctx, gurenNoYumiya)
		errs <- err
	}()
	<-started
	cancel()
	if err := <-errs; !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}

	// The lookup still completes, and the next caller gets its result
	// without asking LRCLIB again.
	close(release)
	if l, err := s.Find(t.Context(), gurenNoYumiya); err != nil || l.Plain != "Lyrics" {
		t.Errorf("Find = %+v, %v, want the lyrics of the first lookup", l, err)
	}
	if f.calls.Load() != 1 {
		t.Errorf("calls = %d, want a single lookup", f.calls.Load())
	}
}
