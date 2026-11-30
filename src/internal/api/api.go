// Package api serves the Anusic HTTP API.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"
	"weak"

	"github.com/eoussama/anusic/src/internal/catalog"
	"github.com/eoussama/anusic/src/internal/lyrics"
)

// The identity of the service, served by GET /api and in the OpenAPI document.
const (
	Name       = "Anusic"
	Author     = "eoussama"
	Repository = "https://github.com/eoussama/anusic"
)

// Info describes the running service. It is the data of GET /api.
type Info struct {
	Name       string `json:"name" example:"Anusic"`
	Author     string `json:"author" example:"eoussama"`
	Repository string `json:"repository" format:"uri" example:"https://github.com/eoussama/anusic"`
	Release    string `json:"release" doc:"Release of the running service." example:"0.2.0"`
}

// VersionInfo describes version 1 of the API.
type VersionInfo struct {
	Name       string `json:"name" example:"Anusic"`
	Author     string `json:"author" example:"eoussama"`
	Repository string `json:"repository" format:"uri" example:"https://github.com/eoussama/anusic"`
	Version    int    `json:"version" doc:"Version of the API." example:"1"`
}

// Health reports the state of the catalog.
type Health struct {
	Status   string     `json:"status" doc:"Always ok while the service runs." enum:"ok"`
	Ready    bool       `json:"ready" doc:"Whether the first sync has completed."`
	Stale    bool       `json:"stale" doc:"Whether the last successful sync is older than the configured threshold, twice the sync interval by default. It usually means AnimeThemes has been unreachable or has changed its API."`
	Anime    int        `json:"anime" doc:"Number of anime in the catalog." example:"5021"`
	SyncedAt *time.Time `json:"syncedAt,omitempty" doc:"When the catalog was synced. Omitted until the first sync completes."`
}

// Error describes why a request failed.
type Error struct {
	Name        errorName `json:"name" doc:"Machine-readable error name."`
	Description string    `json:"description" doc:"Human-readable explanation."`
}

// envelope is the response format shared by the /api routes, except for the
// OpenAPI document.
type envelope struct {
	Status   int    `json:"status"`
	HasError bool   `json:"hasError"`
	Error    *Error `json:"error,omitempty"`
	Data     any    `json:"data,omitempty"`
}

// Options configures the API.
type Options struct {
	// Release is the version of the running service.
	Release string

	// StaleAfter is the age after which the health check reports the catalog
	// as stale. Zero disables the check.
	StaleAfter time.Duration

	// Lyrics finds the lyrics of songs.
	Lyrics LyricsFinder

	// Logger receives request logs.
	Logger *slog.Logger
}

// LyricsFinder finds the lyrics of songs. It returns lyrics.ErrNotFound when
// a song has none.
type LyricsFinder interface {
	Find(ctx context.Context, song catalog.Song) (*lyrics.Lyrics, error)
}

// lyricsTimeout bounds how long a request waits for lyrics, including the wait
// for other lookups, well within the server's write timeout. A lookup still
// running then completes on its own, and its result is cached.
const lyricsTimeout = 20 * time.Second

// Server serves the API from the current catalog.
type Server struct {
	store      *catalog.Store
	info       Info
	staleAfter time.Duration
	lyrics     LyricsFinder
	spec       []byte
	logger     *slog.Logger

	// The unfiltered lists are the same for every request on a catalog, so
	// they are encoded once per catalog.
	animeList, franchiseList listCache
}

// NewHandler returns the HTTP handler of the API.
func NewHandler(store *catalog.Store, opts Options) http.Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	// The document only depends on the code, which the tests cover, so a
	// failure here is a programming error.
	spec, err := OpenAPI(SpecOptions{Release: opts.Release})
	if err != nil {
		panic(fmt.Sprintf("api: generating the OpenAPI document: %v", err))
	}

	s := &Server{
		store:      store,
		info:       Info{Name: Name, Author: Author, Repository: Repository, Release: opts.Release},
		staleAfter: opts.StaleAfter,
		lyrics:     opts.Lyrics,
		spec:       spec,
		logger:     logger,
	}

	mux := http.NewServeMux()
	for _, r := range s.routes() {
		mux.HandleFunc("GET "+r.path, r.handler)
		mux.HandleFunc("GET "+r.path+"/{$}", r.handler)
	}
	mux.HandleFunc("/", s.notFound)

	return recoverer(logger, logRequests(logger, cors(mux)))
}

