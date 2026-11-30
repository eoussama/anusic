// Package catalog turns the AnimeThemes data into the anime catalog that
// Anusic serves, and keeps it fresh.
package catalog

// The types below are the public shape of the v1 API, and their struct tags
// document it: the OpenAPI document is generated from the json, doc, example,
// enum, and format tags. Fields added in 0.2.0 did not exist in 0.1.0 and are
// purely additive.

// Theme types, as exposed by the v1 API.
const (
	ThemeTypeOP     = 0
	ThemeTypeED     = 1
	ThemeTypeInsert = 2 // Added in 0.2.0.
)

// DefaultCollection names the collection of themes that belong to the
// original release rather than a variant such as an English version.
const DefaultCollection = "Original Japanese Version"

// AnimeSummary is an anime without its themes, as listed by the v1 API.
type AnimeSummary struct {
	ID         int      `json:"id" doc:"MyAnimeList ID." example:"1"`
	Name       string   `json:"name" doc:"Romaji title." example:"Cowboy Bebop"`
	AltNames   []string `json:"altNames,omitempty" doc:"Other titles, such as the English and Japanese ones. Omitted when there are none."`
	Year       int      `json:"year" doc:"Release year." example:"1998"`
	Slug       string   `json:"slug" doc:"AnimeThemes slug. Added in 0.2.0." example:"cowboy_bebop"`
	Season     string   `json:"season,omitempty" doc:"Release season. Added in 0.2.0." enum:"WINTER,SPRING,SUMMER,FALL"`
	Format     string   `json:"format,omitempty" doc:"Media format. Added in 0.2.0." enum:"TV,TV_SHORT,OVA,MOVIE,SPECIAL,ONA"`
	Cover      string   `json:"cover,omitempty" doc:"Link to the cover art. Added in 0.2.0." format:"uri"`
	Franchises []string `json:"franchises,omitempty" doc:"Slugs of the franchises the anime belongs to, sorted. Omitted when it belongs to none. Added in 0.2.0." example:"shingeki_no_kyojin"`
}

// FranchiseSummary is a franchise without its anime, as listed by the v1 API.
type FranchiseSummary struct {
	Slug       string `json:"slug" doc:"Identifier of the franchise, from AnimeThemes." example:"shingeki_no_kyojin"`
	Name       string `json:"name" doc:"Romaji name of the franchise." example:"Shingeki no Kyojin"`
	AnimeCount int    `json:"animeCount" doc:"Number of anime in the franchise." example:"5"`
}

// Franchise is a franchise, such as Gundam or Fate, and its anime.
type Franchise struct {
	FranchiseSummary
	Anime []AnimeSummary `json:"anime" doc:"Anime of the franchise, from the oldest to the newest."`
}

// Summary returns the franchise without its anime, as listed by the v1 API.
func (f *Franchise) Summary() FranchiseSummary {
	return f.FranchiseSummary
}

// Anime is an anime, identified by its MyAnimeList ID, and its themes.
type Anime struct {
	AnimeSummary
	Collections []Collection `json:"collections,omitempty" doc:"Themes grouped by release. Omitted when the anime has no themes."`
}

// Collection groups the themes of a release, such as the original version or
// an English version.
type Collection struct {
	Name   string  `json:"name,omitempty" doc:"Name of the release. Themes of the original release are in the Original Japanese Version collection." example:"English Version"`
	Themes []Theme `json:"themes"`
}

// Theme is a version of an opening, ending, or insert song.
type Theme struct {
	Name        string   `json:"name" doc:"Song title." example:"Tank!"`
	Type        int      `json:"type" doc:"0 for an opening, 1 for an ending, and 2 for an insert song, which was added in 0.2.0." enum:"0,1,2"`
	Order       int      `json:"order" doc:"Position among the themes of the same type, starting at 1." example:"1"`
	Version     int      `json:"version" doc:"Version of the theme, starting at 1." example:"1"`
	Episodes    []string `json:"episodes" doc:"Episodes or ranges of episodes the theme plays in." example:"1-12,14-25"`
	IsNSFW      bool     `json:"isNSFW" doc:"Whether the theme is not safe for work."`
	HasSpoilers bool     `json:"hasSpoilers" doc:"Whether the theme contains spoilers."`
	Artists     []string `json:"artists,omitempty" doc:"Performers of the song. Omitted when unknown. Added in 0.2.0." example:"The Seatbelts"`
	SongID      int      `json:"songId,omitempty" doc:"AnimeThemes ID of the song, to get its lyrics from /api/v1/songs/{id}/lyrics. Omitted when the song is unknown. Added in 0.2.0." example:"5279"`
	Sources     []Source `json:"sources,omitempty" doc:"Videos of the theme. Omitted when there are none."`
}

// Source is a video of a theme.
type Source struct {
	Link         string   `json:"link" doc:"Link to the video, hosted by AnimeThemes." format:"uri" example:"https://v.animethemes.moe/CowboyBebop-OP1.webm"`
	Format       string   `json:"format" doc:"File format of the video." example:"webm"`
	Resolution   string   `json:"resolution" doc:"Vertical resolution, or an empty string when unknown." example:"1080"`
	HasLyrics    bool     `json:"hasLyrics" doc:"Whether the video shows lyrics."`
	IsTransition bool     `json:"isTransition" doc:"Whether the video overlaps with a transition."`
	IsOver       bool     `json:"isOver" doc:"Whether the video plays over episode content."`
	Tags         []string `json:"tags,omitempty" doc:"Traits of the video: NC for creditless, its source such as BD or DVD, Subbed, and Uncen." example:"NC,BD"`
	Audio        string   `json:"audio,omitempty" doc:"Link to the audio-only version, hosted by AnimeThemes. Added in 0.2.0." format:"uri" example:"https://a.animethemes.moe/CowboyBebop-OP1.ogg"`
}

// Song is a song used by themes, with what is needed to find its lyrics.
// It is not part of the v1 API itself.
type Song struct {
	ID      int
	Title   string   // Romaji title.
	Native  string   // Native title, if known.
	Artists []string // Romaji names of the performers, in credit order.
	Aliases []string // Native names of the performers, if known.
}

// Summary returns the anime without its themes, as listed by the v1 API.
func (a *Anime) Summary() AnimeSummary {
	return a.AnimeSummary
}
