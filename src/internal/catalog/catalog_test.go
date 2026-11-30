package catalog

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/eoussama/anusic/src/internal/animethemes"
)

func names(anime []AnimeSummary) []string {
	var out []string
	for _, a := range anime {
		out = append(out, a.Name)
	}
	return out
}

func TestBuildKeysAnimeByMyAnimeListID(t *testing.T) {
	c := Build(fixture(), time.Time{})

	// Bocchi's two parts are merged, and Rick and Morty has no MAL ID.
	if c.Len() != 4 {
		t.Fatalf("Len = %d, want 4", c.Len())
	}
	if c.Skipped() != 1 {
		t.Errorf("Skipped = %d, want 1", c.Skipped())
	}

	for _, id := range []int{1, 16498, 55357, 57820, 61971} {
		if _, ok := c.Get(id); !ok {
			t.Errorf("Get(%d) found nothing", id)
		}
	}
	if _, ok := c.Get(16498000); ok {
		t.Error("Get found an anime for an unknown ID")
	}

	// An anime listed twice on MyAnimeList is reachable by both IDs and
	// identified by the first.
	a, _ := c.Get(61971)
	b, _ := c.Get(57820)
	if a != b || a.ID != 57820 {
		t.Errorf("Get(61971) = %d, want the same anime as Get(57820)", a.ID)
	}
}

func TestBuildMapsAnime(t *testing.T) {
	c := Build(fixture(), time.Time{})
	a, _ := c.Get(1)

	if a.Name != "Cowboy Bebop" || a.Year != 1998 || a.Slug != "cowboy_bebop" || a.Season != "SPRING" || a.Format != "TV" {
		t.Errorf("unexpected anime fields: %+v", a.AnimeSummary)
	}
	if a.Cover != "large.png" {
		t.Errorf("Cover = %q, want the large cover", a.Cover)
	}

	if len(a.Collections) != 1 || a.Collections[0].Name != DefaultCollection {
		t.Fatalf("Collections = %+v, want only the default collection", a.Collections)
	}

	themes := a.Collections[0].Themes
	if len(themes) != 2 {
		t.Fatalf("got %d themes, want 2", len(themes))
	}

	// Openings come before endings, regardless of upstream order.
	op, ed := themes[0], themes[1]
	if op.Name != "Tank!" || op.Type != ThemeTypeOP || op.Order != 1 || op.Version != 1 {
		t.Errorf("unexpected opening: %+v", op)
	}
	if ed.Name != "The Real Folk Blues" || ed.Type != ThemeTypeED {
		t.Errorf("unexpected ending: %+v", ed)
	}
	if !slices.Equal(ed.Episodes, []string{"1-12", "14-25"}) {
		t.Errorf("Episodes = %q, want [1-12 14-25]", ed.Episodes)
	}
	if !slices.Equal(op.Artists, []string{"The Seatbelts"}) {
		t.Errorf("Artists = %q, want [The Seatbelts]", op.Artists)
	}

	src := op.Sources[0]
	want := Source{
		Link:         "https://v.animethemes.moe/CowboyBebop-OP1.webm",
		Format:       "webm",
		Resolution:   "1080",
		IsTransition: true,
		Tags:         []string{"BD"},
		Audio:        "https://a.animethemes.moe/CowboyBebop-OP1.webm.ogg",
	}
	if got, _ := json.Marshal(src); string(got) != string(must(json.Marshal(want))) {
		t.Errorf("source = %s, want %s", got, must(json.Marshal(want)))
	}
}

func TestBuildGroupsThemesIntoCollections(t *testing.T) {
	c := Build(fixture(), time.Time{})
	a, _ := c.Get(16498)

	if len(a.Collections) != 2 || a.Collections[0].Name != DefaultCollection || a.Collections[1].Name != "English Version" {
		t.Fatalf("Collections = %+v, want the default then the English version", a.Collections)
	}

	// Each entry becomes a theme, ordered by version.
	themes := a.Collections[0].Themes
	if len(themes) != 2 || themes[0].Version != 1 || themes[1].Version != 2 {
		t.Fatalf("themes = %+v, want versions 1 and 2", themes)
	}
	if !themes[1].Sources[0].IsOver {
		t.Error("IsOver = false, want true for an overlapping video")
	}
	if themes[1].Episodes == nil || len(themes[1].Episodes) != 0 {
		t.Errorf("Episodes = %#v, want an empty list", themes[1].Episodes)
	}

	// Alternative names are deduplicated, ignoring case.
	if !slices.Equal(a.AltNames, []string{"Attack on Titan", "SnK"}) {
		t.Errorf("AltNames = %q, want [Attack on Titan SnK]", a.AltNames)
	}
}

