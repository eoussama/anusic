package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/eoussama/anusic/src/internal/animethemes"
	"github.com/eoussama/anusic/src/internal/catalog"
	"github.com/eoussama/anusic/src/internal/lyrics"
)

func testStore() *catalog.Store {
	return testStoreSyncedAt(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC))
}

func testStoreSyncedAt(syncedAt time.Time) *catalog.Store {
	store := &catalog.Store{}
	store.Set(catalog.Build([]animethemes.Anime{
		{
			ID: 1, Slug: "cowboy_bebop", Year: 1998,
			Title:     animethemes.Title{Romaji: "Cowboy Bebop"},
			Resources: []animethemes.Resource{{Site: "MAL", ExternalID: new(1)}},
			Series:    series("cowboy_bebop", "Cowboy Bebop"),
			Themes: []animethemes.Theme{{
				ID: 10, Type: "OP",
				Song:    testSong(578, "Tank!", "The Seatbelts"),
				Entries: []animethemes.Entry{{Version: 1, Episodes: "1-25"}},
			}},
		},
		{
			ID: 2, Slug: "shingeki_no_kyojin", Year: 2013,
			Title:     animethemes.Title{Romaji: "Shingeki no Kyojin", English: "Attack on Titan"},
			Resources: []animethemes.Resource{{Site: "MAL", ExternalID: new(16498)}},
			Series:    series("shingeki_no_kyojin", "Shingeki no Kyojin"),
			Themes: []animethemes.Theme{
				{ID: 20, Type: "OP", Song: testSong(5279, "Guren no Yumiya", "Linked Horizon"), Entries: []animethemes.Entry{{Version: 1}}},
				{ID: 21, Type: "ED", Song: testSong(5281, "Utsukushiki Zankoku na Sekai", "Youko Hikasa"), Entries: []animethemes.Entry{{Version: 1}}},
			},
		},
	}, syncedAt))
	return store
}

func testSong(id int, title, artist string) *animethemes.Song {
	return &animethemes.Song{
		ID:    id,
		Title: animethemes.SongTitle{Romaji: title},
		Staff: []animethemes.Staff{{Role: "Performance", Artist: animethemes.Artist{Name: animethemes.ArtistName{Main: artist}}}},
	}
}

// fakeLyrics has lyrics for Guren no Yumiya (5279), none for Tank! (578),
// and cannot reach its source for Utsukushiki Zankoku na Sekai (5281).
type fakeLyrics struct{}

func (fakeLyrics) Find(_ context.Context, song catalog.Song) (*lyrics.Lyrics, error) {
	switch song.ID {
	case 5279:
		return &lyrics.Lyrics{
			SongID: 5279,
			Plain:  "Lyrics",
			Synced: "[00:01.00] Lyrics",
			Source: lyrics.LyricsSource{Name: "LRCLIB", URL: "https://lrclib.net/api/get/1038130", Track: song.Title, Artist: song.Artists[0]},
		}, nil
	case 5281:
		return nil, lyrics.ErrUnavailable
	default:
		return nil, lyrics.ErrNotFound
	}
}

func series(slug, name string) animethemes.SeriesConnection {
	return animethemes.SeriesConnection{Nodes: []animethemes.Series{{Slug: slug, Title: animethemes.SeriesTitle{Romaji: name}}}}
}

type result struct {
	Status   int  `json:"status"`
	HasError bool `json:"hasError"`
	Error    *struct {
		Name string `json:"name"`
	} `json:"error"`
	Data json.RawMessage `json:"data"`
}

func get(t *testing.T, h http.Handler, target string) (*httptest.ResponseRecorder, result) {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))

	var res result
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("GET %s: invalid JSON %q: %v", target, rec.Body.String(), err)
	}
	if res.Status != rec.Code {
		t.Errorf("GET %s: body status %d differs from HTTP status %d", target, res.Status, rec.Code)
	}
	return rec, res
}

func newHandler(store *catalog.Store) http.Handler {
	return NewHandler(store, Options{
		Release: "test",
		Lyrics:  fakeLyrics{},
	})
}

func TestIndexes(t *testing.T) {
	h := newHandler(testStore())

	for _, target := range []string{"/api", "/api/"} {
		rec, res := get(t, h, target)
		if rec.Code != http.StatusOK || string(res.Data) != `{"name":"Anusic","author":"eoussama","repository":"https://github.com/eoussama/anusic","release":"test"}` {
			t.Errorf("GET %s = %d %s", target, rec.Code, res.Data)
		}
	}

	for _, target := range []string{"/api/v1", "/api/v1/"} {
		rec, res := get(t, h, target)
		if rec.Code != http.StatusOK || string(res.Data) != `{"name":"Anusic","author":"eoussama","repository":"https://github.com/eoussama/anusic","version":1}` {
			t.Errorf("GET %s = %d %s", target, rec.Code, res.Data)
		}
	}
}

