// Package stylo turns text into the stylometric feature vector that a writer's
// profile is built from and drafts are scored against.
package stylo

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	wordRe          = regexp.MustCompile(`\p{L}+(?:'\p{L}+)?`)
	paraSplit       = regexp.MustCompile(`\n[ \t]*\n`)
	softBreak       = regexp.MustCompile(`[ \t]*\n[ \t]*`)
	fenceRe         = regexp.MustCompile("(?s)```.*?```|~~~.*?~~~")
	inlineCode      = regexp.MustCompile("`[^`\n]+`")
	urlRe           = regexp.MustCompile(`https?://\S+`)
	mdHeadingRe     = regexp.MustCompile(`^(#{1,6})[ \t]+(.+?)[ \t]*#*[ \t]*$`)
	mdItemRe        = regexp.MustCompile(`^([ \t]*)(?:[-*+•–]|\d{1,3}[.)]|[a-z][.)])[ \t]+(.*)$`)
	mdTableRowRe    = regexp.MustCompile(`^\|.*\|$`)
	mdTableSepRe    = regexp.MustCompile(`^\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)*\|?$`)
	mdLinkRe        = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\s]+)\)`)
	mdBoldRe        = regexp.MustCompile(`\*\*([^\s*](?:[^*\n]*?[^\s*])?)\*\*`)
	bareNumHeadRe   = regexp.MustCompile(`^\d+(?:\.\d+)*[.)]?$`)
	endPunctRe      = regexp.MustCompile(`[.!?:,;…"'"”’]$`)
	itemEndPunctRe  = regexp.MustCompile(`[.!?:;]$`)
	greetingStartRe = regexp.MustCompile(`(?i)^(?:dear|hi|hello|hey|good (?:morning|afternoon|evening)|to whom)\b`)
	closingStartRe  = regexp.MustCompile(`(?i)^(?:sincerely|regards|best|kind regards|warm regards|thanks|thank you|cheers|yours|all the best|see you)\b`)
)

var quoteFolder = strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`)

// Normalize folds typographic quotes and apostrophes to ASCII so contractions
// and phrases match whichever the writer's editor produced.
func Normalize(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return quoteFolder.Replace(s)
}

// Mask blanks out code and URLs with spaces, keeping byte offsets (and so line
// numbers) intact. Code is never prose, so it must not count toward a voice or
// trip an AI tell.
func Mask(s string) string { return Blank(s, fenceRe, inlineCode, urlRe) }

// MaskCode blanks out code only, leaving URLs for checks that inspect them.
func MaskCode(s string) string { return Blank(s, fenceRe, inlineCode) }

// Blank replaces every match of each pattern with spaces, keeping newlines.
func Blank(s string, res ...*regexp.Regexp) string {
	b := []byte(s)
	for _, re := range res {
		for _, loc := range re.FindAllIndex(b, -1) {
			for i := loc[0]; i < loc[1]; i++ {
				if b[i] != '\n' {
					b[i] = ' '
				}
			}
		}
	}
	return string(b)
}

// Words returns the word tokens of s. Letters are Unicode-aware, so non-English
// writers still get sentence and paragraph statistics even though the phrase
// lists are English.
func Words(s string) []string {
	return wordRe.FindAllString(s, -1)
}

// Lower returns the lowercased word tokens of s.
func Lower(s string) []string {
	ws := Words(s)
	for i, w := range ws {
		ws[i] = strings.ToLower(w)
	}
	return ws
}

