package catalog

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eoussama/anusic/src/internal/animethemes"
)

// Catalog is an immutable, indexed view of the anime and franchises served by
// the v1 API. It is safe for concurrent use.
type Catalog struct {
	anime      []*entry
	byID       map[int]*entry
	franchises []*franchiseEntry
	bySlug     map[string]*franchiseEntry
	songs      map[int]*Song
	syncedAt   time.Time
	skipped    int
}

// entry is an anime along with its lowercased names, used for searching.
type entry struct {
	anime *Anime
	names []string
}

// franchiseEntry is a franchise along with its anime and the lowercased names
// it can be searched by.
type franchiseEntry struct {
	franchise *Franchise
	members   []*entry
	names     []string
}

// Build creates a catalog from AnimeThemes data.
//
// The v1 API identifies anime by their MyAnimeList ID, so anime are keyed and
// merged accordingly: anime sharing a MyAnimeList ID are merged into one, an
// anime with several MyAnimeList IDs can be looked up by any of them, and the
// rare anime without a MyAnimeList ID are left out.
//
// Franchises come from AnimeThemes series, and are built from the anime of
// the catalog only.
func Build(src []animethemes.Anime, syncedAt time.Time) *Catalog {
	sorted := slices.Clone(src)
	slices.SortStableFunc(sorted, func(x, y animethemes.Anime) int {
		return cmp.Compare(x.ID, y.ID)
	})

	c := &Catalog{
		byID:     make(map[int]*entry, len(sorted)),
		bySlug:   map[string]*franchiseEntry{},
		songs:    map[int]*Song{},
		syncedAt: syncedAt,
	}

	// Other MyAnimeList IDs of an anime are only mapped once every anime is
	// keyed, so an ID that is another anime's own never captures it, whatever
	// the order of the two.
	type alias struct {
		id    int
		entry *entry
	}
	var aliases []alias

	for i := range sorted {
		a := &sorted[i]

		ids := malIDs(a)
		if len(ids) == 0 {
			c.skipped++
			continue
		}

		e, ok := c.byID[ids[0]]
		if ok {
			e.anime.merge(a)
		} else {
			e = &entry{anime: convertAnime(a, ids[0])}
			c.anime = append(c.anime, e)
			c.byID[ids[0]] = e
		}

		for _, id := range ids[1:] {
			aliases = append(aliases, alias{id, e})
		}

		// Every part of a merged anime brings its own series.
		for _, s := range a.Series.Nodes {
			c.link(e, s)
		}

		// Index the songs of the themes served, one per entry, to look up
		// their lyrics.
		for _, t := range a.Themes {
			if _, served := themeTypes[t.Type]; !served || len(t.Entries) == 0 || t.Song == nil || t.Song.ID <= 0 {
				continue
			}
			if _, ok := c.songs[t.Song.ID]; !ok {
				c.songs[t.Song.ID] = convertSong(t.Song)
			}
		}
	}

	for _, a := range aliases {
		if _, ok := c.byID[a.id]; !ok {
			c.byID[a.id] = a.entry
		}
	}

	for _, e := range c.anime {
		slices.Sort(e.anime.Franchises)

		e.names = append(e.names, strings.ToLower(e.anime.Name))
		for _, name := range e.anime.AltNames {
			e.names = append(e.names, strings.ToLower(name))
		}
	}

	// names[0] is the lowercased name.
	slices.SortStableFunc(c.anime, func(x, y *entry) int {
		return cmp.Or(
			cmp.Compare(x.names[0], y.names[0]),
			cmp.Compare(x.anime.Year, y.anime.Year),
			cmp.Compare(x.anime.ID, y.anime.ID),
		)
	})

	c.buildFranchises()
	return c
}

// link records that an anime belongs to a series.
func (c *Catalog) link(e *entry, s animethemes.Series) {
	slug := strings.TrimSpace(s.Slug)
	if slug == "" {
		return
	}

	f, ok := c.bySlug[slug]
	if !ok {
		f = &franchiseEntry{franchise: &Franchise{FranchiseSummary: FranchiseSummary{
			Slug: slug,
			Name: strings.TrimSpace(s.Title.Romaji),
		}}}
		c.bySlug[slug] = f
		c.franchises = append(c.franchises, f)
	}

	if slices.Contains(f.members, e) {
		return
	}
	f.members = append(f.members, e)
	e.anime.Franchises = append(e.anime.Franchises, slug)
}

