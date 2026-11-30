package lyrics

import (
	"strings"
	"unicode"

	"github.com/eoussama/anusic/src/internal/catalog"
)

// Matching is deliberately strict: serving the lyrics of the wrong song is
// worse than serving none. A record matches a song when its title equals the
// song's romaji or native title, and its artist credits one of the song's
// performers.

// matches reports whether an LRCLIB record is the given song.
func matches(song catalog.Song, r *record) bool {
	return titleMatches(song, r.TrackName) && artistMatches(song, r.ArtistName)
}

// titleMatches compares titles regardless of case, punctuation, and bracketed
// parts such as "(TV Size)", so "Suiren (Understanding Love)" matches
// "Suiren", but "Go! Go! Drinkers" does not match "GO!!!".
func titleMatches(song catalog.Song, track string) bool {
	t := normalizeTitle(track)
	if t == "" {
		return false
	}
	for _, title := range []string{song.Title, song.Native} {
		if n := normalizeTitle(title); n != "" && n == t {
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

	for _, name := range append(song.Artists[:len(song.Artists):len(song.Artists)], song.Aliases...) {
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

// normalizeTitle lowercases a title and keeps only its letters and digits,
// dropping bracketed parts unless the whole title is bracketed.
func normalizeTitle(s string) string {
	if stripped := strings.Join(words(stripBrackets(s)), ""); stripped != "" {
		return stripped
	}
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
// e~". A bracket that is never closed is kept, so "Ai~shiteru" stays whole.
func stripBrackets(s string) string {
	pairs := map[rune]rune{'(': ')', '[': ']', '（': '）', '【': '】', '~': '~', '～': '～'}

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
// their regular form.
func foldWidth(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '！' && r <= '～' {
			return r - '！' + '!'
		}
		if r == '　' {
			return ' '
		}
		return r
	}, s)
}

func containsAll(set, items []string) bool {
	for _, item := range items {
		found := false
		for _, s := range set {
			if s == item {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func hasLatin(s string) bool {
	for _, r := range s {
		if r < unicode.MaxASCII && unicode.IsLetter(r) {
			return true
		}
	}
	return false
}