// Paragraphs splits on blank lines.
func Paragraphs(s string) []string {
	var out []string
	for _, p := range paraSplit.Split(s, -1) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Sentences splits every paragraph into sentences, unwrapping soft line breaks
// first. A sentence ends at a run of . ! or ? (plus any closing quotes or
// brackets) followed by whitespace.
func Sentences(s string) []string {
	var out []string
	for _, p := range Paragraphs(s) {
		out = append(out, SplitSentences(softBreak.ReplaceAllString(p, " "))...)
	}
	return out
}

// SplitSentences splits a single line of prose into sentences.
func SplitSentences(p string) []string {
	var out []string
	rs := []rune(p)
	start := 0
	for i := 0; i < len(rs); i++ {
		if rs[i] != '.' && rs[i] != '!' && rs[i] != '?' {
			continue
		}
		j := i + 1
		for j < len(rs) && strings.ContainsRune(`.!?"')]`, rs[j]) {
			j++
		}
		if j < len(rs) && !unicode.IsSpace(rs[j]) {
			i = j - 1
			continue
		}
		if s := strings.TrimSpace(string(rs[start:j])); s != "" {
			out = append(out, s)
		}
		start = j
		i = j - 1
	}
	if s := strings.TrimSpace(string(rs[start:])); s != "" {
		out = append(out, s)
	}
	return out
}

// CountPhrases counts whole-token occurrences of each phrase in toks (already
// lowercased). Matching on tokens rather than substrings keeps "i think" from
// matching inside "hi think" and "so" from matching inside "also".
func CountPhrases(toks []string, phrases []string) int {
	total := 0
	for _, p := range phrases {
		pt := strings.Fields(p)
		if len(pt) == 0 {
			continue
		}
	scan:
		for i := 0; i+len(pt) <= len(toks); i++ {
			for k, w := range pt {
				if toks[i+k] != w {
					continue scan
				}
			}
			total++
		}
	}
	return total
}

// StartsWithAny reports whether the sentence opens with one of the phrases.
func StartsWithAny(sentence string, phrases []string) bool {
	toks := Lower(sentence)
	for _, p := range phrases {
		pt := strings.Fields(p)
		if len(pt) <= len(toks) && equalTokens(toks[:len(pt)], pt) {
			return true
		}
	}
	return false
}

func equalTokens(a, b []string) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// FirstWord returns the lowercased first word token of s, or "".
func FirstWord(s string) string {
	if w := wordRe.FindString(s); w != "" {
		return strings.ToLower(w)
	}
	return ""
}

// IsHeadingLine reports whether a single line looks like a document title or
// section heading rather than running prose ("# Essay", "1. The problem",
// "Introduction", "2."). Greetings and email sign-offs are excluded.
func IsHeadingLine(line string) bool {
	s := strings.TrimSpace(line)
	if s == "" || strings.Contains(s, "\n") {
		return false
	}
	if strings.HasPrefix(s, "#") || bareNumHeadRe.MatchString(s) {
		return true
	}
	if greetingStartRe.MatchString(s) || closingStartRe.MatchString(s) {
		return false
	}
	fields := strings.Fields(s)
	if len(fields) > 8 || endPunctRe.MatchString(s) {
		return false
	}
	r := []rune(s)[0]
	return unicode.IsUpper(r) || unicode.IsDigit(r)
}

// IsListLine reports whether line begins with a bullet or numbered list marker.
func IsListLine(line string) bool {
	return mdItemRe.MatchString(line)
}

// IsTableRow reports whether line is a Markdown pipe-table row.
func IsTableRow(line string) bool {
	return mdTableRowRe.MatchString(strings.TrimSpace(line))
}

// IsTableSep reports whether line is a Markdown table separator row.
func IsTableSep(line string) bool {
	s := strings.TrimSpace(line)
	return strings.Contains(s, "|") && mdTableSepRe.MatchString(s)
}

// UnmarkLine strips inline Markdown links, bold, and italics from one line,
// leaving its words intact.
func UnmarkLine(s string) string {
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = mdBoldRe.ReplaceAllString(s, "$1")
	return stripItalics(s)
}

// stripItalics removes *italic* markers without touching mid-word asterisks
// or spaced multiplication signs.
func stripItalics(s string) string {
	rs := []rune(s)
	var out []rune
	for i := 0; i < len(rs); i++ {
		if rs[i] == '*' && (i == 0 || !isWordOrStar(rs[i-1])) && i+1 < len(rs) && !unicode.IsSpace(rs[i+1]) && rs[i+1] != '*' {
			end := -1
			for j := i + 1; j < len(rs); j++ {
				if rs[j] == '\n' {
					break
				}
				if rs[j] == '*' {
					if !unicode.IsSpace(rs[j-1]) && (j+1 == len(rs) || !isWordOrStar(rs[j+1])) {
						end = j
					}
					break
				}
			}
			if end > i+1 {
				out = append(out, rs[i+1:end]...)
				i = end
				continue
			}
		}
		out = append(out, rs[i])
	}
	return string(out)
}

func isWordOrStar(r rune) bool {
	return r == '*' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// Unmark strips Markdown structure (headings, list markers, table pipes,
// inline bold/italics/links) while keeping every word of the document.
func Unmark(text string) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if IsTableSep(s) {
			continue
		}
		if m := mdHeadingRe.FindStringSubmatch(s); m != nil {
			s = m[2]
		} else if m := mdItemRe.FindStringSubmatch(line); m != nil {
			s = strings.TrimSpace(m[2])
		} else if IsTableRow(s) {
			var cells []string
			for c := range strings.SplitSeq(strings.Trim(s, "|"), "|") {
				if c = strings.TrimSpace(c); c != "" {
					cells = append(cells, c)
				}
			}
			s = strings.Join(cells, " ")
		}
		out = append(out, UnmarkLine(s))
	}
	return strings.Join(out, "\n")
}

