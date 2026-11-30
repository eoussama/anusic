package catalog

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eoussama/anusic/src/internal/animethemes"
)

// Catalog is an immutable, indexed view of the anime served by the v1 API.
// It is safe for concurrent use.
type Catalog struct {
	anime    []*entry
	byID     map[int]*entry
	syncedAt time.Time
	skipped  int
}

// entry is an anime along with its lowercased names, used for searching.
type entry struct {
	anime *Anime
	names []string
}

// Build creates a catalog from AnimeThemes data.
//
// The v1 API identifies anime by their MyAnimeList ID, so anime are keyed and
// merged accordingly: anime sharing a MyAnimeList ID are merged into one, an
// anime with several MyAnimeList IDs can be looked up by any of them, and the
// rare anime without a MyAnimeList ID are left out.
func Build(src []animethemes.Anime, syncedAt time.Time) *Catalog {
	sorted := slices.Clone(src)
	slices.SortStableFunc(sorted, func(x, y animethemes.Anime) int {
		return cmp.Compare(x.ID, y.ID)
	})

	c := &Catalog{
		byID:     make(map[int]*entry, len(sorted)),
		syncedAt: syncedAt,
	}

	for i := range sorted {
		a := &sorted[i]

		ids := malIDs(a)
		if len(ids) == 0 {
			c.skipped++
			continue
		}

		if e, ok := c.byID[ids[0]]; ok {
			e.anime.merge(a)
		} else {
			e := &entry{anime: convertAnime(a, ids[0])}
			c.anime = append(c.anime, e)
			c.byID[ids[0]] = e
		}

		for _, id := range ids[1:] {
			if _, ok := c.byID[id]; !ok {
				c.byID[id] = c.byID[ids[0]]
			}
		}
	}

	for _, e := range c.anime {
		e.names = append(e.names, strings.ToLower(e.anime.Name))
		for _, name := range e.anime.AltNames {
			e.names = append(e.names, strings.ToLower(name))
		}
	}

	slices.SortStableFunc(c.anime, func(x, y *entry) int {
		return cmp.Or(
			cmp.Compare(strings.ToLower(x.anime.Name), strings.ToLower(y.anime.Name)),
			cmp.Compare(x.anime.Year, y.anime.Year),
			cmp.Compare(x.anime.ID, y.anime.ID),
		)
	})

	return c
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
func (c *Catalog) Filter(name, years string) []*Anime {
	words := strings.Fields(strings.ToLower(name))
	yearSet, anyYear := parseYears(years)

	matches := []*Anime{}
	for _, e := range c.anime {
		if !anyYear && !yearSet[e.anime.Year] {
			continue
		}
		if len(words) > 0 && !slices.ContainsFunc(e.names, func(n string) bool { return containsInOrder(n, words) }) {
			continue
		}
		matches = append(matches, e.anime)
	}
	return matches
}

// parseYears parses a comma-separated list of years. It reports whether the
// list is empty, in which case any year matches. Invalid years match nothing.
func parseYears(s string) (map[int]bool, bool) {
	if strings.TrimSpace(s) == "" {
		return nil, true
	}

	years := map[int]bool{}
	for part := range strings.SplitSeq(s, ",") {
		if year, err := strconv.Atoi(strings.TrimSpace(part)); err == nil {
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
