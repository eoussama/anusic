package catalog

import (
	"cmp"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/eoussama/anusic/src/internal/animethemes"
)

// malSite is the AnimeThemes resource site of MyAnimeList.
const malSite = "MAL"

// performanceRole is the AnimeThemes staff role of a song's performers.
const performanceRole = "Performance"

// themeTypes maps AnimeThemes theme types to v1 theme types.
var themeTypes = map[string]int{
	"OP": ThemeTypeOP,
	"ED": ThemeTypeED,
	"IN": ThemeTypeInsert,
}

// malIDs returns the distinct MyAnimeList IDs of an anime, in upstream order.
func malIDs(a *animethemes.Anime) []int {
	var ids []int
	for _, r := range a.Resources {
		if r.Site != malSite || r.ExternalID == nil || *r.ExternalID <= 0 {
			continue
		}
		if !slices.Contains(ids, *r.ExternalID) {
			ids = append(ids, *r.ExternalID)
		}
	}
	return ids
}

// convertAnime maps an AnimeThemes anime to a v1 anime identified by id.
func convertAnime(a *animethemes.Anime, id int) *Anime {
	anime := &Anime{AnimeSummary: AnimeSummary{
		ID:     id,
		Name:   a.Title.Romaji,
		Year:   a.Year,
		Slug:   a.Slug,
		Season: a.Season,
		Format: a.Format,
		Cover:  cover(a.Images),
	}}
	anime.addNames(a)
	anime.addThemes(a)
	return anime
}

// merge folds another AnimeThemes anime that shares the same MyAnimeList ID
// into this one. AnimeThemes sometimes splits what MyAnimeList lists as a
// single anime, such as the two parts of a film.
func (an *Anime) merge(a *animethemes.Anime) {
	an.addNames(a)
	an.addThemes(a)
}

// addNames records the titles of a as alternative names, skipping duplicates.
func (an *Anime) addNames(a *animethemes.Anime) {
	candidates := []string{a.Title.Romaji, a.Title.English, a.Title.Native}
	for _, s := range a.Synonyms {
		candidates = append(candidates, s.Text)
	}

	for _, name := range candidates {
		name = strings.TrimSpace(name)
		if name == "" || strings.EqualFold(name, an.Name) {
			continue
		}
		if slices.ContainsFunc(an.AltNames, func(n string) bool { return strings.EqualFold(n, name) }) {
			continue
		}
		an.AltNames = append(an.AltNames, name)
	}
}

// addThemes converts the themes of a and files them into collections. The
// original release comes first, followed by variants in order of appearance.
func (an *Anime) addThemes(a *animethemes.Anime) {
	themes := slices.Clone(a.Themes)
	slices.SortStableFunc(themes, func(x, y animethemes.Theme) int {
		return cmp.Or(
			cmp.Compare(themeRank(x.Type), themeRank(y.Type)),
			cmp.Compare(sequence(x), sequence(y)),
			cmp.Compare(x.ID, y.ID),
		)
	})

	for i := range themes {
		t := &themes[i]
		typ, ok := themeTypes[t.Type]
		if !ok {
			continue
		}

		name := DefaultCollection
		if t.Group != nil && strings.TrimSpace(t.Group.Name) != "" {
			name = t.Group.Name
		}
		collection := an.collection(name)

		entries := slices.Clone(t.Entries)
		slices.SortStableFunc(entries, func(x, y animethemes.Entry) int {
			return cmp.Compare(x.Version, y.Version)
		})

		for _, e := range entries {
			collection.Themes = append(collection.Themes, convertTheme(t, &e, typ))
		}
	}

	// Drop collections that ended up without themes.
	an.Collections = slices.DeleteFunc(an.Collections, func(c Collection) bool {
		return len(c.Themes) == 0
	})
}

// collection returns the named collection, creating it if needed. The default
// collection is always kept first.
func (an *Anime) collection(name string) *Collection {
	for i := range an.Collections {
		if an.Collections[i].Name == name {
			return &an.Collections[i]
		}
	}

	c := Collection{Name: name, Themes: []Theme{}}
	if name == DefaultCollection {
		an.Collections = slices.Insert(an.Collections, 0, c)
		return &an.Collections[0]
	}

	an.Collections = append(an.Collections, c)
	return &an.Collections[len(an.Collections)-1]
}