// Prose returns only the running prose paragraphs of text, excluding titles,
// Markdown headings, list items, and tables.
func Prose(text string) string {
	var pars []string
	for _, block := range paraSplit.Split(text, -1) {
		var keep []string
		for line := range strings.SplitSeq(block, "\n") {
			s := strings.TrimSpace(line)
			if s == "" || mdHeadingRe.MatchString(s) || mdItemRe.MatchString(line) || IsTableRow(s) {
				continue
			}
			keep = append(keep, UnmarkLine(s))
		}
		par := strings.Join(keep, "\n")
		if par != "" && !IsHeadingLine(par) {
			pars = append(pars, par)
		}
	}
	return strings.Join(pars, "\n\n")
}

// Measured returns the prose stylometry should score. When a document is mostly
// lists or tables (running prose has fewer than half its words), list items and
// table rows are converted into sentences so the draft can still be scored.
func Measured(text string) string {
	p := Prose(text)
	totalWords := len(Words(Unmark(text)))
	if totalWords == 0 {
		return p
	}
	if len(Words(p))*2 >= totalWords {
		return p
	}
	var out []string
	for _, block := range paraSplit.Split(text, -1) {
		var lines []string
		for line := range strings.SplitSeq(block, "\n") {
			s := strings.TrimSpace(line)
			if s == "" || IsTableSep(s) || mdHeadingRe.MatchString(s) {
				continue
			}
			if IsTableRow(s) {
				var cells []string
				for c := range strings.SplitSeq(strings.Trim(s, "|"), "|") {
					if c = strings.TrimSpace(UnmarkLine(c)); c != "" {
						cells = append(cells, c)
					}
				}
				if len(cells) > 0 {
					lines = append(lines, strings.Join(cells, ", ")+".")
				}
				continue
			}
			if m := mdItemRe.FindStringSubmatch(line); m != nil {
				item := strings.TrimSpace(UnmarkLine(m[2]))
				if item == "" {
					continue
				}
				rs := []rune(item)
				rs[0] = unicode.ToUpper(rs[0])
				item = string(rs)
				if !itemEndPunctRe.MatchString(item) {
					item += "."
				}
				lines = append(lines, item)
				continue
			}
			u := UnmarkLine(s)
			if !IsHeadingLine(u) {
				lines = append(lines, u)
			}
		}
		if len(lines) > 0 {
			out = append(out, strings.Join(lines, "\n"))
		}
	}
	return strings.Join(out, "\n\n")
}
