package format

import (
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/kocieusz/ghostwriter/internal/stylo"
)

// Formats is the ordered list of tracked document formatting elements.
var Formats = []string{"title", "headings", "lists", "bold", "italics", "table", "links"}

var (
	oneLabel = map[string]string{
		"title":    "a title",
		"headings": "a heading",
		"lists":    "a list",
		"bold":     "a bold phrase",
		"italics":  "a phrase in italics",
		"table":    "a table",
		"links":    "a link",
	}
	manyLabel = map[string]string{
		"title":    "titles",
		"headings": "headings",
		"lists":    "lists",
		"bold":     "bold phrases",
		"italics":  "phrases in italics",
		"table":    "tables",
		"links":    "links",
	}
	inlineFormats = map[string]bool{
		"bold":    true,
		"italics": true,
		"table":   true,
		"links":   true,
	}
)

// RichExt reports whether a filename's format preserves inline Markdown-level
// formatting (bold, italics, tables, links). Plain .txt and .pdf files lose them.
func RichExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".docx", ".md", ".markdown":
		return true
	default:
		return false
	}
}

// Usage records the formatting elements observed in one document.
type Usage struct {
	Title    int      `json:"title"`
	Headings int      `json:"headings"`
	Lists    int      `json:"lists"`
	Bold     int      `json:"bold"`
	Italics  int      `json:"italics"`
	Table    int      `json:"table"`
	Links    int      `json:"links"`
	URLs     []string `json:"urls,omitempty"`
	Words    int      `json:"words"`
}

// Count returns the count for the named format.
func (u Usage) Count(f string) int {
	switch f {
	case "title":
		return u.Title
	case "headings":
		return u.Headings
	case "lists":
		return u.Lists
	case "bold":
		return u.Bold
	case "italics":
		return u.Italics
	case "table":
		return u.Table
	case "links":
		return u.Links
	default:
		return 0
	}
}

// SampleStats records one corpus sample's formatting usage.
type SampleStats struct {
	Genre string `json:"genre"`
	Rich  bool   `json:"rich"`
	Usage
}

// Spec describes the budget for one format element.
type Spec struct {
	Asked bool       `json:"asked,omitempty"`
	Known bool       `json:"known"`
	Rate  float64    `json:"rate"`  // per 1000 words in the writer's samples
	Used  int        `json:"used"`  // total occurrences across samples
	Usual [2]float64 `json:"usual"` // [fixed, per 1000 words] baseline for the genre
}

// Allowance is the formatting budget for one draft.
type Allowance struct {
	Genre    string          `json:"genre"`
	Plain    bool            `json:"plain,omitempty"`
	SameKind bool            `json:"same_kind"`
	Length   int             `json:"length"`
	URLs     []string        `json:"urls,omitempty"`
	Formats  map[string]Spec `json:"formats"`
}

// Over records one format element that exceeded its allowance.
type Over struct {
	Format  string   `json:"format"`
	Found   int      `json:"found"`
	Allowed int      `json:"allowed"`
	URLs    []string `json:"urls,omitempty"`
}

// Report is the result of checking a draft against an Allowance.
type Report struct {
	Features Usage    `json:"features"`
	Over     []Over   `json:"over,omitempty"`
	Missing  []string `json:"missing,omitempty"`
	Excess   int      `json:"excess"`
}

// NoteItem is one actionable formatting note with its penalty points.
type NoteItem struct {
	Points float64
	Text   string
}

// HasStrayLinks reports whether the draft introduced links not present in the
// request or source.
func (r Report) HasStrayLinks() bool {
	for _, o := range r.Over {
		if o.Format == "links" && len(o.URLs) > 0 {
			return true
		}
	}
	return false
}

// Penalty converts formatting excess and missing requested formatting into
// score penalty points (capped at 20).
func (r Report) Penalty() float64 {
	var p float64
	for _, o := range r.Over {
		if o.Format == "links" {
			p += 5 * float64(len(o.URLs))
		} else {
			p += 2 * float64(max(0, o.Found-o.Allowed))
		}
	}
	p += 3 * float64(len(r.Missing))
	return math.Min(20, p)
}

