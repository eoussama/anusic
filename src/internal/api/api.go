// Package api serves the Anusic HTTP API.
package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/eoussama/anusic/src/internal/catalog"
)

// Info describes the running service.
type Info struct {
	Name       string
	Author     string
	Repository string
	Release    string
}

// Options configures the API.
type Options struct {
	// Info describes the running service.
	Info Info

	// StaleAfter is the age after which the health check reports the catalog
	// as stale. Zero disables the check.
	StaleAfter time.Duration

	// Logger receives request logs.
	Logger *slog.Logger
}

// Server serves the API from the current catalog.
type Server struct {
	store      *catalog.Store
	info       Info
	staleAfter time.Duration
	logger     *slog.Logger
}

// NewHandler returns the HTTP handler of the API.
func NewHandler(store *catalog.Store, opts Options) http.Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	s := &Server{store: store, info: opts.Info, staleAfter: opts.StaleAfter, logger: logger}

	mux := http.NewServeMux()
	for _, r := range s.routes() {
		mux.HandleFunc("GET "+r.path, r.handler)
		mux.HandleFunc("GET "+r.path+"/{$}", r.handler)
	}
	mux.HandleFunc("/", s.notFound)

	return recoverer(logger, logRequests(logger, cors(mux)))
}

// route is a GET route of the API. Paths use the same {param} syntax as
// OpenAPI, so they can be checked against docs/openapi.json.
type route struct {
	path    string
	handler http.HandlerFunc
}

// routes lists every route of the API. Each one also answers with a trailing
// slash.
func (s *Server) routes() []route {
	return []route{
		{"/healthz", s.health},
		{"/api", s.index},
		{"/api/v1", s.v1Index},
		{"/api/v1/anime", s.v1AnimeList},
		{"/api/v1/anime/{id}", s.v1Anime},
	}
}

// envelope is the response format shared by every API route.
type envelope struct {
	Status   int       `json:"status"`
	HasError bool      `json:"hasError"`
	Error    *apiError `json:"error,omitempty"`
	Data     any       `json:"data,omitempty"`
}

type apiError struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *Server) ok(w http.ResponseWriter, data any) {
	s.write(w, http.StatusOK, envelope{Status: http.StatusOK, Data: data})
}

func (s *Server) fail(w http.ResponseWriter, status int, name, description string) {
	s.write(w, status, envelope{
		Status:   status,
		HasError: true,
		Error:    &apiError{Name: name, Description: description},
	})
}

func (s *Server) write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		s.logger.Warn("writing response", "error", err)
	}
}

// catalog returns the current catalog, or answers with an error when the
// first sync has not completed yet.
func (s *Server) catalog(w http.ResponseWriter) (*catalog.Catalog, bool) {
	c := s.store.Catalog()
	if c == nil {
		w.Header().Set("Retry-After", "60")
		s.fail(w, http.StatusServiceUnavailable, "CatalogNotReady", "The catalog is still being synced, try again in a minute")
		return nil, false
	}
	return c, true
}

// health reports the state of the catalog. It always answers 200 while the
// process runs, so container hosts never restart Anusic over a stale catalog
// it can still serve; monitors should check the stale field instead.
func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	health := struct {
		Status   string     `json:"status"`
		Ready    bool       `json:"ready"`
		Stale    bool       `json:"stale"`
		Anime    int        `json:"anime"`
		SyncedAt *time.Time `json:"syncedAt,omitempty"`
	}{Status: "ok"}

	if c := s.store.Catalog(); c != nil {
		syncedAt := c.SyncedAt()
		health.Ready = true
		health.Stale = s.staleAfter > 0 && time.Since(syncedAt) > s.staleAfter
		health.Anime = c.Len()
		health.SyncedAt = &syncedAt
	}

	s.write(w, http.StatusOK, health)
}

func (s *Server) index(w http.ResponseWriter, _ *http.Request) {
	s.ok(w, struct {
		Name       string `json:"name"`
		Author     string `json:"author"`
		Repository string `json:"repository"`
		Release    string `json:"release"`
	}{s.info.Name, s.info.Author, s.info.Repository, s.info.Release})
}

func (s *Server) v1Index(w http.ResponseWriter, _ *http.Request) {
	s.ok(w, struct {
		Name       string `json:"name"`
		Author     string `json:"author"`
		Repository string `json:"repository"`
		Version    int    `json:"version"`
	}{s.info.Name, s.info.Author, s.info.Repository, 1})
}

func (s *Server) v1AnimeList(w http.ResponseWriter, r *http.Request) {
	c, ok := s.catalog(w)
	if !ok {
		return
	}

	query := r.URL.Query()
	matches := c.Filter(query.Get("name"), query.Get("year"))

	list := make([]catalog.Anime, 0, len(matches))
	for _, a := range matches {
		list = append(list, a.Summary())
	}

	s.ok(w, list)
}

func (s *Server) v1Anime(w http.ResponseWriter, r *http.Request) {
	raw := r.PathValue("id")
	id, err := strconv.Atoi(raw)
	if err != nil || id < 0 {
		s.fail(w, http.StatusNotFound, "AnimeNotFound", "ID "+strconv.Quote(raw)+" does not match any Anime title")
		return
	}

	c, ok := s.catalog(w)
	if !ok {
		return
	}

	anime, found := c.Get(id)
	if !found {
		s.fail(w, http.StatusNotFound, "AnimeNotFound", "ID "+strconv.Itoa(id)+" does not match any Anime title")
		return
	}

	s.ok(w, anime)
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.fail(w, http.StatusNotFound, "RouteNotFound", "No route matches "+r.Method+" "+r.URL.Path)
}
