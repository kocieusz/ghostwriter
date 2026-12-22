package voice

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/kocieusz/ghostwriter/internal/slips"
	"github.com/kocieusz/ghostwriter/internal/stylo"
)

const (
	copyRunLen   = 8
	phraseRunLen = 4
	maxOrigPen   = 30.0
)

// HashSet stores 64-bit n-gram hashes compactly as base64 in JSON so
// profile.json stays small and contains no verbatim sample text.
type HashSet map[uint64]struct{}

func (h HashSet) MarshalJSON() ([]byte, error) {
	if len(h) == 0 {
		return json.Marshal("")
	}
	vals := make([]uint64, 0, len(h))
	for k := range h {
		vals = append(vals, k)
	}
	slices.Sort(vals)
	buf := make([]byte, 8*len(vals))
	for i, v := range vals {
		binary.LittleEndian.PutUint64(buf[8*i:], v)
	}
	return json.Marshal(base64.StdEncoding.EncodeToString(buf))
}

func (h *HashSet) UnmarshalJSON(data []byte) error {
	var enc string
	if err := json.Unmarshal(data, &enc); err != nil {
		return err
	}
	if enc == "" {
		*h = nil
		return nil
	}
	buf, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return err
	}
	if len(buf)%8 != 0 {
		return fmt.Errorf("invalid hash set length %d", len(buf))
	}
	out := make(HashSet, len(buf)/8)
	for i := 0; i < len(buf); i += 8 {
		out[binary.LittleEndian.Uint64(buf[i:])] = struct{}{}
	}
	*h = out
	return nil
}

// OriginalityBaseline captures what the writer's samples allow without turning
// a draft into a collage or parody of their samples.
type OriginalityBaseline struct {
	CopyGrams   HashSet        `json:"copy_grams,omitempty"`
	SingleGrams HashSet        `json:"single_grams,omitempty"`
	SharedRate  float64        `json:"shared_rate"`
	SlipDocs    map[string]int `json:"slip_docs,omitempty"`
	SlipRate    float64        `json:"slip_rate"`
	SlipKinds   []string       `json:"slip_kinds,omitempty"`
	YouMean     float64        `json:"you_mean"`
	YouStd      float64        `json:"you_std"`
	YouDocs     int            `json:"you_docs"`
}

// OriginalityReport records copying, borrowed slips/phrases, and excess
// impersonal "you" in one draft.
type OriginalityReport struct {
	Copied          []string `json:"copied,omitempty"`
	BorrowedSlips   []string `json:"borrowed_slips,omitempty"`
	FreshSlips      []string `json:"fresh_slips,omitempty"`
	SlipsAllowed    int      `json:"slips_allowed,omitempty"`
	SlipsOver       int      `json:"slips_over,omitempty"`
	BorrowedPhrases []string `json:"borrowed_phrases,omitempty"`
	PhrasesAllowed  int      `json:"phrases_allowed,omitempty"`
	PhrasesOver     int      `json:"phrases_over,omitempty"`
	YouRate         float64  `json:"you_rate,omitempty"`
	YouAllowed      float64  `json:"you_allowed,omitempty"`
	YouMean         float64  `json:"you_mean,omitempty"`
	YouOver         bool     `json:"you_over,omitempty"`
}

// Penalty converts the report into points subtracted from the overall score.
func (r OriginalityReport) Penalty() float64 {
	p := 5*float64(len(r.Copied)+len(r.BorrowedSlips)) +
		3*float64(r.SlipsOver+r.PhrasesOver)
	if r.YouOver {
		p += 3
	}
	return math.Min(maxOrigPen, p)
}

// Excess counts non-copy originality violations (borrowed slips, excess fresh
// slips, excess borrowed 4-word phrases, and excess impersonal "you").
func (r OriginalityReport) Excess() int {
	n := len(r.BorrowedSlips) + r.SlipsOver + r.PhrasesOver
	if r.YouOver {
		n++
	}
	return n
}

// HasFindings reports whether anything was flagged.
func (r OriginalityReport) HasFindings() bool {
	return len(r.Copied) > 0 || r.Excess() > 0
}

var (
	origTokRe  = regexp.MustCompile(`[\p{L}\p{N}']+`)
	origCommon = map[string]bool{}
	youWords   = map[string]bool{
		"you": true, "your": true, "yours": true, "yourself": true,
		"you're": true, "you've": true, "you'll": true,
	}
)

func init() {
	for w := range strings.FieldsSeq(`the a an of to in on for and or is are was were it that this with as at by from be will would can
		has have had i we you my our your me us they their there think believe so because all one some them most more
		lot much many very what not do does but if then than just also these those which who people`) {
		origCommon[w] = true
	}
}