// route is a GET route of the API, along with its documentation. Paths use
// the same {param} syntax as OpenAPI.
type route struct {
	path    string
	handler http.HandlerFunc
	op      operation
}

// routes lists every route of the API, in the order they are documented.
// Each one also answers with a trailing slash.
func (s *Server) routes() []route {
	return []route{
		{"/api/v1/anime", s.v1AnimeList, operation{
			id:          "listAnime",
			tag:         tagAnime,
			summary:     "List anime",
			description: "Returns every anime matching the filters, sorted by name, without their themes. Without filters, the whole catalog is returned.",
			params: []param{
				{"name", "query", "Words that must all appear, in order and regardless of case, in the name or one of the alternative names of an anime.", "titan"},
				{"year", "query", "Comma-separated release years. An anime matches when it was released in any of them.", "2013,2019"},
			},
			responses: []response{
				ok[[]catalog.AnimeSummary]("The matching anime. The list is empty when nothing matches."),
				notReady,
			},
		}},
		{"/api/v1/anime/{id}", s.v1Anime, operation{
			id:          "getAnime",
			tag:         tagAnime,
			summary:     "Get an anime",
			description: "Returns an anime and its themes, grouped into collections. Anime that AnimeThemes splits in several parts, such as the two halves of a film, are merged under their shared MyAnimeList ID.",
			params: []param{
				{"id", "path", "MyAnimeList ID of the anime.", 1},
			},
			responses: []response{
				ok[catalog.Anime]("The anime and its themes."),
				failure("No anime has this MyAnimeList ID.", errAnimeNotFound),
				notReady,
			},
		}},
		{"/api/v1/franchises", s.v1FranchiseList, operation{
			id:          "listFranchises",
			tag:         tagFranchises,
			summary:     "List franchises",
			description: "Returns every franchise matching the search, sorted by name, without their anime. Without a search, every franchise is returned.",
			params: []param{
				{"name", "query", "Words that must all appear, in order and regardless of case, in the name of a franchise or in the name or one of the alternative names of one of its anime. Searching for a crossover anime returns every franchise it belongs to.", "titan"},
			},
			responses: []response{
				ok[[]catalog.FranchiseSummary]("The matching franchises. The list is empty when nothing matches."),
				notReady,
			},
		}},
		{"/api/v1/franchises/{slug}", s.v1Franchise, operation{
			id:          "getFranchise",
			tag:         tagFranchises,
			summary:     "Get a franchise",
			description: "Returns a franchise and its anime, from the oldest to the newest. Franchises come from AnimeThemes series.",
			params: []param{
				{"slug", "path", "Slug of the franchise.", "shingeki_no_kyojin"},
			},
			responses: []response{
				ok[catalog.Franchise]("The franchise and its anime."),
				failure("No franchise has this slug.", errFranchiseNotFound),
				notReady,
			},
		}},
		{"/api/v1/songs/{id}/lyrics", s.v1Lyrics, operation{
			id:          "getLyrics",
			tag:         tagLyrics,
			summary:     "Get the lyrics of a song",
			description: "Returns the lyrics of a song, by the songId of its themes. Lyrics come from LRCLIB, a free and open lyrics database, and only songs whose title and performer match exactly are served. They are fetched on the first request, which can take a few seconds, then cached. Songs without a performer credit are never looked up, so lyrics are available for roughly a quarter of songs, mostly the popular ones. Lyrics remain the property of their authors.",
			params: []param{
				{"id", "path", "AnimeThemes ID of the song, given as songId on themes.", 5279},
			},
			responses: []response{
				ok[lyrics.Lyrics]("The lyrics of the song."),
				failure("No theme uses a song with this ID, or LRCLIB has no lyrics for it.", errSongNotFound, errLyricsNotFound),
				failure("LRCLIB could not be reached, or did not answer in time. A lookup still running completes in the background, so try again after the delay given by Retry-After.", errLyricsUnavailable),
				notReady,
			},
		}},
		{"/api", s.index, operation{
			id:          "getInfo",
			tag:         tagService,
			summary:     "Service information",
			description: "Returns the name and release of the running service.",
			responses:   []response{ok[Info]("Information about the service.")},
		}},
		{"/api/v1", s.v1Index, operation{
			id:          "getVersionInfo",
			tag:         tagService,
			summary:     "API version information",
			description: "Returns the name of the service and the version of the API.",
			responses:   []response{ok[VersionInfo]("Information about version 1 of the API.")},
		}},
		{"/api/openapi.json", s.openAPI, operation{
			id:          "getOpenAPI",
			tag:         tagService,
			summary:     "OpenAPI document",
			description: "Returns this API reference as an OpenAPI 3.1 document, generated from the code of the running service.",
			responses:   []response{plain[map[string]any]("The OpenAPI document.")},
		}},
		{"/healthz", s.health, operation{
			id:          "getHealth",
			tag:         tagService,
			summary:     "Health check",
			description: "Reports the state of the catalog, outside of the usual envelope. It always answers 200 while the service runs, since a stale catalog is still served. Monitors should check stale instead.",
			responses:   []response{plain[Health]("The state of the catalog.")},
		}},
	}
}