func TestAnimeList(t *testing.T) {
	h := newHandler(testStore())

	tests := []struct {
		target string
		want   int
	}{
		{"/api/v1/anime", 2},
		{"/api/v1/anime/", 2},
		{"/api/v1/anime?name=titan", 1},
		{"/api/v1/anime?year=1998,2013", 2},
		{"/api/v1/anime?name=titan&year=1998", 0},
	}

	for _, tt := range tests {
		rec, res := get(t, h, tt.target)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("GET %s = %d %s", tt.target, rec.Code, rec.Header().Get("Content-Type"))
			continue
		}

		var list []map[string]any
		if err := json.Unmarshal(res.Data, &list); err != nil {
			t.Fatalf("GET %s: %v", tt.target, err)
		}
		if len(list) != tt.want {
			t.Errorf("GET %s returned %d anime, want %d", tt.target, len(list), tt.want)
		}
		for _, a := range list {
			if _, ok := a["collections"]; ok {
				t.Errorf("GET %s: the list includes collections", tt.target)
			}
		}
	}

	// An empty result is still a list.
	_, res := get(t, h, "/api/v1/anime?name=nothing")
	if string(res.Data) != "[]" {
		t.Errorf("empty result = %s, want []", res.Data)
	}
}

func TestAnime(t *testing.T) {
	h := newHandler(testStore())

	for _, target := range []string{"/api/v1/anime/1", "/api/v1/anime/1/"} {
		rec, res := get(t, h, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", target, rec.Code)
		}

		var anime catalog.Anime
		if err := json.Unmarshal(res.Data, &anime); err != nil {
			t.Fatal(err)
		}
		if anime.ID != 1 || anime.Name != "Cowboy Bebop" || len(anime.Collections) != 1 || anime.Collections[0].Themes[0].Name != "Tank!" {
			t.Errorf("GET %s = %+v", target, anime)
		}
	}
}

func TestFranchiseList(t *testing.T) {
	h := newHandler(testStore())

	tests := []struct {
		target string
		want   []string
	}{
		{"/api/v1/franchises", []string{"cowboy_bebop", "shingeki_no_kyojin"}},
		{"/api/v1/franchises/", []string{"cowboy_bebop", "shingeki_no_kyojin"}},
		{"/api/v1/franchises?name=attack+titan", []string{"shingeki_no_kyojin"}},
		{"/api/v1/franchises?name=nothing", []string{}},
	}

	for _, tt := range tests {
		rec, res := get(t, h, tt.target)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d", tt.target, rec.Code)
			continue
		}

		var list []map[string]any
		if err := json.Unmarshal(res.Data, &list); err != nil {
			t.Fatalf("GET %s: %v", tt.target, err)
		}

		slugs := []string{}
		for _, f := range list {
			slugs = append(slugs, f["slug"].(string))
			if _, ok := f["anime"]; ok {
				t.Errorf("GET %s: the list includes the anime", tt.target)
			}
		}
		if !slices.Equal(slugs, tt.want) {
			t.Errorf("GET %s = %q, want %q", tt.target, slugs, tt.want)
		}
	}
}

func TestFranchise(t *testing.T) {
	h := newHandler(testStore())

	rec, res := get(t, h, "/api/v1/franchises/shingeki_no_kyojin")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d", rec.Code)
	}

	var franchise catalog.Franchise
	if err := json.Unmarshal(res.Data, &franchise); err != nil {
		t.Fatal(err)
	}
	if franchise.Name != "Shingeki no Kyojin" || franchise.AnimeCount != 1 || len(franchise.Anime) != 1 || franchise.Anime[0].ID != 16498 {
		t.Errorf("franchise = %+v", franchise)
	}

	// Anime point back to their franchises.
	_, res = get(t, h, "/api/v1/anime/16498")
	var anime catalog.Anime
	if err := json.Unmarshal(res.Data, &anime); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(anime.Franchises, []string{"shingeki_no_kyojin"}) {
		t.Errorf("franchises = %q, want [shingeki_no_kyojin]", anime.Franchises)
	}
}

func TestLyrics(t *testing.T) {
	h := newHandler(testStore())

	for _, target := range []string{"/api/v1/songs/5279/lyrics", "/api/v1/songs/5279/lyrics/"} {
		rec, res := get(t, h, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", target, rec.Code)
		}

		var l lyrics.Lyrics
		if err := json.Unmarshal(res.Data, &l); err != nil {
			t.Fatal(err)
		}
		if l.SongID != 5279 || l.Synced == "" || l.Source.Name != "LRCLIB" {
			t.Errorf("GET %s = %+v", target, l)
		}
	}

	// Themes give the ID of their song.
	_, res := get(t, h, "/api/v1/anime/16498")
	var anime catalog.Anime
	if err := json.Unmarshal(res.Data, &anime); err != nil {
		t.Fatal(err)
	}
	if id := anime.Collections[0].Themes[0].SongID; id != 5279 {
		t.Errorf("songId = %d, want 5279", id)
	}

	tests := []struct {
		target string
		status int
		name   string
	}{
		{"/api/v1/songs/578/lyrics", http.StatusNotFound, "LyricsNotFound"},
		{"/api/v1/songs/999999/lyrics", http.StatusNotFound, "SongNotFound"},
		{"/api/v1/songs/abc/lyrics", http.StatusNotFound, "SongNotFound"},
		{"/api/v1/songs/5281/lyrics", http.StatusBadGateway, "LyricsSourceUnavailable"},
	}
	for _, tt := range tests {
		rec, res := get(t, h, tt.target)
		if rec.Code != tt.status || res.Error == nil || res.Error.Name != tt.name {
			t.Errorf("GET %s = %d %+v, want %d %s", tt.target, rec.Code, res.Error, tt.status, tt.name)
		}
	}
}