// Features measures the formatting elements used in text. Code blocks and
// inline code spans are masked first so code syntax is not misread as Markdown.
func Features(text string) Usage {
	masked := stylo.MaskCode(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"))
	blocks := parseBlocks(masked)
	if len(blocks) == 0 {
		return Usage{}
	}
	kinds := make([]string, len(blocks))
	flat := make([]string, len(blocks))
	for i, b := range blocks {
		first, _, _ := strings.Cut(b, "\n")
		firstTrim := strings.TrimSpace(first)
		switch {
		case reHeading.MatchString(firstTrim):
			kinds[i] = "heading"
		case reItem.MatchString(first) || stylo.IsListLine(first):
			kinds[i] = "list"
		case reRow.MatchString(firstTrim):
			kinds[i] = "table"
		case reLabel.MatchString(firstTrim) && !strings.Contains(b, "\n"):
			kinds[i] = "label"
		default:
			kinds[i] = "text"
		}
		flat[i] = stylo.Unmark(b)
	}

	bare := findPlainHeadings(flat)
	delete(bare, len(blocks)-1)
	for i := range bare {
		if kinds[i] != "text" {
			delete(bare, i)
		}
	}
	headsSet := map[int]bool{}
	for i, k := range kinds {
		if k == "heading" || (k == "label" && i+1 < len(blocks)) || bare[i] {
			headsSet[i] = true
		}
	}

	title := 0
	if headsSet[0] && !reBareNum.MatchString(strings.TrimSpace(blocks[0])) {
		title = 1
	}
	nHeads := len(headsSet) - title
	if title == 1 && bare[0] && bare[1] {
		nHeads--
	}

	var bodyParts []string
	lists, tables := 0, 0
	for i, b := range blocks {
		switch kinds[i] {
		case "list":
			lists++
		case "table":
			tables++
		}
		if kinds[i] != "heading" && kinds[i] != "label" {
			bodyParts = append(bodyParts, b)
		}
	}
	body := normalizeUnderscores(strings.Join(bodyParts, "\n\n"))
	boldMatches := reBold.FindAllStringIndex(body, -1)
	bodyNoBold := reBold.ReplaceAllString(body, "$1")
	italicCount := countItalics(bodyNoBold)

	linkMatches := reLink.FindAllStringSubmatch(masked, -1)
	urls := make([]string, 0, len(linkMatches))
	for _, m := range linkMatches {
		urls = append(urls, m[2])
	}

	return Usage{
		Title:    title,
		Headings: max(0, nHeads),
		Lists:    lists,
		Bold:     len(boldMatches),
		Italics:  italicCount,
		Table:    tables,
		Links:    len(linkMatches),
		URLs:     urls,
		Words:    len(stylo.Words(stylo.Unmark(masked))),
	}
}

func parseBlocks(text string) []string {
	var blocks []string
	for _, b := range reParaBreak.Split(text, -1) {
		if b = strings.TrimSpace(b); b != "" {
			blocks = append(blocks, b)
		}
	}
	return blocks
}

func countItalics(s string) int {
	rs := []rune(s)
	n := 0
	for i := 0; i < len(rs); i++ {
		if rs[i] == '*' && (i == 0 || !isWordChar(rs[i-1])) && i+1 < len(rs) && !unicode.IsSpace(rs[i+1]) && rs[i+1] != '*' {
			for j := i + 1; j < len(rs); j++ {
				if rs[j] == '\n' {
					break
				}
				if rs[j] == '*' {
					if !unicode.IsSpace(rs[j-1]) && (j+1 == len(rs) || !isWordChar(rs[j+1])) {
						n++
						i = j
					}
					break
				}
			}
		}
	}
	return n
}

// usual holds baseline per-genre formatting allowances [fixed, per 1000 words]
// when the writer's own samples don't show higher usage.
var usual = map[string]map[string][2]float64{
	"report":  {"title": {1, 0}, "headings": {1, 5}, "lists": {1, 2}, "bold": {0, 2}},
	"article": {"title": {1, 0}, "headings": {0, 3}, "lists": {0, 1}, "bold": {0, 1}},
	"essay":   {"title": {1, 0}},
	"email":   {"lists": {0, 2}},
	"answer":  {"lists": {0, 2}, "bold": {0, 1}},
	"chat":    {},
	"social":  {"lists": {0, 1}},
	"other":   {"title": {1, 0}, "headings": {0, 2}, "lists": {1, 0}, "bold": {0, 1}},
}

var (
	askPatterns = map[string]*regexp.Regexp{
		"title": regexp.MustCompile(`(?i)\b(?:with|add|give it|and|plus) (?:a |an )?(?:title|headline)\b|\btitled\b|\b(?:z|ze) tytułem\b|\bzatytułuj\p{L}*|\bzatytułowan\p{L}*|\btytuł\b`),
		"headings": regexp.MustCompile(`(?i)\b(?:sub)?(?:headings?|headers?|headlines)\b|\bsections\b|\bnagłówk\p{L}*|\bnagłówek\b|\bsekcj\p{L}*|\bśródtytuł\p{L}*|\brozdział\p{L}*`),
		"lists": regexp.MustCompile(`(?i)\bbullet(?:ed)?(?: points?| list)?\b|\b(?:numbered|bulleted|ordered)\b|\b(?:as|in|with|into|make|plus) (?:a )?(?:short )?(?:list|points|steps)\b|\bchecklist\b|\blist (?:of|the|them|it)\b|\bwypunkt\p{L}*|\bw punktach\b|\bpunkt(?:y|ach|ami)\b|\blist[aęyą]\b|\bnumerowan\p{L}*|\bkrok(?:i|ach|ami)\b`),
		"bold":    regexp.MustCompile(`(?i)\bbold\p{L}*|\bhighlight\p{L}* (?:the )?(?:key|main|important)\b|\bpogrub\p{L}*|\bwytłuszcz\p{L}*|\bboldem\b`),
		"italics": regexp.MustCompile(`(?i)\bitalic\p{L}*|\bkursyw\p{L}*`),
		"table":   regexp.MustCompile(`(?i)\b(?:in|as|with|into|add|make|include|using|plus) (?:a |an |the )?(?:simple |short |small |comparison )?tables?\b|\btables? (?:of|with|comparing|showing)\b|\btabel\p{L}*|\btabelk\p{L}*`),
		"links":   regexp.MustCompile(`(?i)\b(?:with|add|include) links?\b|\bz link(?:iem|ami)\b`),
	}
	reFormatted = regexp.MustCompile(`(?i)\bformatted\b|\bwith formatting\b|\bformat it\b|\bsformatowan\p{L}*|\bz formatowaniem\b|\bsformatuj\p{L}*`)
	rePlain     = regexp.MustCompile(`(?i)\bplain text\b|\bno formatting\b|\bwithout (?:any )?formatting\b|\bunformatted\b|\bbez formatowania\b|\bzwykł\p{L}* tekst\p{L}*|\bczyst\p{L}* tekst\p{L}*|\bsam tekst\b`)
	reURL       = regexp.MustCompile(`(?:https?://|www\.)[^\s<>()"']+[^\s<>()"'.,;:!?]`)
	reSitePref  = regexp.MustCompile(`^(?:https?://)?(?:www\.)?`)
)

func normalizeSite(url string) string {
	s := reSitePref.ReplaceAllString(strings.ToLower(strings.TrimSpace(url)), "")
	return strings.TrimRight(s, "/")
}

// Asked detects formatting elements explicitly requested in English or Polish
// (or "plain" when plain text / no formatting is requested).
func Asked(request string) map[string]bool {
	out := map[string]bool{}
	if strings.TrimSpace(request) == "" {
		return out
	}
	if rePlain.MatchString(request) {
		out["plain"] = true
		return out
	}
	for f, rx := range askPatterns {
		if rx.MatchString(request) {
			out[f] = true
		}
	}
	if reFormatted.MatchString(request) {
		for _, f := range []string{"title", "headings", "lists", "bold"} {
			out[f] = true
		}
	}
	return out
}

// ExtractURLs extracts normalized site/path keys from the given texts.
func ExtractURLs(texts ...string) []string {
	seen := map[string]bool{}
	var urls []string
	for _, t := range texts {
		for _, u := range reURL.FindAllString(t, -1) {
			key := normalizeSite(u)
			if key != "" && !seen[key] {
				seen[key] = true
				urls = append(urls, key)
			}
		}
	}
	return urls
}

// BuildAllowance computes the formatting budget for a draft of the given genre,
// blending the writer's own formatting habits with genre defaults and request
// overrides.
func BuildAllowance(base []SampleStats, genre, request, source string, forcePlain bool) Allowance {
	k := strings.ToLower(strings.TrimSpace(genre))
	if k == "" {
		k = "other"
	}
	var pool []SampleStats
	for _, b := range base {
		if strings.ToLower(b.Genre) == k {
			pool = append(pool, b)
		}
	}
	sameKind := len(pool) > 0
	if !sameKind {
		pool = base
	}

	want := Asked(request)
	isPlain := forcePlain || want["plain"]
	genreUsual, ok := usual[k]
	if !ok {
		genreUsual = usual["other"]
	}

	fmts := make(map[string]Spec, len(Formats))
	for _, f := range Formats {
		var shows []SampleStats
		for _, b := range pool {
			if !inlineFormats[f] || b.Rich {
				shows = append(shows, b)
			}
		}
		words, used := 0, 0
		for _, b := range shows {
			words += b.Words
			used += b.Count(f)
		}
		rate := 0.0
		if words > 0 {
			rate = 1000 * float64(used) / float64(words)
		}
		fmts[f] = Spec{
			Asked: !isPlain && want[f],
			Known: len(shows) > 0,
			Rate:  rate,
			Used:  used,
			Usual: genreUsual[f],
		}
	}

	avgLen := 300
	if len(pool) > 0 {
		sum := 0
		for _, b := range pool {
			sum += b.Words
		}
		avgLen = int(math.Round(float64(sum) / float64(len(pool))))
	}

	return Allowance{
		Genre:    k,
		Plain:    isPlain,
		SameKind: sameKind,
		Length:   avgLen,
		URLs:     ExtractURLs(request, source),
		Formats:  fmts,
	}
}

// Limit returns how many occurrences of format f a draft of words words may
// contain, or -1 when the request explicitly asked for it (unlimited).
func (a Allowance) Limit(f string, words int) int {
	if a.Plain {
		return 0
	}
	spec := a.Formats[f]
	if f == "links" {
		if spec.Asked {
			return -1
		}
		return 0
	}
	if spec.Asked {
		return -1
	}
	usualCap := int(spec.Usual[0] + spec.Usual[1]*float64(words)/1000.0)
	mine := 0
	if spec.Used > 0 {
		if f == "title" {
			mine = 1
		} else {
			mine = max(1, int(math.Round(2*spec.Rate*float64(words)/1000.0)))
		}
	}
	capVal := max(mine, usualCap)
	if f == "title" {
		return min(1, capVal)
	}
	return capVal
}

// Check compares a draft's formatting against an Allowance.
func Check(text string, a Allowance) Report {
	feat := Features(text)
	words := max(1, feat.Words)
	var over []Over
	var missing []string
	excess := 0

	for _, f := range Formats {
		if f == "links" {
			var stray []string
			if a.Plain {
				stray = append(stray, feat.URLs...)
			} else if !a.Formats["links"].Asked {
				for _, u := range feat.URLs {
					if !slices.Contains(a.URLs, normalizeSite(u)) {
						stray = append(stray, u)
					}
				}
			}
			if len(stray) > 0 {
				allowed := len(feat.URLs) - len(stray)
				over = append(over, Over{Format: f, Found: len(feat.URLs), Allowed: allowed, URLs: stray})
				excess += len(stray)
			}
			continue
		}
		capVal := a.Limit(f, words)
		found := feat.Count(f)
		if capVal >= 0 && found > capVal {
			over = append(over, Over{Format: f, Found: found, Allowed: capVal})
			excess += found - capVal
		}
		if a.Formats[f].Asked && found == 0 && (f == "title" || f == "headings" || f == "lists" || f == "table") {
			missing = append(missing, f)
			excess++
		}
	}

	return Report{
		Features: feat,
		Over:     over,
		Missing:  missing,
		Excess:   excess,
	}
}

func countText(f string, n int) string {
	if n == 1 {
		return oneLabel[f]
	}
	return fmt.Sprintf("%d %s", n, manyLabel[f])
}

func indefiniteGenre(genre string) string {
	k := strings.ToLower(strings.TrimSpace(genre))
	if k == "" || k == "other" {
		return "a text"
	}
	if strings.ContainsRune("aeiou", rune(k[0])) {
		return "an " + k
	}
	return "a " + k
}

func pluralGenre(genre string) string {
	k := strings.ToLower(strings.TrimSpace(genre))
	switch k {
	case "", "other":
		return "texts"
	case "writing":
		return "pieces of writing"
	default:
		if strings.HasSuffix(k, "s") {
			return k + "es"
		}
		return k + "s"
	}
}

// RevisionNotes turns a formatting Report into actionable revision notes.
func RevisionNotes(r Report, genre string) []NoteItem {
	var notes []NoteItem
	if len(r.Over) > 0 {
		var parts []string
		var pts float64
		for _, o := range r.Over {
			if o.Format == "links" {
				shown := o.URLs[:min(3, len(o.URLs))]
				parts = append(parts, "links not given in the request or source ("+strings.Join(shown, ", ")+"): leave them out")
				pts += 5 * float64(len(o.URLs))
			} else if o.Allowed == 0 {
				parts = append(parts, fmt.Sprintf("%s (none here)", countText(o.Format, o.Found)))
				pts += 2 * float64(o.Found)
			} else {
				parts = append(parts, fmt.Sprintf("%s (up to %d here)", countText(o.Format, o.Found), o.Allowed))
				pts += 2 * float64(o.Found-o.Allowed)
			}
		}
		notes = append(notes, NoteItem{
			Points: math.Min(20, pts),
			Text: fmt.Sprintf("More formatting than the writer gives %s like this: %s. Turn it back into plain sentences and paragraphs; keep only what helps the reader.",
				indefiniteGenre(genre), strings.Join(parts, "; ")),
		})
	}
	for _, f := range r.Missing {
		notes = append(notes, NoteItem{
			Points: 3,
			Text:   fmt.Sprintf("The request asks for %s, and the draft has none; add it.", oneLabel[f]),
		})
	}
	return notes
}

// PromptBlock renders a concise formatting brief for ghostwriter context.
func PromptBlock(writer string, a Allowance, genre string) string {
	if writer == "" {
		writer = "the writer"
	}
	if a.Plain {
		return "Plain text requested: paragraphs separated by one blank line only — no title, headings, lists, bold, italics, tables, or links."
	}
	whose := fmt.Sprintf("%s's samples", writer)
	if a.SameKind && genre != "" && genre != "other" {
		whose = fmt.Sprintf("%s's %s", writer, pluralGenre(genre))
	}
	var used []string
	for _, f := range []string{"title", "headings", "lists", "bold", "italics", "table"} {
		if a.Formats[f].Used > 0 {
			used = append(used, manyLabel[f])
		}
	}
	habits := whose + " are plain paragraphs, with no title, headings or lists."
	if len(used) > 0 {
		habits = whose + " use " + strings.Join(used, ", ") + "."
	}

	n := max(200, 50*int(math.Round(float64(a.Length)/50.0)))
	var may, never []string
	for _, f := range []string{"title", "headings", "lists", "bold", "italics", "table"} {
		capVal := a.Limit(f, n)
		switch {
		case capVal < 0:
			if f == "title" {
				may = append(may, "a title (requested)")
			} else {
				may = append(may, manyLabel[f]+" (requested)")
			}
		case capVal == 0:
			if f == "title" {
				never = append(never, "title")
			} else {
				never = append(never, manyLabel[f])
			}
		case f == "title":
			may = append(may, "a title")
		default:
			label := manyLabel[f]
			if capVal == 1 {
				label = strings.TrimPrefix(oneLabel[f], "a ")
			}
			may = append(may, fmt.Sprintf("up to %d %s in ~%d words", capVal, label, n))
		}
	}
	links := "no links"
	if a.Formats["links"].Asked {
		links = "links as requested"
	} else if len(a.URLs) > 0 {
		links = "links only to URLs from the request or source"
	}

	what := strings.ToLower(strings.TrimSpace(genre))
	if what == "" || what == "other" {
		what = "text"
	}
	var allowed string
	if len(may) > 0 {
		neverPart := ""
		if len(never) > 0 {
			neverPart = "not " + strings.Join(never, ", ") + "; "
		}
		allowed = fmt.Sprintf("- For this %s, allowed: %s; %s%s.", what, strings.Join(may, ", "), neverPart, links)
	} else {
		allowed = fmt.Sprintf("- For this %s: plain paragraphs only, no %s; %s.", what, strings.Join(never, ", "), links)
	}

	return strings.Join([]string{
		"- " + habits,
		allowed,
		"- Plain paragraphs are always right. Format only where the writer would to help the reader — never sprinkle bold phrases through paragraphs or put bold labels on list items (\"**Cost:** ...\").",
	}, "\n")
}