// buildFranchises fills in the franchises once every anime is complete, since
// franchises hold copies of their anime summaries.
func (c *Catalog) buildFranchises() {
	for _, f := range c.franchises {
		slices.SortStableFunc(f.members, func(x, y *entry) int {
			return cmp.Or(
				cmp.Compare(x.anime.Year, y.anime.Year),
				cmp.Compare(x.names[0], y.names[0]),
				cmp.Compare(x.anime.ID, y.anime.ID),
			)
		})

		f.franchise.AnimeCount = len(f.members)
		f.franchise.Anime = make([]AnimeSummary, 0, len(f.members))
		f.names = []string{strings.ToLower(f.franchise.Name)}

		for _, e := range f.members {
			f.franchise.Anime = append(f.franchise.Anime, e.anime.AnimeSummary)
			f.names = append(f.names, e.names...)
		}
	}

	slices.SortStableFunc(c.franchises, func(x, y *franchiseEntry) int {
		return cmp.Or(
			cmp.Compare(x.names[0], y.names[0]),
			cmp.Compare(x.franchise.Slug, y.franchise.Slug),
		)
	})
}

// Len returns the number of anime in the catalog.
func (c *Catalog) Len() int {
	return len(c.anime)
}

// Skipped returns the number of upstream anime left out of the catalog
// because they have no MyAnimeList ID.
func (c *Catalog) Skipped() int {
	return c.skipped
}

// SyncedAt returns when the underlying data was fetched.
func (c *Catalog) SyncedAt() time.Time {
	return c.syncedAt
}

// Get returns the anime with the given MyAnimeList ID.
func (c *Catalog) Get(id int) (*Anime, bool) {
	e, ok := c.byID[id]
	if !ok {
		return nil, false
	}
	return e.anime, true
}

// Filter returns the anime matching a name and a list of years.
//
// The name matches when all of its words appear, in order and regardless of
// case, in the name or one of the alternative names of an anime. Years are
// comma-separated, such as "2003,2017". An empty filter matches everything.
// Anime are returned without their themes, as listed by the v1 API.
func (c *Catalog) Filter(name, years string) []AnimeSummary {
	words := strings.Fields(strings.ToLower(name))
	yearSet, anyYear := parseYears(years)

	matches := []AnimeSummary{}
	for _, e := range c.anime {
		if (anyYear || yearSet[e.anime.Year]) && matchesAll(e.names, words) {
			matches = append(matches, e.anime.AnimeSummary)
		}
	}
	return matches
}

// Song returns the song with the given AnimeThemes ID, if a theme of the
// catalog uses it.
func (c *Catalog) Song(id int) (Song, bool) {
	s, ok := c.songs[id]
	if !ok {
		return Song{}, false
	}
	return *s, true
}

// FranchiseCount returns the number of franchises in the catalog.
func (c *Catalog) FranchiseCount() int {
	return len(c.franchises)
}

// Franchise returns the franchise with the given slug.
func (c *Catalog) Franchise(slug string) (*Franchise, bool) {
	f, ok := c.bySlug[slug]
	if !ok {
		return nil, false
	}
	return f.franchise, true
}

// FilterFranchises returns the franchises matching a name, sorted by name.
//
// The name matches when all of its words appear, in order and regardless of
// case, in the name of a franchise or in the name or one of the alternative
// names of one of its anime. An empty name matches every franchise.
// Franchises are returned without their anime, as listed by the v1 API.
func (c *Catalog) FilterFranchises(name string) []FranchiseSummary {
	words := strings.Fields(strings.ToLower(name))

	matches := []FranchiseSummary{}
	for _, f := range c.franchises {
		if matchesAll(f.names, words) {
			matches = append(matches, f.franchise.FranchiseSummary)
		}
	}
	return matches
}

// matchesAll reports whether one of the lowercased names contains all the
// words, in order. No words match everything.
func matchesAll(names, words []string) bool {
	return len(words) == 0 || slices.ContainsFunc(names, func(n string) bool {
		return containsInOrder(n, words)
	})
}

// parseYears parses a comma-separated list of years. It reports whether the
// list is empty, in which case any year matches. Invalid years match nothing.
func parseYears(s string) (map[int]bool, bool) {
	if strings.TrimSpace(s) == "" {
		return nil, true
	}

	years := map[int]bool{}
	for _, part := range splitList(s) {
		if year, err := strconv.Atoi(part); err == nil {
			years[year] = true
		}
	}
	return years, false
}

// containsInOrder reports whether all words appear in s, in order.
func containsInOrder(s string, words []string) bool {
	for _, w := range words {
		i := strings.Index(s, w)
		if i < 0 {
			return false
		}
		s = s[i+len(w):]
	}
	return true
}
