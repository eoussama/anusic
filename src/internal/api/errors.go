package api

import "net/http"

// retryAfterSeconds is how long clients are told to wait before trying again.
const retryAfterSeconds = 60

// errorKind is an error the API answers with: its HTTP status, its name, and
// whether the client is told when to try again. Each error is declared once,
// below, and both the handlers and the API reference use it.
type errorKind struct {
	status     int
	name       errorName
	retryAfter bool
}

var (
	errAnimeNotFound     = newError(http.StatusNotFound, "AnimeNotFound", false)
	errFranchiseNotFound = newError(http.StatusNotFound, "FranchiseNotFound", false)
	errSongNotFound      = newError(http.StatusNotFound, "SongNotFound", false)
	errLyricsNotFound    = newError(http.StatusNotFound, "LyricsNotFound", false)
	errLyricsUnavailable = newError(http.StatusBadGateway, "LyricsSourceUnavailable", true)
	errCatalogNotReady   = newError(http.StatusServiceUnavailable, "CatalogNotReady", true)
	errRouteNotFound     = newError(http.StatusNotFound, "RouteNotFound", false)
	errInternal          = newError(http.StatusInternalServerError, "InternalError", false)
)

// errorKinds lists every error declared with newError.
var errorKinds []errorKind

func newError(status int, name errorName, retryAfter bool) errorKind {
	k := errorKind{status: status, name: name, retryAfter: retryAfter}
	errorKinds = append(errorKinds, k)
	return k
}

// envelope wraps the error in the response envelope.
func (k errorKind) envelope(description string) envelope {
	return envelope{
		Status:   k.status,
		HasError: true,
		Error:    &Error{Name: k.name, Description: description},
	}
}

// errorName is the machine-readable name of an error.
type errorName string

// Enum lists every error name, so the API reference documents them all.
func (errorName) Enum() []any {
	names := make([]any, 0, len(errorKinds))
	for _, k := range errorKinds {
		names = append(names, string(k.name))
	}
	return names
}
