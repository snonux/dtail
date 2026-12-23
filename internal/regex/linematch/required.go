package linematch

import (
	"bytes"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxRequired bounds the texts to search for: each one is searched for on
	// its own.
	maxRequired = 4
	// maxCommonness rejects texts of only the most common characters.
	maxCommonness = 60
)

// requirement is what every line with a match contains: at least one of texts.
// Without texts, nothing is known.
type requirement struct {
	texts []requiredText
	// sufficient means that every line containing one of the texts matches.
	sufficient bool
}

func (r *requirement) isIn(line []byte) bool {
	for i := range r.texts {
		if bytes.Contains(line, r.texts[i].text) {
			return true
		}
	}
	return false
}

// requiredText is searched for by its rarest byte.
type requiredText struct {
	text       []byte
	rarest     byte
	rarestAt   int
	commonness int
}

func newRequiredText(text string) requiredText {
	t := requiredText{text: []byte(text), commonness: maxCommonness + 1}
	for i, b := range t.text {
		if c := commonness(b); c < t.commonness {
			t.rarest, t.rarestAt, t.commonness = b, i, c
		}
	}
	return t
}

// index returns the first position of the text in lines at or after from, or
// len(lines), and what finding it cost, in the unit of Finder.
func (t *requiredText) index(lines []byte, from int) (at, cost int) {
	misses := 0
	for i := from + t.rarestAt; i < len(lines); i++ {
		next := bytes.IndexByte(lines[i:], t.rarest)
		if next < 0 {
			break
		}
		i += next
		if at = i - t.rarestAt; bytes.HasPrefix(lines[at:], t.text) {
			return at, misses * missCost
		}
		misses++
		if misses > toleratedMisses+(at-from)/bytesPerMiss && len(t.text) > 1 {
			// The rarest byte is common here: compare whole texts.
			at++
			next = bytes.Index(lines[at:], t.text)
			if next < 0 {
				next = len(lines) - at
			}
			return at + next, misses*missCost + next/bytesPerComparison
		}
	}
	return len(lines), misses * missCost
}

// commonness estimates how many of 1000 bytes of a log are b. Only the order
// matters: a wrong guess costs time, see Finder.
func commonness(b byte) int {
	switch {
	case b >= utf8.RuneSelf:
		return 20
	case b >= '0' && b <= '9', strings.IndexByte(" acdeilnorst", b) >= 0:
		return 30
	case strings.IndexByte("bfghkmpuvwy.:-|/=,_\"", b) >= 0:
		return 15
	case b >= 'A' && b <= 'Z':
		return 4
	default:
		return 3
	}
}

func newRequirement(re *syntax.Regexp) requirement {
	texts, exact := requiredTexts(re)
	if rarity(texts) == 0 {
		return requirement{}
	}
	r := requirement{sufficient: exact}
	for _, text := range texts {
		r.texts = append(r.texts, newRequiredText(text))
	}
	return r
}

// rarity rates texts to search for: higher is better, 0 is unusable.
func rarity(texts []string) int {
	if len(texts) == 0 || len(texts) > maxRequired {
		return 0
	}
	sum, shortest := 0, len(texts[0])
	for _, text := range texts {
		sum += newRequiredText(text).commonness
		shortest = min(shortest, len(text))
	}
	if shortest == 0 || sum > maxCommonness {
		return 0
	}
	// The length only decides between equally common ones.
	return (maxCommonness+1-sum)*100 + min(shortest, 99)
}

// requiredTexts returns texts of which every match of re contains at least
// one, or none if it knows of none. With exact, re matches these texts and
// nothing else.
func requiredTexts(re *syntax.Regexp) (texts []string, exact bool) {
	switch re.Op {
	case syntax.OpEmptyMatch:
		return []string{""}, true
	case syntax.OpLiteral:
		if re.Flags&syntax.FoldCase != 0 || slices.ContainsFunc(re.Rune, notInText) {
			return nil, false
		}
		return []string{string(re.Rune)}, true
	case syntax.OpCharClass:
		return classTexts(re.Rune)
	case syntax.OpCapture:
		return requiredTexts(re.Sub[0])
	case syntax.OpPlus:
		texts, _ = requiredTexts(re.Sub[0])
		return texts, false
	case syntax.OpRepeat:
		if re.Min > 0 {
			texts, _ = requiredTexts(re.Sub[0])
		}
		return texts, false
	case syntax.OpAlternate:
		exact = true
		for _, sub := range re.Sub {
			subTexts, subExact := requiredTexts(sub)
			if len(subTexts) == 0 || len(texts)+len(subTexts) > maxRequired {
				return nil, false
			}
			texts = append(texts, subTexts...)
			exact = exact && subExact
		}
		return texts, exact
	case syntax.OpConcat:
		return concatTexts(re.Sub)
	default:
		return nil, false
	}
}

// notInText reports whether r never is, or may not only be, its own encoding
// in a line: U+FFFD also stands for invalid bytes.
func notInText(r rune) bool {
	return r == '\n' || r == utf8.RuneError || !utf8.ValidRune(r)
}

func classTexts(ranges []rune) (texts []string, exact bool) {
	for i := 0; i+1 < len(ranges); i += 2 {
		for r := ranges[i]; r <= ranges[i+1]; r++ {
			if len(texts) == maxRequired || notInText(r) || r > unicode.MaxRune {
				return nil, false
			}
			texts = append(texts, string(r))
		}
	}
	return texts, len(texts) > 0
}

// concatTexts joins neighbors with exact texts, and returns the best of the
// joined and the other ones.
func concatTexts(subs []*syntax.Regexp) (best []string, exact bool) {
	joined := []string{""}
	exact = true
	consider := func(texts []string) {
		if rarity(texts) > rarity(best) {
			best = texts
		}
	}
	for _, sub := range subs {
		texts, subExact := requiredTexts(sub)
		if subExact && len(joined)*len(texts) <= maxRequired {
			var product []string
			for _, first := range joined {
				for _, second := range texts {
					product = append(product, first+second)
				}
			}
			joined = product
			continue
		}
		exact = false
		consider(joined)
		if subExact {
			joined = texts
		} else {
			consider(texts)
			joined = []string{""}
		}
	}
	if exact {
		return joined, true
	}
	consider(joined)
	return best, false
}
