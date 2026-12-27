package app

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// How the rules look for a word in what a post says
// (docs/PLAZA_RECO_DESIGN.md §25.9, RC39). The platform's readers write in
// twelve languages, and a word is not found the same way in all of them:
//
//   - Chinese, Japanese, Thai, Khmer and Burmese are written without spaces
//     between the words, and Arabic joins "the", "and" and "in" to the word
//     that follows: there a word is looked for anywhere in the text, spaces
//     and punctuation taken out ("火 锅" is 火锅).
//   - English, Vietnamese, French, Spanish and Russian put spaces between the
//     words: there a word is found only as a whole word, so that "visa" is
//     not found in "visage", "cat" in "location" nor "bar" in "barbecue". A
//     word in the Latin letters is found with an "s" or "es" after it too
//     (restaurants, recipes), a Russian one of five letters or more with its
//     endings (скидка, скидки, скидкой).
//   - The marks over and under the letters: people leave them out when they
//     type fast ("tra sua" for "trà sữa", "cafe" for "café"), so a word
//     written without them finds the one written with them and the other way
//     round. But where both are written with marks, the marks count: "nói
//     thật" (to tell the truth) is not "nội thất" (furniture).

// recoTok is a word of a text written with spaces: as written, in lower case
// (m), and without the marks over and under its letters (p).
type recoTok struct{ m, p string }

// recoText is a text as the rules search it.
type recoText struct {
	// tight: for the scripts written without spaces (recoTight)
	tight string
	// toks: the words of the scripts written with them, in their order; what
	// is of another script is a gap between words
	toks []recoTok
}

func newRecoText(s string) recoText {
	return recoText{tight: recoTight(s), toks: recoToks(s)}
}

// recoWord is a word as it is looked for.
type recoWord struct {
	// tight: looked for anywhere in the text; "" for one found by whole words
	tight string
	// toks: the whole words; joined: the same written as one word ("hot pot"
	// is found in "hotpot" too)
	toks   []recoTok
	joined recoTok
	// ends: a Russian word that takes endings: the last of toks is then what
	// all its forms begin with
	ends bool
}

// newRecoWord: a word of a tag, or a keyword as it was first written. ok is
// false for one that is nothing to look for.
func newRecoWord(s string) (w recoWord, ok bool) {
	if strings.ContainsFunc(s, joinedScript) {
		w.tight = recoTight(s)
		return w, utf8.RuneCountInString(w.tight) >= 2
	}
	w.toks = recoToks(s)
	n := 0
	for _, t := range w.toks {
		n += utf8.RuneCountInString(t.p)
		w.joined.m += t.m
		w.joined.p += t.p
	}
	if n < 2 {
		return w, false
	}
	// a Russian word changes its ending with its place in the sentence: one
	// of five letters or more is found by what stays the same. A shorter one
	// is found as written ("виз" would find "визит"), and so is one that
	// ends in another vowel: those are mostly words that never change
	// (метро, такси, кофе), and "метр" with an ending is "метров".
	last := &w.toks[len(w.toks)-1]
	if r, _ := utf8.DecodeRuneInString(last.p); unicode.Is(unicode.Cyrillic, r) && utf8.RuneCountInString(last.p) >= 5 {
		e, _ := utf8.DecodeLastRuneInString(last.p)
		switch {
		case strings.ContainsRune("аяь", e), strings.HasSuffix(last.p, "ие"):
			w.ends = true
			last.m, last.p = cutLastRune(last.m), cutLastRune(last.p)
		case !strings.ContainsRune("еиоуыэю", e):
			w.ends = true
		}
	}
	return w, true
}

func cutLastRune(s string) string {
	_, n := utf8.DecodeLastRuneInString(s)
	return s[:len(s)-n]
}

// recoWords are a tag's words as they are looked for: one written twice
// ("Milk Tea" and "milk tea", 火鍋 and 火锅) is looked for once, so that it
// counts once.
func recoWords(words []string) []recoWord {
	var out []recoWord
	seen := map[string]bool{}
	for _, s := range words {
		w, ok := newRecoWord(s)
		if !ok {
			continue
		}
		key := w.tight + "\x00" + w.joined.m
		for _, t := range w.toks {
			key += "\x00" + t.m
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, w)
		}
	}
	return out
}

