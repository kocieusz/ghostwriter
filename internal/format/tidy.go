// Package format measures document formatting habits, budgets formatting per
// genre and request, and provides opt-in normalizers for Google Docs Markdown
// and plain keyboard text.
package format

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var keyReplacer = map[rune]string{
	'‘': "'", '’': "'", '‚': "'", '‛': "'", '′': "'", 'ʼ': "'", '´': "'", '`': "'",
	'“': `"`, '”': `"`, '„': `"`, '‟': `"`, '″': `"`, '«': `"`, '»': `"`,
	'‹': "'", '›': "'",
	'‐': "-", '‑': "-", '‒': "-", '–': "-", '−': "-", '⁃': "-",
	'—': " - ", '―': " - ",
	'…': "...",
	'•': "-", '·': "-", '‣': "-", '▪': "-", '●': "-", '∙': "-",
	'×': "x", '→': "->", '←': "<-", '↔': "<->", '⇒': "=>",
	'≈': "~", '≤': "<=", '≥': ">=", '≠': "!=",
}

var (
	reCodeFence     = regexp.MustCompile("(?m)^[ \t]*(?:```|~~~).*$\n?")
	reCodeSpan      = regexp.MustCompile("`+([^`\n]+?)`+")
	reImage         = regexp.MustCompile(`!\[[^\]\n]*\]\([^)\n]*\)`)
	reAutolink      = regexp.MustCompile(`<((?:https?://|mailto:)[^>\s]+)>`)
	reHTMLBold      = regexp.MustCompile(`(?i)<(?:b|strong)>(.+?)</(?:b|strong)>`)
	reHTMLItalic    = regexp.MustCompile(`(?i)<(?:i|em)>(.+?)</(?:i|em)>`)
	reHTMLBr        = regexp.MustCompile(`(?i)<br\s*/?>`)
	reHTMLTag       = regexp.MustCompile(`(?i)</?(?:br|p|div|span|u|ins|mark|sup|sub|small|big|b|strong|i|em|s|del|strike|font|center|hr|a)\b[^>\n]*>`)
	reFootnoteDef   = regexp.MustCompile(`(?m)^\[\^[^\]\n]+\]:.*$`)
	reFootnoteRef   = regexp.MustCompile(`\[\^[^\]\n]+\]`)
	reLinkRefDef    = regexp.MustCompile(`(?m)^[ \t]*\[[^\]\n]+\]:[ \t]+\S+.*$`)
	reLinkRefUse    = regexp.MustCompile(`\[([^\]\n]+)\]\[[^\]\n]*\]`)
	reStrike        = regexp.MustCompile(`~~(.+?)~~`)
	reQuadStar      = regexp.MustCompile(`\*{4,}`)
	reMultiSpace    = regexp.MustCompile(` {2,}`)
	reSpacePunct    = regexp.MustCompile(` +([,.;:!?])(\s|$)`)
	reBlockquote    = regexp.MustCompile(`^(?:>\s?)+`)
	reSetext        = regexp.MustCompile(`^(?:=+|-+)$`)
	reRule          = regexp.MustCompile(`^(?:[-*_]){3,}$`)
	reSubjectTitle  = regexp.MustCompile(`(?i)^(\*\*)?(subject|title)\s*:\s*(\*\*)?\s*(.*)$`)
	reHeading       = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	reItem          = regexp.MustCompile(`^(\s*)([-*+]|\d{1,3}[.)])\s+(.*)$`)
	reCheckbox      = regexp.MustCompile(`^\[[ xX]\]\s+`)
	reRow           = regexp.MustCompile(`^\|.*\|$`)
	reSepRow        = regexp.MustCompile(`^\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)*\|?$`)
	reLabel         = regexp.MustCompile(`^(?:\*\*[^*\n]+\*\*:?|\d+(?:\.\d+)*[.)]?)$`)
	reListPrefix    = regexp.MustCompile(`^\s*(?:[-*+•–]|\d{1,3}[.)])\s+`)
	reEndPunct      = regexp.MustCompile(`[.!?:;,]$`)
	reTitleEndPunct = regexp.MustCompile(`[.!?:;,"')]$`)
	reSentEndPunct  = regexp.MustCompile(`[.!?:;]$`)
	reWrappedStart  = regexp.MustCompile(`^[a-z0-9(]`)
	reMarkedTitle   = regexp.MustCompile(`(?i)^(?:#{1,6}\s+.*|\*\*[^*]+\*\*|__[^_]+__|subject\s*:.*|title\s*:.*)$`)
	reNumTitle      = regexp.MustCompile(`^\d+(?:\.\d+)*[.)]?\s+[^.!?]{1,60}$`)
	reBareNum       = regexp.MustCompile(`^\d+(?:\.\d+)*[.)]?$`)
	reGreeting      = regexp.MustCompile(`(?i)^(?:dear|hi|hello|hey|good (?:morning|afternoon|evening)|to whom)\b`)
	reClosing       = regexp.MustCompile(`(?i)^(?:sincerely|regards|best|kind regards|warm regards|thanks|thank you|cheers|yours|all the best|see you)\b`)
	reParaBreak     = regexp.MustCompile(`\n[ \t]*\n`)
	reLink          = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\s]+)\)`)
	reBold          = regexp.MustCompile(`\*\*([^\s*](?:[^*\n]*?[^\s*])?)\*\*`)
)

// Tidy normalizes text to either Google Docs-safe Markdown ("docs") or
// keyboard-only plain paragraphs ("plain").
func Tidy(text, mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "plain":
		return Plain(text)
	default:
		return Docs(text)
	}
}

func mapKeyRune(r rune, prevLetter bool) string {
	if s, ok := keyReplacer[r]; ok {
		return s
	}
	if r == '\t' {
		return " "
	}
	if (r >= ' ' && r <= '~') || r == '\n' {
		return string(r)
	}
	if unicode.Is(unicode.Zs, r) {
		return " "
	}
	if unicode.Is(unicode.Mn, r) && prevLetter {
		return string(r)
	}
	if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Co, r) ||
		unicode.Is(unicode.Cs, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) ||
		unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Sk, r) {
		return ""
	}
	if unicode.IsLetter(r) || unicode.Is(unicode.Nd, r) || unicode.Is(unicode.Sc, r) {
		return string(r)
	}
	return ""
}

// Keyboard converts typographic punctuation and symbols to keyboard characters,
// preserving leading indentation for nested lists.
func Keyboard(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	out := make([]string, len(lines))
	for i, line := range lines {
		leadEnd := 0
		for leadEnd < len(line) && (line[leadEnd] == ' ' || line[leadEnd] == '\t') {
			leadEnd++
		}
		var b strings.Builder
		b.WriteString(strings.ReplaceAll(line[:leadEnd], "\t", "    "))
		prevLetter := false
		for _, r := range line[leadEnd:] {
			b.WriteString(mapKeyRune(r, prevLetter))
			prevLetter = unicode.IsLetter(r)
		}
		out[i] = b.String()
	}
	return strings.Join(out, "\n")
}

func preClean(text string) string {
	text = reCodeFence.ReplaceAllString(text, "")
	text = reCodeSpan.ReplaceAllString(text, "$1")
	text = reImage.ReplaceAllString(text, "")
	text = reAutolink.ReplaceAllString(text, "$1")
	text = reHTMLBold.ReplaceAllString(text, "**$1**")
	text = reHTMLItalic.ReplaceAllString(text, "*$1*")
	text = reHTMLBr.ReplaceAllString(text, "\n")
	text = reHTMLTag.ReplaceAllString(text, "")
	text = reFootnoteDef.ReplaceAllString(text, "")
	text = reFootnoteRef.ReplaceAllString(text, "")
	text = reLinkRefDef.ReplaceAllString(text, "")
	text = reLinkRefUse.ReplaceAllString(text, "$1")
	return text
}

func cleanInline(s string) string {
	s = reStrike.ReplaceAllString(s, "$1")
	s = normalizeUnderscores(s)
	s = reQuadStar.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	s = reMultiSpace.ReplaceAllString(s, " ")
	s = reSpacePunct.ReplaceAllString(s, "$1$2")
	return strings.TrimSpace(s)
}

func normalizeUnderscores(s string) string {
	// Convert __bold__ -> **bold** and _italic_ -> *italic* when not mid-word.
	rs := []rune(s)
	var out []rune
	for i := 0; i < len(rs); i++ {
		if rs[i] == '_' && (i == 0 || !isWordChar(rs[i-1])) {
			// Try __bold__
			if i+2 < len(rs) && rs[i+1] == '_' && !unicode.IsSpace(rs[i+2]) && rs[i+2] != '_' {
				end := -1
				for j := i + 2; j+1 < len(rs); j++ {
					if rs[j] == '\n' {
						break
					}
					if rs[j] == '_' && rs[j+1] == '_' && !unicode.IsSpace(rs[j-1]) && (j+2 == len(rs) || !isWordChar(rs[j+2])) {
						end = j
						break
					}
				}
				if end > i+2 {
					out = append(out, '*', '*')
					out = append(out, rs[i+2:end]...)
					out = append(out, '*', '*')
					i = end + 1
					continue
				}
			}
			// Try _italic_
			if i+1 < len(rs) && !unicode.IsSpace(rs[i+1]) && rs[i+1] != '_' {
				end := -1
				for j := i + 1; j < len(rs); j++ {
					if rs[j] == '\n' {
						break
					}
					if rs[j] == '_' {
						if !unicode.IsSpace(rs[j-1]) && (j+1 == len(rs) || !isWordChar(rs[j+1])) {
							end = j
						}
						break
					}
				}
				if end > i+1 {
					out = append(out, '*')
					out = append(out, rs[i+1:end]...)
					out = append(out, '*')
					i = end
					continue
				}
			}
		}
		out = append(out, rs[i])
	}
	return string(out)
}

func isWordChar(r rune) bool {
	return r == '_' || r == '*' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func unboldHeading(s string) string {
	s = strings.TrimSpace(s)
	trimmed := strings.TrimSuffix(s, ":")
	if strings.HasPrefix(trimmed, "**") && strings.HasSuffix(trimmed, "**") && len(trimmed) > 4 && !strings.Contains(trimmed[2:len(trimmed)-2], "*") {
		return strings.TrimSpace(trimmed[2 : len(trimmed)-2])
	}
	if strings.HasPrefix(trimmed, "*") && strings.HasSuffix(trimmed, "*") && len(trimmed) > 2 && !strings.Contains(trimmed[1:len(trimmed)-1], "*") {
		return strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	}
	return s
}

// Docs normalizes text to keyboard characters and Google Docs-safe Markdown
// (headings, bold, italics, lists, pipe tables, links).
func Docs(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = Keyboard(preClean(text))

	type parsedLine struct {
		kind string
		line string
	}
	var lines []parsedLine
	var stack []int
	seenText := false

	for raw := range strings.SplitSeq(text, "\n") {
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		s := strings.TrimSpace(reBlockquote.ReplaceAllString(strings.TrimSpace(raw), ""))
		if s == "" {
			lines = append(lines, parsedLine{"blank", ""})
			continue
		}
		prev := "blank"
		if len(lines) > 0 {
			prev = lines[len(lines)-1].kind
		}
		if reSetext.MatchString(s) && prev == "text" {
			prevLine := lines[len(lines)-1].line
			if len(strings.Fields(prevLine)) <= 12 && !reEndPunct.MatchString(prevLine) {
				prefix := "## "
				if s[0] == '=' {
					prefix = "# "
				}
				lines[len(lines)-1] = parsedLine{"heading", prefix + unboldHeading(prevLine)}
				continue
			}
		}
		if reRule.MatchString(strings.ReplaceAll(s, " ", "")) {
			continue
		}
		if !seenText {
			seenText = true
			if m := reSubjectTitle.FindStringSubmatch(s); m != nil {
				body := unboldHeading(m[4])
				if strings.EqualFold(m[2], "title") && body != "" {
					lines = append(lines, parsedLine{"heading", "# " + cleanInline(body)})
				}
				continue
			}
		}
		if m := reHeading.FindStringSubmatch(s); m != nil {
			body := cleanInline(unboldHeading(m[2]))
			if body != "" {
				lines = append(lines, parsedLine{"heading", m[1] + " " + body})
			}
			continue
		}
		if m := reItem.FindStringSubmatch(strings.Repeat(" ", indent) + s); m != nil {
			rest := strings.TrimSpace(reCheckbox.ReplaceAllString(m[3], ""))
			if rest == "" {
				continue
			}
			lastNonBlank := ""
			for _, prevLine := range slices.Backward(lines) {
				if prevLine.kind != "blank" {
					lastNonBlank = prevLine.kind
					break
				}
			}
			if lastNonBlank != "item" || len(stack) == 0 {
				stack = []int{indent}
			} else if indent > stack[len(stack)-1]+1 {
				stack = append(stack, indent)
			} else {
				for len(stack) > 1 && indent < stack[len(stack)-1]-1 {
					stack = stack[:len(stack)-1]
				}
			}
			level := min(2, len(stack)-1)
			marker := "-"
			if m[2] != "-" && m[2] != "*" && m[2] != "+" {
				marker = m[2][:len(m[2])-1] + "."
			}
			lines = append(lines, parsedLine{"item", strings.Repeat("    ", level) + marker + " " + cleanInline(rest)})
			continue
		}
		if reRow.MatchString(s) {
			rawCells := strings.Split(strings.Trim(s, "|"), "|")
			if reSepRow.MatchString(s) && prev == "row" {
				seps := make([]string, len(rawCells))
				for i := range seps {
					seps[i] = "---"
				}
				lines = append(lines, parsedLine{"sep", "| " + strings.Join(seps, " | ") + " |"})
			} else {
				cells := make([]string, len(rawCells))
				for i, c := range rawCells {
					cells[i] = cleanInline(strings.TrimSpace(c))
				}
				lines = append(lines, parsedLine{"row", "| " + strings.Join(cells, " | ") + " |"})
			}
			continue
		}
		s = cleanInline(s)
		if s != "" {
			lines = append(lines, parsedLine{"text", s})
		}
	}

	var blocks [][]string
	var kinds []string
	for i, ln := range lines {
		if ln.kind == "blank" {
			continue
		}
		prev := ""
		for j := i - 1; j >= 0; j-- {
			if lines[j].kind != "blank" {
				prev = lines[j].kind
				break
			}
		}
		gap := i > 0 && lines[i-1].kind == "blank"
		if ln.kind == "item" && len(kinds) > 0 && kinds[len(kinds)-1] == "list" && prev == "item" {
			lastItem := blocks[len(blocks)-1][len(blocks[len(blocks)-1])-1]
			sameOrder := isDigitStart(ln.line) == isDigitStart(strings.TrimLeft(lastItem, " "))
			if strings.HasPrefix(ln.line, " ") || strings.HasPrefix(lastItem, " ") || sameOrder {
				blocks[len(blocks)-1] = append(blocks[len(blocks)-1], ln.line)
				continue
			}
		}
		if ln.kind == "text" && len(kinds) > 0 && kinds[len(kinds)-1] == "list" && !gap {
			b := blocks[len(blocks)-1]
			b[len(b)-1] += " " + ln.line
			continue
		}
		if (ln.kind == "row" || ln.kind == "sep") && len(kinds) > 0 && kinds[len(kinds)-1] == "table" && !gap {
			blocks[len(blocks)-1] = append(blocks[len(blocks)-1], ln.line)
			continue
		}
		if ln.kind == "text" && len(kinds) > 0 && kinds[len(kinds)-1] == "text" && !gap {
			b := blocks[len(blocks)-1]
			last := b[len(b)-1]
			if len(last) >= 60 && !reEndPunct.MatchString(last) && reWrappedStart.MatchString(ln.line) {
				b[len(b)-1] = last + " " + ln.line
				continue
			}
		}
		blocks = append(blocks, []string{ln.line})
		blockKind := ln.kind
		switch ln.kind {
		case "item":
			blockKind = "list"
		case "row", "sep":
			blockKind = "table"
		}
		kinds = append(kinds, blockKind)
	}

	var out []string
	for i, b := range blocks {
		if kinds[i] == "table" {
			if len(b) < 2 {
				rawCells := strings.Split(strings.Trim(b[0], "|"), "|")
				var cells []string
				for _, c := range rawCells {
					if c = strings.TrimSpace(c); c != "" {
						cells = append(cells, c)
					}
				}
				b = []string{cleanInline(strings.Join(cells, " "))}
			} else if !reSepRow.MatchString(b[1]) {
				cols := max(1, strings.Count(b[0], "|")-1)
				seps := make([]string, cols)
				for j := range seps {
					seps[j] = "---"
				}
				sep := "| " + strings.Join(seps, " | ") + " |"
				b = append([]string{b[0], sep}, b[1:]...)
			}
		}
		if s := strings.TrimSpace(strings.Join(b, "\n")); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n\n")
}

func isDigitStart(s string) bool {
	return len(s) > 0 && s[0] >= '0' && s[0] <= '9'
}

func isMarkedTitle(par string) bool {
	s := strings.TrimSpace(par)
	if s == "" || strings.Contains(s, "\n") {
		return false
	}
	return reMarkedTitle.MatchString(s) || reNumTitle.MatchString(s)
}

func isShortTitle(par string) bool {
	s := strings.TrimSpace(par)
	if s == "" || strings.Contains(s, "\n") {
		return false
	}
	if len(strings.Fields(s)) > 10 || reTitleEndPunct.MatchString(s) {
		return false
	}
	return !reGreeting.MatchString(s) && !reClosing.MatchString(s)
}

func findPlainHeadings(pars []string) map[int]bool {
	out := map[int]bool{}
	for i, p := range pars {
		if isMarkedTitle(p) {
			out[i] = true
		}
	}
	for i := 0; i < len(pars); {
		j := i
		for j < len(pars) && (out[j] || isShortTitle(pars[j])) {
			j++
		}
		if j > i && j < len(pars) && len(strings.Fields(pars[j])) >= 8 {
			for k := i; k < j; k++ {
				out[k] = true
			}
		}
		if j == i {
			i++
		} else {
			i = j
		}
	}
	return out
}

// Plain converts text to plain keyboard-only paragraphs: no Markdown, titles,
// headings, list markers, or tables.
func Plain(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = Keyboard(preClean(text))

	var pars []string
	for _, p := range reParaBreak.Split(text, -1) {
		if p = strings.TrimSpace(p); p != "" {
			pars = append(pars, p)
		}
	}
	if len(pars) == 0 {
		return ""
	}
	titles := findPlainHeadings(pars)
	delete(titles, len(pars)-1) // never drop final paragraph (e.g. sign-off name)

	var out []string
	for i, par := range pars {
		if titles[i] {
			continue
		}
		rows := strings.Split(par, "\n")
		for len(rows) > 1 && (isMarkedTitle(rows[0]) || isShortTitle(rows[0])) && len(strings.Fields(rows[1])) >= 8 {
			rows = rows[1:]
		}
		lowerCount := 0
		anyPunct := false
		for _, r := range rows {
			rs := []rune(strings.TrimSpace(r))
			if len(rs) > 0 && unicode.IsLower(rs[0]) {
				lowerCount++
			}
			if reEndPunct.MatchString(strings.TrimSpace(r)) {
				anyPunct = true
			}
		}
		unmarked := len(rows) > 1 && lowerCount >= 2 && !anyPunct

		var lines []string
		for _, line := range rows {
			trimmed := strings.TrimSpace(reBlockquote.ReplaceAllString(strings.TrimSpace(line), ""))
			if trimmed == "" {
				continue
			}
			if reRow.MatchString(trimmed) {
				if reSepRow.MatchString(trimmed) {
					continue
				}
				rawCells := strings.Split(strings.Trim(trimmed, "|"), "|")
				var cells []string
				for _, c := range rawCells {
					if c = strings.TrimSpace(stripInlineMarkdown(c)); c != "" {
						cells = append(cells, c)
					}
				}
				if len(cells) > 0 {
					line = strings.Join(cells, ", ") + "."
				} else {
					continue
				}
			} else {
				rs := []rune(trimmed)
				bare := unmarked && len(rs) > 0 && unicode.IsLower(rs[0])
				if reListPrefix.MatchString(trimmed) || bare {
					line = strings.TrimSpace(reListPrefix.ReplaceAllString(trimmed, ""))
					line = strings.TrimSpace(reCheckbox.ReplaceAllString(line, ""))
					if line != "" {
						lrs := []rune(line)
						lrs[0] = unicode.ToUpper(lrs[0])
						line = string(lrs)
						if !reSentEndPunct.MatchString(line) {
							line += "."
						}
					}
				} else {
					line = trimmed
				}
				line = reHeading.ReplaceAllString(line, "$2")
				line = stripInlineMarkdown(line)
			}
			line = reMultiSpace.ReplaceAllString(strings.TrimSpace(line), " ")
			line = reSpacePunct.ReplaceAllString(line, "$1$2")
			if line != "" {
				lines = append(lines, line)
			}
		}
		if len(lines) > 0 {
			out = append(out, strings.Join(lines, "\n"))
		}
	}
	return strings.Join(out, "\n\n")
}

func stripInlineMarkdown(s string) string {
	s = reLink.ReplaceAllString(s, "$1")
	s = reStrike.ReplaceAllString(s, "$1")
	s = normalizeUnderscores(s)
	s = reBold.ReplaceAllString(s, "$1")
	return stripItalics(s)
}

func stripItalics(s string) string {
	rs := []rune(s)
	var out []rune
	for i := 0; i < len(rs); i++ {
		if rs[i] == '*' && (i == 0 || !isWordChar(rs[i-1])) && i+1 < len(rs) && !unicode.IsSpace(rs[i+1]) && rs[i+1] != '*' {
			end := -1
			for j := i + 1; j < len(rs); j++ {
				if rs[j] == '\n' {
					break
				}
				if rs[j] == '*' {
					if !unicode.IsSpace(rs[j-1]) && (j+1 == len(rs) || !isWordChar(rs[j+1])) {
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
