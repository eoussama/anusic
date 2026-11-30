// Package animethemes is a minimal client for the AnimeThemes GraphQL API
// (https://api-docs.animethemes.moe), the data source behind Anusic.
package animethemes

// The types below mirror the subset of the AnimeThemes GraphQL schema that
// Anusic syncs. They are persisted as-is in the local snapshot, so the
// catalog can be rebuilt from disk without contacting the API again.

// Anime is an anime entry and all of its themes.
type Anime struct {
	ID        int              `json:"id"`
	Slug      string           `json:"slug"`
	Year      int              `json:"year"`
	Season    string           `json:"season"`
	Format    string           `json:"format"`
	Title     Title            `json:"title"`
	Synonyms  []Synonym        `json:"synonyms"`
	Resources []Resource       `json:"resourcesV2"`
	Images    []Image          `json:"imagesV2"`
	Series    SeriesConnection `json:"series"`
	Themes    []Theme          `json:"themes"`
}

// SeriesConnection is the paginated list of series an anime belongs to.
type SeriesConnection struct {
	PageInfo PageInfo `json:"pageInfo"`
	Nodes    []Series `json:"nodes"`
}

// Series is a franchise, such as Gundam or Fate.
type Series struct {
	ID    int         `json:"id"`
	Slug  string      `json:"slug"`
	Title SeriesTitle `json:"title"`
}

// SeriesTitle holds the titles of a series.
type SeriesTitle struct {
	Romaji string `json:"romaji"`
}

// Title holds the titles of an anime.
type Title struct {
	Romaji  string `json:"romaji"`
	English string `json:"english"`
	Native  string `json:"native"`
}

// Synonym is an alternative title.
type Synonym struct {
	Text string `json:"text"`
}

// Resource is a link to an external site, such as MyAnimeList.
type Resource struct {
	Site       string `json:"site"`
	ExternalID *int   `json:"externalId"`
	Link       string `json:"link"`
}

// Image is an artwork of an anime, such as its cover.
type Image struct {
	Facet string `json:"facet"`
	Link  string `json:"link"`
}

// Theme is an opening, ending, or insert song of an anime.
type Theme struct {
	ID       int     `json:"id"`
	Type     string  `json:"type"`
	Sequence *int    `json:"sequence"`
	Slug     string  `json:"slug"`
	Group    *Group  `json:"group"`
	Song     *Song   `json:"song"`
	Entries  []Entry `json:"entries"`
}

// Group gathers themes that belong to a variant of an anime, such as its
// English version.
type Group struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// Song is the song used by a theme.
type Song struct {
	ID    int       `json:"id"`
	Title SongTitle `json:"title"`
	Staff []Staff   `json:"staff"`
}

// SongTitle holds the titles of a song.
type SongTitle struct {
	Romaji string `json:"romaji"`
	Native string `json:"native"`
}

// Staff is the credit of an artist on a song.
type Staff struct {
	Role   string `json:"role"`
	As     string `json:"as"`
	Alias  string `json:"alias"`
	Artist Artist `json:"artist"`
}

// Artist is a performer or contributor.
type Artist struct {
	Name ArtistName `json:"name"`
	Slug string     `json:"slug"`
}

// ArtistName holds the names of an artist.
type ArtistName struct {
	Main   string `json:"main"`
	Native string `json:"native"`
}

// Entry is a version of a theme, along with the episodes it airs in.
type Entry struct {
	Version  int             `json:"version"`
	Episodes string          `json:"episodes"`
	NSFW     bool            `json:"nsfw"`
	Spoiler  bool            `json:"spoiler"`
	Notes    string          `json:"notes"`
	Videos   VideoConnection `json:"videos"`
}

// VideoConnection is the paginated list of videos of an entry.
type VideoConnection struct {
	PageInfo PageInfo `json:"pageInfo"`
	Nodes    []Video  `json:"nodes"`
}

// PageInfo describes a page of a cursor-based connection.
type PageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

// Video is an encoded video of a theme entry.
type Video struct {
	Basename   string `json:"basename"`
	Link       string `json:"link"`
	Resolution *int   `json:"resolution"`
	NC         bool   `json:"nc"`
	Subbed     bool   `json:"subbed"`
	Lyrics     bool   `json:"lyrics"`
	Uncen      bool   `json:"uncen"`
	Source     string `json:"source"`
	Overlap    string `json:"overlap"`
	Tags       string `json:"tags"`
	Audio      *Audio `json:"audio"`
}

// Audio is the audio-only rendition of a video.
type Audio struct {
	Link string `json:"link"`
}