// convertTheme maps an entry of an AnimeThemes theme to a v1 theme.
func convertTheme(t *animethemes.Theme, e *animethemes.Entry, typ int) Theme {
	theme := Theme{
		Type:        typ,
		Order:       sequence(*t),
		Version:     max(e.Version, 1),
		Episodes:    splitList(e.Episodes),
		IsNSFW:      e.NSFW,
		HasSpoilers: e.Spoiler,
		Sources:     []Source{},
	}

	if t.Song != nil {
		theme.Name = cmp.Or(t.Song.Title.Romaji, t.Song.Title.Native)
		theme.Artists = performers(t.Song.Staff)
		theme.SongID = t.Song.ID
	}

	for _, v := range e.Videos.Nodes {
		theme.Sources = append(theme.Sources, convertVideo(&v))
	}

	return theme
}

// convertVideo maps an AnimeThemes video to a v1 source.
func convertVideo(v *animethemes.Video) Source {
	source := Source{
		Link:         v.Link,
		Format:       strings.TrimPrefix(strings.ToLower(path.Ext(v.Basename)), "."),
		HasLyrics:    v.Lyrics,
		IsTransition: v.Overlap == "TRANS",
		IsOver:       v.Overlap == "OVER",
	}

	if v.Resolution != nil {
		source.Resolution = strconv.Itoa(*v.Resolution)
	}
	if v.Audio != nil {
		source.Audio = v.Audio.Link
	}

	// Tags follow the vocabulary of 0.1.0, such as "NC", "BD" or "Subbed".
	if v.NC {
		source.Tags = append(source.Tags, "NC")
	}
	if v.Source != "" {
		source.Tags = append(source.Tags, v.Source)
	}
	if v.Subbed {
		source.Tags = append(source.Tags, "Subbed")
	}
	if v.Uncen {
		source.Tags = append(source.Tags, "Uncen")
	}

	return source
}

// performers returns the distinct names of the artists performing a song.
func performers(staff []animethemes.Staff) []string {
	return performerNames(staff, func(n animethemes.ArtistName) string { return n.Main })
}

// performerAliases returns the distinct native names of the artists
// performing a song.
func performerAliases(staff []animethemes.Staff) []string {
	return performerNames(staff, func(n animethemes.ArtistName) string { return n.Native })
}

func performerNames(staff []animethemes.Staff, name func(animethemes.ArtistName) string) []string {
	var names []string
	for _, s := range staff {
		n := strings.TrimSpace(name(s.Artist.Name))
		if s.Role != performanceRole || n == "" || slices.Contains(names, n) {
			continue
		}
		names = append(names, n)
	}
	return names
}

// convertSong keeps what is needed to find the lyrics of a song.
func convertSong(s *animethemes.Song) *Song {
	return &Song{
		ID:      s.ID,
		Title:   strings.TrimSpace(s.Title.Romaji),
		Native:  strings.TrimSpace(s.Title.Native),
		Artists: performers(s.Staff),
		Aliases: performerAliases(s.Staff),
	}
}

// cover returns the link of the largest available cover.
func cover(images []animethemes.Image) string {
	for _, facet := range []string{"LARGE_COVER", "SMALL_COVER"} {
		for _, img := range images {
			if img.Facet == facet {
				return img.Link
			}
		}
	}
	return ""
}

// splitList splits a comma-separated list, such as "1-12, 14-25".
func splitList(s string) []string {
	items := []string{}
	for item := range strings.SplitSeq(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

// sequence returns the position of a theme among themes of the same type.
func sequence(t animethemes.Theme) int {
	if t.Sequence == nil || *t.Sequence < 1 {
		return 1
	}
	return *t.Sequence
}

// themeRank orders openings before endings before insert songs.
func themeRank(typ string) int {
	if rank, ok := themeTypes[typ]; ok {
		return rank
	}
	return len(themeTypes)
}