func TestBuildMergesAnimeSharingAnID(t *testing.T) {
	c := Build(fixture(), time.Time{})
	a, _ := c.Get(55357)

	if a.Name != "Bocchi the Rock! Re:" || a.Slug != "bocchi_the_rock_re" {
		t.Errorf("merged anime = %q (%s), want the first part", a.Name, a.Slug)
	}
	if !slices.Contains(a.AltNames, "Bocchi the Rock! Re:Re:") {
		t.Errorf("AltNames = %q, want the second part's name", a.AltNames)
	}

	themes := a.Collections[0].Themes
	if len(themes) != 2 || themes[0].Name != "Re: Re:" || themes[1].Name != "Seishun Complex" || themes[1].Type != ThemeTypeInsert {
		t.Errorf("themes = %+v, want the themes of both parts", themes)
	}
}

func TestBuildMergesTheSameWayInAnyOrder(t *testing.T) {
	// One anime is also listed under the MyAnimeList ID of another. That ID
	// stays the other anime's, whichever comes first upstream.
	for _, ids := range [][2]int{{10, 20}, {20, 10}} {
		c := Build([]animethemes.Anime{
			{ID: ids[0], Title: animethemes.Title{Romaji: "Both"}, Resources: []animethemes.Resource{mal(100), mal(200)}},
			{ID: ids[1], Title: animethemes.Title{Romaji: "Second"}, Resources: []animethemes.Resource{mal(200)}},
		}, time.Time{})

		if c.Len() != 2 {
			t.Errorf("upstream IDs %v: Len = %d, want 2", ids, c.Len())
		}
		if a, ok := c.Get(200); !ok || a.Name != "Second" {
			t.Errorf("upstream IDs %v: Get(200) = %+v, want Second", ids, a)
		}
		if a, ok := c.Get(100); !ok || a.Name != "Both" {
			t.Errorf("upstream IDs %v: Get(100) = %+v, want Both", ids, a)
		}
	}
}

func TestFilter(t *testing.T) {
	c := Build(fixture(), time.Time{})

	tests := []struct {
		name, query, years string
		want               []string
	}{
		{"everything", "", "", []string{"Bocchi the Rock! Re:", "Cowboy Bebop", "Kamitsubaki-shi Kensetsuchuu.", "Shingeki no Kyojin"}},
		{"case-insensitive", "BEBOP", "", []string{"Cowboy Bebop"}},
		{"words in order", "cow bop", "", []string{"Cowboy Bebop"}},
		{"words out of order", "bop cow", "", nil},
		{"alternative name", "titan", "", []string{"Shingeki no Kyojin"}},
		{"merged name", "re:re:", "", []string{"Bocchi the Rock! Re:"}},
		{"single year", "", "1998", []string{"Cowboy Bebop"}},
		{"several years", "", "1998, 2013", []string{"Cowboy Bebop", "Shingeki no Kyojin"}},
		{"name and year", "o", "2013", []string{"Shingeki no Kyojin"}},
		{"invalid year", "", "nineties", nil},
		{"regexp metacharacters", "(", "", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := names(c.Filter(tt.query, tt.years)); !slices.Equal(got, tt.want) {
				t.Errorf("Filter(%q, %q) = %q, want %q", tt.query, tt.years, got, tt.want)
			}
		})
	}
}

func TestSummaryMatchesTheAnime(t *testing.T) {
	c := Build(fixture(), time.Time{})
	a, _ := c.Get(1)

	var full, summary map[string]any
	if err := json.Unmarshal(must(json.Marshal(a)), &full); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(must(json.Marshal(a.AnimeSummary)), &summary); err != nil {
		t.Fatal(err)
	}

	// The summary is the anime as serialized, minus its collections.
	if _, ok := full["collections"]; !ok {
		t.Fatal("the anime has no collections to drop")
	}
	delete(full, "collections")
	if !reflect.DeepEqual(summary, full) {
		t.Errorf("summary = %v, want %v", summary, full)
	}
}

func franchiseNames(franchises []FranchiseSummary) []string {
	var out []string
	for _, f := range franchises {
		out = append(out, f.Name)
	}
	return out
}

func TestBuildGroupsAnimeIntoFranchises(t *testing.T) {
	c := Build(fixture(), time.Time{})

	// Rick and Morty's franchise is left out, since its only anime is.
	if c.FranchiseCount() != 4 {
		t.Fatalf("FranchiseCount = %d, want 4", c.FranchiseCount())
	}
	for _, slug := range []string{"rick_and_morty", "unknown"} {
		if _, ok := c.Franchise(slug); ok {
			t.Errorf("Franchise(%q) found a franchise", slug)
		}
	}

	f, ok := c.Franchise("studio_crossover")
	if !ok {
		t.Fatal("Franchise(studio_crossover) found nothing")
	}
	if f.Name != "Studio Crossover" || f.AnimeCount != 2 || len(f.Anime) != 2 {
		t.Fatalf("franchise = %+v, want Studio Crossover with 2 anime", f.FranchiseSummary)
	}

	// Anime are sorted from the oldest, and carry their complete franchises.
	if f.Anime[0].Name != "Cowboy Bebop" || f.Anime[1].Name != "Shingeki no Kyojin" {
		t.Errorf("anime = %q, %q, want Cowboy Bebop then Shingeki no Kyojin", f.Anime[0].Name, f.Anime[1].Name)
	}
	if !slices.Equal(f.Anime[0].Franchises, []string{"cowboy_bebop", "studio_crossover"}) {
		t.Errorf("listed franchises = %q, want both of Cowboy Bebop's", f.Anime[0].Franchises)
	}
}