func hashGram(words []string) uint64 {
	const (
		offset64 uint64 = 14695981039346656037
		prime64  uint64 = 1099511628211
	)
	h := offset64
	for i, w := range words {
		if i > 0 {
			h ^= ' '
			h *= prime64
		}
		for j := range len(w) {
			h ^= uint64(w[j])
			h *= prime64
		}
	}
	return h
}

func origTokens(text string) ([]string, [][2]int) {
	locs := origTokRe.FindAllStringIndex(text, -1)
	words := make([]string, len(locs))
	spans := make([][2]int, len(locs))
	for i, loc := range locs {
		words[i] = strings.ToLower(text[loc[0]:loc[1]])
		spans[i] = [2]int{loc[0], loc[1]}
	}
	return words, spans
}

func extractRuns(text string, grams HashSet, n int) []string {
	if len(grams) == 0 {
		return nil
	}
	words, spans := origTokens(text)
	if len(words) < n {
		return nil
	}
	var runs []string
	for i := 0; i <= len(words)-n; {
		if _, ok := grams[hashGram(words[i:i+n])]; ok {
			j := i + n
			for j < len(words) {
				if _, ok := grams[hashGram(words[j-n+1:j+1])]; !ok {
					break
				}
				j++
			}
			runs = append(runs, text[spans[i][0]:spans[j-1][1]])
			i = j
		} else {
			i++
		}
	}
	sort.SliceStable(runs, func(i, j int) bool { return len(runs[i]) > len(runs[j]) })
	return runs
}

func distinctiveness(run string) (uncommon, total int) {
	ws, _ := origTokens(run)
	for _, w := range ws {
		if !origCommon[w] {
			uncommon++
		}
	}
	return uncommon, len(ws)
}

func youRate(words []string) float64 {
	if len(words) == 0 {
		return 0
	}
	c := 0
	for _, w := range words {
		if youWords[w] {
			c++
		}
	}
	return 1000 * float64(c) / float64(len(words))
}

func sampleStd(xs []float64) (float64, float64) {
	if len(xs) == 0 {
		return 0, 0
	}
	m := mean(xs)
	if len(xs) < 2 {
		return m, 0
	}
	var v float64
	for _, x := range xs {
		v += (x - m) * (x - m)
	}
	return m, math.Sqrt(v / float64(len(xs)-1))
}

func cleanForOriginality(text string) string {
	return stylo.Mask(stylo.Unmark(stylo.MaskCode(stylo.Normalize(text))))
}

// buildOriginality constructs the anti-collage, slip, and "you" baselines across
// source groups in docs, and fills per-genre "you" stats on p.Genres.
func buildOriginality(docs []Doc, genres map[string]Genre) *OriginalityBaseline {
	if len(docs) == 0 {
		return nil
	}
	copyGroups := map[uint64]map[string]struct{}{}
	phraseGroups := map[uint64]map[string]struct{}{}
	slipGroups := map[string]map[string]struct{}{}

	type docData struct {
		text  string
		group string
		words []string
		grams map[uint64]struct{}
	}
	all := make([]docData, len(docs))
	totalWords := 0
	var youAll []float64
	youByGenre := map[string][]float64{}

	for i, d := range docs {
		flat := cleanForOriginality(d.Text)
		grp := sourceGroup(d.Name)
		ws, _ := origTokens(flat)
		totalWords += len(ws)
		if len(ws) >= 80 {
			yr := youRate(ws)
			youAll = append(youAll, yr)
			youByGenre[d.Genre] = append(youByGenre[d.Genre], yr)
		}
		for _, s := range slips.Find(flat) {
			if slipGroups[s] == nil {
				slipGroups[s] = map[string]struct{}{}
			}
			slipGroups[s][grp] = struct{}{}
		}
		for j := 0; j+copyRunLen <= len(ws); j++ {
			h := hashGram(ws[j : j+copyRunLen])
			if copyGroups[h] == nil {
				copyGroups[h] = map[string]struct{}{}
			}
			copyGroups[h][grp] = struct{}{}
		}
		gset := map[uint64]struct{}{}
		for j := 0; j+phraseRunLen <= len(ws); j++ {
			h := hashGram(ws[j : j+phraseRunLen])
			gset[h] = struct{}{}
			if phraseGroups[h] == nil {
				phraseGroups[h] = map[string]struct{}{}
			}
			phraseGroups[h][grp] = struct{}{}
		}
		all[i] = docData{text: flat, group: grp, words: ws, grams: gset}
	}

	copyGrams := HashSet{}
	for h, gs := range copyGroups {
		if len(gs) == 1 {
			copyGrams[h] = struct{}{}
		}
	}
	singleGrams := HashSet{}
	for h, gs := range phraseGroups {
		if len(gs) == 1 {
			singleGrams[h] = struct{}{}
		}
	}

	// LOO cross-source 4-word sharing rate
	var shared []float64
	for _, dd := range all {
		if len(dd.words) < 80 {
			continue
		}
		onceElsewhere := HashSet{}
		for h := range dd.grams {
			if len(phraseGroups[h]) == 2 {
				onceElsewhere[h] = struct{}{}
			}
		}
		runs := extractRuns(dd.text, onceElsewhere, phraseRunLen)
		shared = append(shared, 1000*float64(len(runs))/float64(len(dd.words)))
	}
	sharedRate := 5.0
	if len(shared) > 0 {
		sharedRate = mean(shared)
	}

	slipDocs := map[string]int{}
	nSlips := 0
	slipList := make([]string, 0, len(slipGroups))
	for s, gs := range slipGroups {
		slipDocs[s] = len(gs)
		nSlips += len(gs)
		slipList = append(slipList, s)
	}
	slices.Sort(slipList)
	slipRate := 0.0
	if totalWords > 0 {
		slipRate = 1000 * float64(nSlips) / float64(totalWords)
	}

	youMean, youStd := sampleStd(youAll)
	for g, ys := range youByGenre {
		if genre, ok := genres[g]; ok {
			gm, gs := sampleStd(ys)
			genre.YouMean = round(gm, 2)
			genre.YouStd = round(gs, 2)
			genre.YouDocs = len(ys)
			genres[g] = genre
		}
	}

	return &OriginalityBaseline{
		CopyGrams:   copyGrams,
		SingleGrams: singleGrams,
		SharedRate:  round(sharedRate, 2),
		SlipDocs:    slipDocs,
		SlipRate:    round(slipRate, 2),
		SlipKinds:   slips.Kinds(slipList),
		YouMean:     round(youMean, 2),
		YouStd:      round(youStd, 2),
		YouDocs:     len(youAll),
	}
}

