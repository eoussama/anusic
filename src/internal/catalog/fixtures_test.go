package catalog

import "github.com/eoussama/anusic/src/internal/animethemes"

func ptr[T any](v T) *T { return &v }

func mal(id int) animethemes.Resource {
	return animethemes.Resource{Site: "MAL", ExternalID: ptr(id), Link: "https://myanimelist.net/anime/"}
}

func video(basename string, resolution int, overlap string) animethemes.Video {
	return animethemes.Video{
		Basename:   basename,
		Link:       "https://v.animethemes.moe/" + basename,
		Resolution: ptr(resolution),
		Source:     "BD",
		Overlap:    overlap,
		Audio:      &animethemes.Audio{Link: "https://a.animethemes.moe/" + basename + ".ogg"},
	}
}

func themeEntry(version int, episodes string, videos ...animethemes.Video) animethemes.Entry {
	return animethemes.Entry{
		Version:  version,
		Episodes: episodes,
		Videos:   animethemes.VideoConnection{Nodes: videos},
	}
}

func song(title string, artists ...string) *animethemes.Song {
	s := &animethemes.Song{Title: animethemes.SongTitle{Romaji: title}}
	for _, a := range artists {
		s.Staff = append(s.Staff, animethemes.Staff{Role: "Performance", Artist: animethemes.Artist{Name: animethemes.ArtistName{Main: a}}})
	}
	return s
}

// inSeries lists the series an anime belongs to, as slug and name pairs.
func inSeries(pairs ...string) animethemes.SeriesConnection {
	var conn animethemes.SeriesConnection
	for i := 0; i+1 < len(pairs); i += 2 {
		conn.Nodes = append(conn.Nodes, animethemes.Series{ID: i, Slug: pairs[i], Title: animethemes.SeriesTitle{Romaji: pairs[i+1]}})
	}
	return conn
}

// fixture returns a small catalog covering the interesting cases. Cowboy
// Bebop and Shingeki no Kyojin both belong to a made-up "Studio Crossover"
// franchise, to cover anime in several franchises.
func fixture() []animethemes.Anime {
	return []animethemes.Anime{
		{
			ID: 1, Slug: "cowboy_bebop", Year: 1998, Season: "SPRING", Format: "TV",
			Title:     animethemes.Title{Romaji: "Cowboy Bebop"},
			Resources: []animethemes.Resource{mal(1)},
			Images:    []animethemes.Image{{Facet: "SMALL_COVER", Link: "small.avif"}, {Facet: "LARGE_COVER", Link: "large.png"}},
			Series:    inSeries("studio_crossover", "Studio Crossover", "cowboy_bebop", "Cowboy Bebop"),
			Themes: []animethemes.Theme{
				{ID: 11, Type: "ED", Sequence: ptr(1), Song: song("The Real Folk Blues", "Mai Yamane"), Entries: []animethemes.Entry{themeEntry(1, "1-12, 14-25", video("CowboyBebop-ED1.webm", 720, "NONE"))}},
				{ID: 10, Type: "OP", Song: song("Tank!", "The Seatbelts"), Entries: []animethemes.Entry{themeEntry(1, "1-25", video("CowboyBebop-OP1.webm", 1080, "TRANS"))}},
			},
		},
		{
			ID: 2, Slug: "shingeki_no_kyojin", Year: 2013, Format: "TV",
			Title:     animethemes.Title{Romaji: "Shingeki no Kyojin", English: "Attack on Titan"},
			Synonyms:  []animethemes.Synonym{{Text: "SnK"}, {Text: "attack on titan"}},
			Resources: []animethemes.Resource{{Site: "ANILIST", ExternalID: ptr(16498)}, mal(16498)},
			Series:    inSeries("shingeki_no_kyojin", "Shingeki no Kyojin", "studio_crossover", "Studio Crossover"),
			Themes: []animethemes.Theme{
				{ID: 20, Type: "OP", Sequence: ptr(1), Song: song("Guren no Yumiya"), Entries: []animethemes.Entry{
					themeEntry(2, "", video("ShingekiNoKyojin-OP1v2.webm", 1080, "OVER")),
					themeEntry(1, "1-13", video("ShingekiNoKyojin-OP1.webm", 1080, "NONE")),
				}},
				{ID: 21, Type: "OP", Sequence: ptr(1), Group: &animethemes.Group{Name: "English Version"}, Song: song("Guren no Yumiya"), Entries: []animethemes.Entry{themeEntry(1, "1-13")}},
			},
		},
		// Two parts of a film that share a single MyAnimeList entry.
		{
			ID: 3, Slug: "bocchi_the_rock_re", Year: 2024, Format: "MOVIE",
			Title:     animethemes.Title{Romaji: "Bocchi the Rock! Re:"},
			Resources: []animethemes.Resource{mal(55357)},
			Series:    inSeries("bocchi_the_rock", "Bocchi the Rock!"),
			Themes:    []animethemes.Theme{{ID: 30, Type: "OP", Song: song("Re: Re:"), Entries: []animethemes.Entry{themeEntry(1, "")}}},
		},
		{
			ID: 4, Slug: "bocchi_the_rock_rere", Year: 2024, Format: "MOVIE",
			Title:     animethemes.Title{Romaji: "Bocchi the Rock! Re:Re:"},
			Resources: []animethemes.Resource{mal(55357)},
			Series:    inSeries("bocchi_the_rock", "Bocchi the Rock!"),
			Themes:    []animethemes.Theme{{ID: 40, Type: "IN", Song: song("Seishun Complex"), Entries: []animethemes.Entry{themeEntry(1, "")}}},
		},
		// An anime listed twice on MyAnimeList.
		{
			ID: 5, Slug: "kamitsubakishi", Year: 2025,
			Title:     animethemes.Title{Romaji: "Kamitsubaki-shi Kensetsuchuu."},
			Resources: []animethemes.Resource{mal(57820), mal(61971)},
		},
		// An anime that is not on MyAnimeList, in a franchise of its own.
		{
			ID: 6, Slug: "rick_and_morty_the_anime", Year: 2024,
			Title:  animethemes.Title{Romaji: "Rick and Morty: The Anime"},
			Series: inSeries("rick_and_morty", "Rick and Morty"),
		},
	}
}