func (s *Server) ok(w http.ResponseWriter, data any) {
	s.write(w, http.StatusOK, envelope{Status: http.StatusOK, Data: data})
}

// fail answers with an error, telling the client when to try again if the
// error calls for it.
func (s *Server) fail(w http.ResponseWriter, kind errorKind, description string) {
	if kind.retryAfter {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds))
	}
	s.write(w, kind.status, kind.envelope(description))
}

func (s *Server) write(w http.ResponseWriter, status int, body any) {
	if err := writeJSON(w, status, body); err != nil {
		s.logger.Warn("writing response", "error", err)
	}
}

// writeJSON writes a JSON response.
func writeJSON(w http.ResponseWriter, status int, body any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(body)
}

// catalog returns the current catalog, or answers with an error when the
// first sync has not completed yet.
func (s *Server) catalog(w http.ResponseWriter) (*catalog.Catalog, bool) {
	c := s.store.Catalog()
	if c == nil {
		s.fail(w, errCatalogNotReady, "The catalog is still being synced, try again in a minute")
		return nil, false
	}
	return c, true
}

// pathID returns a path parameter that must be a positive integer.
func pathID(r *http.Request, name string) (int, bool) {
	id, err := strconv.Atoi(r.PathValue(name))
	return id, err == nil && id > 0
}

// listCache holds the encoded response of an unfiltered list for the catalog
// it was built from. Catalogs never change once built, so the response only
// needs encoding again after a sync. The catalog is referenced weakly, so the
// cache never keeps a replaced catalog alive.
type listCache struct {
	mu      sync.Mutex
	catalog weak.Pointer[catalog.Catalog]
	body    []byte
}

// serve answers with the list of c, encoding it with list only when c is not
// the catalog the cached response was built from.
func (l *listCache) serve(s *Server, w http.ResponseWriter, c *catalog.Catalog, list func() any) {
	l.mu.Lock()
	if key := weak.Make(c); l.body == nil || l.catalog != key {
		body, err := json.Marshal(envelope{Status: http.StatusOK, Data: list()})
		if err != nil {
			l.mu.Unlock()
			s.logger.Error("encoding a list", "error", err)
			s.fail(w, errInternal, "Internal server error")
			return
		}
		l.catalog, l.body = key, append(body, '\n')
	}
	body := l.body
	l.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(body); err != nil {
		s.logger.Warn("writing response", "error", err)
	}
}

