package realtime

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxSentenceChars = 300

var sentenceEnd = regexp.MustCompile(`[.!?…]+["'”’)\]]*\s+|[。！？]+["'”’」』）)\]]*\s*|\n+`)

func splitSentences(text string) []string {
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		for len(s) > maxSentenceChars {
			cut := strings.LastIndex(s[:maxSentenceChars], ", ")
			if cut < maxSentenceChars/2 {
				cut = strings.LastIndex(s[:maxSentenceChars], " ")
			}
			if cut <= 0 {
				cut = maxSentenceChars
				for cut > 0 && !utf8.RuneStart(s[cut]) {
					cut--
				}
			} else {
				cut++
			}
			out = append(out, strings.TrimSpace(s[:cut]))
			s = strings.TrimSpace(s[cut:])
		}
		if s != "" {
			out = append(out, s)
		}
	}
	last := 0
	for _, m := range sentenceEnd.FindAllStringIndex(text, -1) {
		if next := text[m[1]:]; next != "" && !strings.Contains(text[m[0]:m[1]], "\n") {
			if r := []rune(next)[0]; unicode.IsLower(r) {
				continue
			}
		}
		add(text[last:m[1]])
		last = m[1]
	}
	add(text[last:])
	return mergeAbbreviations(out)
}

var abbreviation = regexp.MustCompile(`(?i)(^|\s)(mr|mrs|ms|dr|st|jr|sr|prof|inc|ltd|co|vs|etc|jan|feb|mar|apr|jun|jul|aug|sep|sept|oct|nov|dec|no|[a-z])\.$`)

func mergeAbbreviations(in []string) []string {
	var out []string
	for _, s := range in {
		if n := len(out); n > 0 && abbreviation.MatchString(out[n-1]) && len(out[n-1])+len(s) < maxSentenceChars {
			out[n-1] += " " + s
			continue
		}
		out = append(out, s)
	}
	return out
}

func plainWords(s string) []string {
	var out []string
	for _, f := range strings.Fields(s) {
		trimmed := strings.TrimFunc(f, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if trimmed == "" || len([]rune(trimmed)) < 2 {
			continue
		}
		if strings.HasSuffix(strings.TrimRight(f, `"'”’)],;:!?`), ".") && len([]rune(trimmed)) <= 4 && abbreviation.MatchString(" "+trimmed+".") {
			continue
		}
		plain := true
		for _, r := range trimmed {
			if !unicode.IsLetter(r) && r != '\'' && r != '’' && r != '-' {
				plain = false
				break
			}
		}
		if plain {
			out = append(out, strings.ToLower(strings.ReplaceAll(trimmed, "’", "'")))
		}
	}
	return out
}

func readBack(sentence, transcript string) bool {
	if unspaced(sentence) {
		return readBackChars(sentence, transcript)
	}
	want, got := plainWords(sentence), plainWords(transcript)
	if len(got) > len(want)+spokenExpansion(sentence)+max(4, len(want)/3) {
		return false
	}
	if len(want) == 0 {
		return true
	}
	return float64(lcs(want, got))/float64(len(want)) >= 0.9
}

func unspaced(s string) bool {
	var letters, closed int
	for _, r := range s {
		if !unicode.IsLetter(r) {
			continue
		}
		letters++
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar) {
			closed++
		}
	}
	return letters > 0 && closed*2 >= letters
}

func readBackChars(sentence, transcript string) bool {
	want, got := letterRunes(sentence), letterRunes(transcript)
	if len(got) > len(want)+spokenExpansion(sentence)+max(6, len(want)/3) {
		return false
	}
	if len(want) == 0 {
		return true
	}
	return float64(lcs(want, got))/float64(len(want)) >= 0.8
}

func letterRunes(s string) []string {
	var out []string
	for _, r := range s {
		if unicode.IsLetter(r) {
			out = append(out, string(unicode.ToLower(r)))
		}
	}
	return out
}

func spokenExpansion(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			n += 2
		case strings.ContainsRune("$%@+&/#=*", r):
			n += 2
		case strings.ContainsRune(".-_:()", r):
			n++
		}
	}
	return n
}

func lcs(a, b []string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			switch {
			case a[i-1] == b[j-1]:
				cur[j] = prev[j-1] + 1
			case prev[j] >= cur[j-1]:
				cur[j] = prev[j]
			default:
				cur[j] = cur[j-1]
			}
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
