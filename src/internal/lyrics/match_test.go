package lyrics

import (
	"testing"

	"github.com/eoussama/anusic/src/internal/catalog"
)

// Most cases below come from real LRCLIB results for songs of the catalog.
func TestMatches(t *testing.T) {
	tests := []struct {
		name          string
		song          catalog.Song
		track, artist string
		instrumental  bool
		want          bool
	}{
		{
			name:  "bracketed suffix and reversed name order",
			song:  catalog.Song{Title: "Suiren", Artists: []string{"Nana Mizuki"}},
			track: "Suiren (Understanding Love)", artist: "Mizuki Nana",
			want: true,
		},
		{
			name:  "performer among several credited artists",
			song:  catalog.Song{Title: "Cras numquam scire", Artists: []string{"Daisuke Ono"}},
			track: "Cras numquam scire", artist: "Yucca, Ono Daisuke",
			want: true,
		},
		{
			name:  "native title",
			song:  catalog.Song{Title: "Uchuu no Fushigi", Native: "うちゅうのふしぎ", Artists: []string{"Mugendai Mewtype"}},
			track: "うちゅうのふしぎ", artist: "Mugendai MewType",
			want: true,
		},
		{
			name:  "punctuation and case",
			song:  catalog.Song{Title: "Tank!", Artists: []string{"Asian Kung-Fu Generation"}},
			track: "TANK", artist: "ASIAN KUNG-FU GENERATION",
			want: true,
		},
		{
			name:  "full-width characters",
			song:  catalog.Song{Title: "Fiction", Artists: []string{"sumika"}},
			track: "Ｆｉｃｔｉｏｎ", artist: "ｓｕｍｉｋａ",
			want: true,
		},
		{
			name:  "tilde subtitle",
			song:  catalog.Song{Title: "Finale ~Sono Saki e~", Artists: []string{"ZINGS"}},
			track: "Finale", artist: "ZINGS",
			want: true,
		},
		{
			name:  "wave dash subtitle",
			song:  catalog.Song{Native: "残響散歌 〜TV Size〜", Artists: []string{"Aimer"}},
			track: "残響散歌", artist: "Aimer",
			want: true,
		},
		{
			name:  "full-width square brackets",
			song:  catalog.Song{Native: "残響散歌［TV Size］", Artists: []string{"Aimer"}},
			track: "残響散歌", artist: "Aimer",
			want: true,
		},
		{
			name:  "instrumental song",
			song:  catalog.Song{Title: "Tank!", Artists: []string{"The Seatbelts"}},
			track: "Tank!", artist: "The Seatbelts", instrumental: true,
			want: true,
		},
		{
			name:  "instrumental song with a bracketed part in the catalog",
			song:  catalog.Song{Title: "Tank! (TV Size)", Artists: []string{"The Seatbelts"}},
			track: "Tank!", artist: "The Seatbelts", instrumental: true,
			want: true,
		},
		{
			name:  "native performer name inside a credit",
			song:  catalog.Song{Title: "Song", Artists: []string{"Marina Inoue"}, Aliases: []string{"井上麻里奈"}},
			track: "Song", artist: "大槻ケンヂと井上麻里奈",
			want: true,
		},
		{
			name:  "title that only starts the same",
			song:  catalog.Song{Title: "GO!!!", Artists: []string{"FLOW"}},
			track: "Go! Go! Drinkers", artist: "FLOW",
		},
		{
			name:  "same title by another artist",
			song:  catalog.Song{Title: "Iris", Artists: []string{"Eir Aoi"}},
			track: "Iris", artist: "Goo Goo Dolls",
		},
		{
			name:  "song credited to someone else",
			song:  catalog.Song{Title: "Hito toshite Jiku ga Bureteiru", Artists: []string{"Marina Inoue"}, Aliases: []string{"井上麻里奈"}},
			track: "Hito Toshite Jiku ga Bureteiru", artist: "大槻ケンヂと絶望少女達",
		},
		{
			name:  "artist name that only starts the same",
			song:  catalog.Song{Title: "Contrast", Artists: []string{"TOMOO"}},
			track: "Contrast", artist: "TOMOOKA",
		},
		{
			name:  "titles without letters",
			song:  catalog.Song{Title: "!!!", Artists: []string{"Someone"}},
			track: "???", artist: "Someone",
		},
		{
			name:  "unclosed bracket",
			song:  catalog.Song{Title: "Ai~shiteru", Artists: []string{"Someone"}},
			track: "Ai", artist: "Someone",
		},
		{
			name:  "instrumental version of a song with lyrics",
			song:  catalog.Song{Title: "Guren no Yumiya", Artists: []string{"Linked Horizon"}},
			track: "Guren no Yumiya (Instrumental)", artist: "Linked Horizon", instrumental: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := matches(tt.song, &record{TrackName: tt.track, ArtistName: tt.artist, Instrumental: tt.instrumental}); got != tt.want {
				t.Errorf("matches(%q by %q) = %v, want %v", tt.track, tt.artist, got, tt.want)
			}
		})
	}
}