// health reports the state of the catalog. It always answers 200 while the
// process runs, so container hosts never restart Anusic over a stale catalog
// it can still serve; monitors should check the stale field instead.
func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	health := Health{Status: "ok"}

	if c := s.store.Catalog(); c != nil {
		syncedAt := c.SyncedAt()
		health.Ready = true
		health.Stale = s.staleAfter > 0 && time.Since(syncedAt) > s.staleAfter
		health.Anime = c.Len()
		health.SyncedAt = &syncedAt
	}

	s.write(w, http.StatusOK, health)
}

func (s *Server) openAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(s.spec); err != nil {
		s.logger.Warn("writing response", "error", err)
	}
}

func (s *Server) index(w http.ResponseWriter, _ *http.Request) {
	s.ok(w, s.info)
}

func (s *Server) v1Index(w http.ResponseWriter, _ *http.Request) {
	s.ok(w, VersionInfo{Name: s.info.Name, Author: s.info.Author, Repository: s.info.Repository, Version: 1})
}

func (s *Server) v1AnimeList(w http.ResponseWriter, r *http.Request) {
	c, ok := s.catalog(w)
	if !ok {
		return
	}

	query := r.URL.Query()
	name, years := query.Get("name"), query.Get("year")
	if name == "" && years == "" {
		s.animeList.serve(s, w, c, func() any { return c.Filter("", "") })
		return
	}

	s.ok(w, c.Filter(name, years))
}

func (s *Server) v1Anime(w http.ResponseWriter, r *http.Request) {
	id, valid := pathID(r, "id")
	if !valid {
		s.fail(w, errAnimeNotFound, "ID "+strconv.Quote(r.PathValue("id"))+" does not match any Anime title")
		return
	}

	c, ok := s.catalog(w)
	if !ok {
		return
	}

	anime, found := c.Get(id)
	if !found {
		s.fail(w, errAnimeNotFound, "ID "+strconv.Itoa(id)+" does not match any Anime title")
		return
	}

	s.ok(w, anime)
}

func (s *Server) v1FranchiseList(w http.ResponseWriter, r *http.Request) {
	c, ok := s.catalog(w)
	if !ok {
		return
	}

	name := r.URL.Query().Get("name")
	if name == "" {
		s.franchiseList.serve(s, w, c, func() any { return c.FilterFranchises("") })
		return
	}

	s.ok(w, c.FilterFranchises(name))
}

func (s *Server) v1Franchise(w http.ResponseWriter, r *http.Request) {
	c, ok := s.catalog(w)
	if !ok {
		return
	}

	slug := r.PathValue("slug")
	franchise, found := c.Franchise(slug)
	if !found {
		s.fail(w, errFranchiseNotFound, "Slug "+strconv.Quote(slug)+" does not match any franchise")
		return
	}

	s.ok(w, franchise)
}

func (s *Server) v1Lyrics(w http.ResponseWriter, r *http.Request) {
	id, valid := pathID(r, "id")
	if !valid {
		s.fail(w, errSongNotFound, "ID "+strconv.Quote(r.PathValue("id"))+" does not match any song")
		return
	}

	c, ok := s.catalog(w)
	if !ok {
		return
	}

	// Only songs of the catalog are looked up, so a request can never make
	// Anusic query LRCLIB for arbitrary input.
	song, found := c.Song(id)
	if !found {
		s.fail(w, errSongNotFound, "ID "+strconv.Itoa(id)+" does not match any song")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), lyricsTimeout)
	defer cancel()

	l, err := s.findLyrics(ctx, song)
	switch {
	case errors.Is(err, lyrics.ErrNotFound):
		s.fail(w, errLyricsNotFound, "No lyrics were found for song "+strconv.Itoa(id))
	case err != nil:
		s.fail(w, errLyricsUnavailable, "The lyrics source could not be reached in time, try again in a minute")
	default:
		s.ok(w, l)
	}
}

func (s *Server) findLyrics(ctx context.Context, song catalog.Song) (*lyrics.Lyrics, error) {
	if s.lyrics == nil {
		return nil, lyrics.ErrUnavailable
	}
	return s.lyrics.Find(ctx, song)
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.fail(w, errRouteNotFound, "No route matches "+r.Method+" "+r.URL.Path)
}