// has says whether the word is in the text.
func (t recoText) has(w recoWord) bool {
	if w.tight != "" {
		return strings.Contains(t.tight, w.tight)
	}
	n := len(w.toks)
	for i := range t.toks {
		if n > 1 && tokEnds(t.toks[i], w.joined, false) {
			return true
		}
		if i+n > len(t.toks) {
			continue
		}
		found := true
		for k := 0; k < n-1 && found; k++ {
			found = tokIs(t.toks[i+k], w.toks[k])
		}
		if found && tokEnds(t.toks[i+n-1], w.toks[n-1], w.ends) {
			return true
		}
	}
	return false
}

// tokIs says a word of the text is the word looked for: written the same,
// or the same but for the marks where one of the two is written without any.
func tokIs(t, w recoTok) bool {
	return t.m == w.m || t.p == w.p && (t.m == t.p || w.m == w.p)
}

// tokEnds says a word of the text is the word looked for with an ending
// that changes nothing: none, an "s" or "es" after Latin letters, or (ends)
// up to three letters after a Russian word.
func tokEnds(t, w recoTok, ends bool) bool {
	tail, ok := "", false
	switch {
	case strings.HasPrefix(t.m, w.m):
		tail, ok = t.m[len(w.m):], true
	case strings.HasPrefix(t.p, w.p) && (t.m == t.p || w.m == w.p):
		tail, ok = t.p[len(w.p):], true
	}
	if !ok {
		return false
	}
	switch {
	case tail == "":
		return true
	case tail == "s" || tail == "es":
		r, _ := utf8.DecodeLastRuneInString(w.p)
		return r < utf8.RuneSelf
	}
	return ends && utf8.RuneCountInString(tail) <= 3
}

// joinedScript says a letter is of a script in which a word is looked for
// anywhere in the text: those written without spaces between the words, and
// Arabic, which joins the small words to the next.
func joinedScript(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai, unicode.Lao,
		unicode.Khmer, unicode.Myanmar, unicode.Arabic)
}

// recoTight is a text as a word of a script written without spaces is
// looked for in it: as recoNorm, and Arabic without its vowel marks and with
// the letters people write one for the other as one (أ إ آ as ا, ى as ي, ة
// as ه).
func recoTight(s string) string {
	s = recoNorm(s)
	if !strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Arabic, r) }) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 0x064B && r <= 0x065F, r == 0x0670, r == 0x0640:
			continue
		case r == 'أ' || r == 'إ' || r == 'آ' || r == 'ٱ':
			r = 'ا'
		case r == 'ى' || r == 'ئ':
			r = 'ي'
		case r == 'ؤ':
			r = 'و'
		case r == 'ة':
			r = 'ه'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// recoToks are the words of a text in the scripts written with spaces: only
// their letters and digits are words; everything else, the letters of the
// other scripts too, is a gap.
func recoToks(s string) []recoTok {
	var out []recoTok
	var m strings.Builder
	flush := func() {
		if m.Len() == 0 {
			return
		}
		t := recoTok{m: norm.NFC.String(m.String())}
		var p strings.Builder
		for _, r := range norm.NFD.String(t.m) {
			switch {
			case unicode.Is(unicode.Mn, r):
				continue
			case r == 'đ':
				r = 'd'
			case r == 'ø':
				r = 'o'
			case r == 'ł':
				r = 'l'
			case r == 'ı':
				r = 'i'
			}
			p.WriteRune(r)
		}
		t.p = p.String()
		out = append(out, t)
		m.Reset()
	}
	for _, r := range s {
		if r >= 0xFF01 && r <= 0xFF5E { // full-width letters and digits
			r -= 0xFEE0
		}
		switch {
		case invisible(r):
			// nothing to see: the word goes on
		case unicode.Is(unicode.Mn, r):
			// a mark on the letter before
			if m.Len() > 0 {
				m.WriteRune(r)
			}
		case (unicode.IsLetter(r) || unicode.IsDigit(r)) && !joinedScript(r):
			m.WriteRune(unicode.ToLower(r))
		default:
			flush()
		}
	}
	flush()
	return out
}