func checkOriginality(p *Profile, draft, genre string) *OriginalityReport {
	base := p.Originality
	if base == nil {
		return nil
	}
	flat := cleanForOriginality(draft)
	ws, _ := origTokens(flat)
	n := max(1, len(ws))

	copied := extractRuns(flat, base.CopyGrams, copyRunLen)
	foundSlips := slips.Find(flat)
	var borrowed, fresh []string
	seenBorrowed := map[string]bool{}
	for _, s := range foundSlips {
		switch base.SlipDocs[s] {
		case 1:
			if !seenBorrowed[s] {
				seenBorrowed[s] = true
				borrowed = append(borrowed, s)
			}
		case 0:
			fresh = append(fresh, s)
		}
	}
	slipsAllowed := max(1, int(math.Round(2*base.SlipRate*float64(n)/1000)))
	slipsOver := max(0, len(fresh)-slipsAllowed)

	phrases := extractRuns(flat, base.SingleGrams, phraseRunLen)
	sort.SliceStable(phrases, func(i, j int) bool {
		ui, li := distinctiveness(phrases[i])
		uj, lj := distinctiveness(phrases[j])
		if ui != uj {
			return ui > uj
		}
		return li > lj
	})
	phrasesAllowed := max(1, int(math.Round(1.5*base.SharedRate*float64(n)/1000)))
	phrasesOver := max(0, len(phrases)-phrasesAllowed)

	yr := youRate(ws)
	youCheck := false
	youMean, youStd := 0.0, 0.0
	if genre != "" {
		if g, ok := p.Genres[genre]; ok && g.YouDocs > 0 {
			youCheck = true
			youMean, youStd = g.YouMean, g.YouStd
		}
	} else if base.YouDocs > 0 {
		youCheck = true
		youMean, youStd = base.YouMean, base.YouStd
	}
	youAllowed := math.Max(youMean+2*youStd, 6.0)
	youOver := youCheck && yr > youAllowed && yr-youAllowed >= 4.0

	rep := &OriginalityReport{
		Copied:          copied,
		BorrowedSlips:   borrowed,
		FreshSlips:      fresh,
		SlipsAllowed:    slipsAllowed,
		SlipsOver:       slipsOver,
		BorrowedPhrases: phrases,
		PhrasesAllowed:  phrasesAllowed,
		PhrasesOver:     phrasesOver,
		YouRate:         round(yr, 1),
		YouAllowed:      round(youAllowed, 1),
		YouMean:         round(youMean, 1),
		YouOver:         youOver,
	}
	if !rep.HasFindings() {
		return nil
	}
	return rep
}

func clipRun(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	if rs := []rune(s); len(rs) > maxLen {
		return string(rs[:maxLen-1]) + "…"
	}
	return s
}