func TestNotFound(t *testing.T) {
	h := newHandler(testStore())

	tests := []struct{ target, name string }{
		{"/api/v1/anime/999", "AnimeNotFound"},
		{"/api/v1/anime/abc", "AnimeNotFound"},
		{"/api/v1/franchises/unknown", "FranchiseNotFound"},
		{"/api/v1/logs", "RouteNotFound"},
		{"/nope", "RouteNotFound"},
	}

	for _, tt := range tests {
		rec, res := get(t, h, tt.target)
		if rec.Code != http.StatusNotFound || !res.HasError || res.Error == nil || res.Error.Name != tt.name {
			t.Errorf("GET %s = %d %+v, want 404 %s", tt.target, rec.Code, res.Error, tt.name)
		}
	}
}

func TestCatalogNotReady(t *testing.T) {
	h := newHandler(&catalog.Store{})

	for _, target := range []string{"/api/v1/anime", "/api/v1/anime/1"} {
		rec, res := get(t, h, target)
		if rec.Code != http.StatusServiceUnavailable || res.Error == nil || res.Error.Name != "CatalogNotReady" || rec.Header().Get("Retry-After") == "" {
			t.Errorf("GET %s = %d %+v, want 503 CatalogNotReady", target, rec.Code, res.Error)
		}
	}

	// The indexes do not depend on the catalog.
	if rec, _ := get(t, h, "/api/v1"); rec.Code != http.StatusOK {
		t.Errorf("GET /api/v1 = %d, want 200", rec.Code)
	}
}

func TestHealth(t *testing.T) {
	for _, tt := range []struct {
		store *catalog.Store
		want  string
	}{
		{&catalog.Store{}, `{"status":"ok","ready":false,"stale":false,"anime":0}`},
		{testStore(), `{"status":"ok","ready":true,"stale":false,"anime":2,"syncedAt":"2026-11-30T00:00:00Z"}`},
	} {
		rec := httptest.NewRecorder()
		newHandler(tt.store).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

		if got := rec.Body.String(); rec.Code != http.StatusOK || got != tt.want+"\n" {
			t.Errorf("GET /healthz = %d %s, want %s", rec.Code, got, tt.want)
		}
	}
}

func TestHealthReportsStaleCatalogs(t *testing.T) {
	tests := []struct {
		name       string
		age        time.Duration
		staleAfter time.Duration
		want       bool
	}{
		{"fresh", time.Hour, 48 * time.Hour, false},
		{"stale", 72 * time.Hour, 48 * time.Hour, true},
		{"check disabled", 720 * time.Hour, 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHandler(testStoreSyncedAt(time.Now().Add(-tt.age)), Options{StaleAfter: tt.staleAfter})

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

			var health struct {
				Ready bool `json:"ready"`
				Stale bool `json:"stale"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
				t.Fatal(err)
			}

			// A stale catalog is still served, so the status stays 200.
			if rec.Code != http.StatusOK || !health.Ready || health.Stale != tt.want {
				t.Errorf("GET /healthz = %d %s, want 200 with stale=%v", rec.Code, rec.Body, tt.want)
			}
		})
	}
}

func TestCORS(t *testing.T) {
	h := newHandler(testStore())

	rec, _ := get(t, h, "/api/v1/anime")
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Access-Control-Allow-Origin = %q, want *", got)
	}
	if got := rec.Header().Get("Access-Control-Expose-Headers"); got != "Retry-After" {
		t.Errorf("Access-Control-Expose-Headers = %q, want Retry-After", got)
	}

	req := httptest.NewRequest(http.MethodOptions, "/api/v1/anime", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", "GET")
	pre := httptest.NewRecorder()
	h.ServeHTTP(pre, req)

	if pre.Code != http.StatusNoContent || pre.Header().Get("Access-Control-Allow-Methods") == "" {
		t.Errorf("preflight = %d %v", pre.Code, pre.Header())
	}
}

func TestRecoversFromPanics(t *testing.T) {
	h := recoverer(slog.New(slog.DiscardHandler), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))

	rec, res := get(t, h, "/")
	if rec.Code != http.StatusInternalServerError || res.Error == nil || res.Error.Name != "InternalError" {
		t.Errorf("panic = %d %+v, want 500 InternalError", rec.Code, res.Error)
	}
}
