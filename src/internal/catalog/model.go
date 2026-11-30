// Package catalog turns the AnimeThemes data into the anime catalog that
// Anusic serves, and keeps it fresh.
package catalog

// The types below are the public shape of the v1 API. Fields marked as added
// in 0.2.0 did not exist in 0.1.0 and are purely additive.

// Theme types, as exposed by the v1 API.
const (
	ThemeTypeOP     = 0
	ThemeTypeED     = 1
	ThemeTypeInsert = 2 // Added in 0.2.0.
)

// DefaultCollection names the collection of themes that belong to the
// original release rather than a variant such as an English version.
const DefaultCollection = "Original Japanese Version"

// Anime is an anime, identified by its MyAnimeList ID.
type Anime struct {
	ID          int          `json:"id"`
	Name        string       `json:"name"`
	AltNames    []string     `json:"altNames,omitempty"`
	Year        int          `json:"year"`
	Slug        string       `json:"slug"`             // Added in 0.2.0.
	Season      string       `json:"season,omitempty"` // Added in 0.2.0.
	Format      string       `json:"format,omitempty"` // Added in 0.2.0.
	Cover       string       `json:"cover,omitempty"`  // Added in 0.2.0.
	Collections []Collection `json:"collections,omitempty"`
}

// Collection groups the themes of a release, such as the original version or
// an English version.
type Collection struct {
	Name   string  `json:"name,omitempty"`
	Themes []Theme `json:"themes"`
}

// Theme is a version of an opening, ending, or insert song.
type Theme struct {
	Name        string   `json:"name"`
	Type        int      `json:"type"`
	Order       int      `json:"order"`
	Version     int      `json:"version"`
	Episodes    []string `json:"episodes"`
	IsNSFW      bool     `json:"isNSFW"`
	HasSpoilers bool     `json:"hasSpoilers"`
	Artists     []string `json:"artists,omitempty"` // Added in 0.2.0.
	Sources     []Source `json:"sources,omitempty"`
}

// Source is a video of a theme.
type Source struct {
	Link         string   `json:"link"`
	Format       string   `json:"format"`
	Resolution   string   `json:"resolution"`
	HasLyrics    bool     `json:"hasLyrics"`
	IsTransition bool     `json:"isTransition"`
	IsOver       bool     `json:"isOver"`
	Tags         []string `json:"tags,omitempty"`
	Audio        string   `json:"audio,omitempty"` // Added in 0.2.0.
}

// Summary returns the anime without its collections, as listed by the v1 API.
func (a *Anime) Summary() Anime {
	s := *a
	s.Collections = nil
	return s
}
