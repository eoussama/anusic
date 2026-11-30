package lyrics

import (
	"slices"
	"strings"
	"unicode"

	"github.com/eoussama/anusic/src/internal/catalog"
)

// Matching is deliberately strict: serving the lyrics of the wrong song is
// worse than serving none. A record matches a song when its title equals the
// song's romaji or native title, and its artist credits one of the song's
// performers.

// matches reports whether an LRCLIB record is the given song. A record marking
// the song as instrumental must carry the song's title without anything added,
// since "Guren no Yumiya (Instrumental)" is a version of a song that has
// lyrics.
func matches(song catalog.Song, r *record) bool {
	track := normalizeTitle(r.TrackName)
	if r.rank() == rankInstrumental {
		track = squash(r.TrackName)
	}
	return titleMatches(song, track) && artistMatches(song, r.ArtistName)
}

// titleMatches reports whether a normalized track title is the song's title,
// compared regardless of case, punctuation, and bracketed parts such as "(TV
// Size)", so "Suiren (Understanding Love)" matches "Suiren", but "Go! Go!
// Drinkers" does not match "GO!!!".
func titleMatches(song catalog.Song, track string) bool {
	if track == "" {
		return false
	}
	for _, title := range []string{song.Title, song.Native} {
		if n := normalizeTitle(title); n != "" && n == track {
			return true
		}
	}
	return false
}

// artistMatches reports whether the credited artist includes one of the
// song's performers. Words may come in any order, so "Mizuki Nana" credits
// "Nana Mizuki", and "Yucca, Ono Daisuke" credits "Daisuke Ono". Names in
// scripts written without spaces, such as Japanese, may appear anywhere in
// the credit.
func artistMatches(song catalog.Song, artist string) bool {
	credit := words(artist)
	joined := strings.Join(credit, "")

	for _, name := range slices.Concat(song.Artists, song.Aliases) {
		w := words(name)
		if len(w) == 0 {
			continue
		}
		if containsAll(credit, w) {
			return true
		}
		if n := strings.Join(w, ""); !hasLatin(n) && strings.Contains(joined, n) {
			return true
		}
	}
	return false
}

// normalizeTitle squashes a title, dropping bracketed parts unless the whole
// title is bracketed.
func normalizeTitle(s string) string {
	s = foldWidth(s)
	if stripped := squash(stripBrackets(s)); stripped != "" {
		return stripped
	}
	return squash(s)
}

// squash lowercases a string and keeps only its letters and digits.
func squash(s string) string {
	return strings.Join(words(s), "")
}

// words splits a string into lowercase words of letters and digits, with
// full-width characters folded to their ASCII form.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(foldWidth(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}

// stripBrackets removes bracketed parts, such as "(TV Size)" or "~Sono Saki
// e~", from a string folded by foldWidth. A bracket that is never closed is
// kept, so "Ai~shiteru" stays whole.
func stripBrackets(s string) string {
	pairs := map[rune]rune{'(': ')', '[': ']', '【': '】', '~': '~'}

	var (
		b       strings.Builder
		pending strings.Builder // The bracketed part being read.
		closing rune
	)
	for _, r := range s {
		switch {
		case closing != 0:
			if r == closing {
				closing = 0
				pending.Reset()
			} else {
				pending.WriteRune(r)
			}
		case pairs[r] != 0:
			closing = pairs[r]
		default:
			b.WriteRune(r)
		}
	}

	if closing != 0 {
		b.WriteString(pending.String())
	}
	return b.String()
}

// foldWidth turns full-width ASCII characters, common in Japanese titles, into
// their regular form. The "〜" wave dash that sets off Japanese subtitles
// becomes a tilde.
func foldWidth(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '！' && r <= '～':
			return r - '！' + '!'
		case r == '　':
			return ' '
		case r == '〜':
			return '~'
		default:
			return r
		}
	}, s)
}

func containsAll(set, items []string) bool {
	for _, item := range items {
		if !slices.Contains(set, item) {
			return false
		}
	}
	return true
}

func hasLatin(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return r < unicode.MaxASCII && unicode.IsLetter(r)
	})
}