func TestBuildLinksAnimeToTheirFranchises(t *testing.T) {
	c := Build(fixture(), time.Time{})

	for id, want := range map[int][]string{
		1:     {"cowboy_bebop", "studio_crossover"},
		16498: {"shingeki_no_kyojin", "studio_crossover"},
		55357: {"bocchi_the_rock"}, // Both merged parts belong to it.
		57820: nil,
	} {
		a, _ := c.Get(id)
		if !slices.Equal(a.Franchises, want) {
			t.Errorf("Get(%d).Franchises = %q, want %q", id, a.Franchises, want)
		}
	}

	// The two merged parts make a single anime in their franchise.
	if f, _ := c.Franchise("bocchi_the_rock"); f.AnimeCount != 1 || len(f.Anime) != 1 {
		t.Errorf("bocchi_the_rock has %d anime, want 1", f.AnimeCount)
	}
}

func TestFilterFranchises(t *testing.T) {
	c := Build(fixture(), time.Time{})

	tests := []struct {
		name, query string
		want        []string
	}{
		{"everything", "", []string{"Bocchi the Rock!", "Cowboy Bebop", "Shingeki no Kyojin", "Studio Crossover"}},
		{"franchise name", "studio", []string{"Studio Crossover"}},
		{"case-insensitive", "BEBOP", []string{"Cowboy Bebop", "Studio Crossover"}},
		{"alternative name of an anime", "attack titan", []string{"Shingeki no Kyojin", "Studio Crossover"}},
		{"name of a merged part", "re:re:", []string{"Bocchi the Rock!"}},
		{"franchise left out", "rick", nil},
		{"no match", "nothing", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := franchiseNames(c.FilterFranchises(tt.query)); !slices.Equal(got, tt.want) {
				t.Errorf("FilterFranchises(%q) = %q, want %q", tt.query, got, tt.want)
			}
		})
	}
}

func TestBuildIndexesSongs(t *testing.T) {
	withSong := func(id int, typ string, s *animethemes.Song) []animethemes.Theme {
		s.ID = id
		return []animethemes.Theme{{ID: id, Type: typ, Song: s, Entries: []animethemes.Entry{themeEntry(1, "")}}}
	}

	guren := song("Guren no Yumiya", "Linked Horizon")
	guren.Title.Native = "紅蓮の弓矢"
	guren.Staff[0].Artist.Name.Native = "リンクト・ホライズン"

	c := Build([]animethemes.Anime{
		{ID: 1, Title: animethemes.Title{Romaji: "Served"}, Resources: []animethemes.Resource{mal(1)}, Themes: withSong(5279, "OP", guren)},
		{ID: 2, Title: animethemes.Title{Romaji: "Not on MyAnimeList"}, Themes: withSong(20, "OP", song("Hidden", "Someone"))},
		{ID: 3, Title: animethemes.Title{Romaji: "Unknown type"}, Resources: []animethemes.Resource{mal(3)}, Themes: withSong(30, "XX", song("Odd", "Someone"))},
		{ID: 4, Title: animethemes.Title{Romaji: "No entries"}, Resources: []animethemes.Resource{mal(4)}, Themes: []animethemes.Theme{{ID: 40, Type: "OP", Song: &animethemes.Song{ID: 40, Title: animethemes.SongTitle{Romaji: "Unreleased"}}}}},
	}, time.Time{})

	s, ok := c.Song(5279)
	want := Song{ID: 5279, Title: "Guren no Yumiya", Native: "紅蓮の弓矢", Artists: []string{"Linked Horizon"}, Aliases: []string{"リンクト・ホライズン"}}
	if !ok || !reflect.DeepEqual(s, want) {
		t.Errorf("Song(5279) = %+v, %v, want %+v", s, ok, want)
	}

	// Only songs of served themes can be looked up.
	for _, id := range []int{20, 30, 40, 404} {
		if _, ok := c.Song(id); ok {
			t.Errorf("Song(%d) found a song", id)
		}
	}

	// Themes point to their song.
	a, _ := c.Get(1)
	if id := a.Collections[0].Themes[0].SongID; id != 5279 {
		t.Errorf("SongID = %d, want 5279", id)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
