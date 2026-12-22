// Package slips distinguishes genuine spelling slips from rare words, names,
// compounds, British variants, and informal slang using embedded dictionaries
// and edit-distance checks.
package slips

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"embed"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

//go:embed data/words.txt.gz data/words_modern.txt.gz
var dataFS embed.FS

const (
	// CleanPer1000 is the slip rate below which a writer is treated as spelling
	// cleanly (drafts should not invent misspellings).
	CleanPer1000 = 1.0
	common1      = 2000 // minimum frequency for a 1-edit slip target
	common2      = 5000 // minimum frequency for a 2-edit slip target
)

var (
	loadOnce  sync.Once
	freqMap   map[string]int
	dictSet   map[string]struct{}
	cacheMu   sync.RWMutex
	slipCache = map[string]bool{}
)

var (
	wordRe      = regexp.MustCompile(`\p{L}+(?:'\p{L}+)?`)
	laughRe     = regexp.MustCompile(`^(?:ha|he|hi|ho|ah|eh|oh|uh|hm|mm|la|xo)+h?$`)
	esEndRe     = regexp.MustCompile(`(?:s|x|z|ch|sh|o)$`)
	aposRepl    = strings.NewReplacer("’", "'", "‘", "'")
	alphabet    = "abcdefghijklmnopqrstuvwxyz"
	irregular   = wordSet(`paid laid said bought brought caught taught thought fought sought built sent spent lent bent
		meant dealt felt kept slept swept wept left lost burnt learnt spelt dreamt knelt leapt crept held told sold
		found ground wound stood understood shot got forgot met led fed bled fled read heard made had did done gone
		went came become began begun ran run sang sung rang rung drank drunk swam swum gave given took taken shook
		shaken woke woken broke broken spoke spoken chose chosen froze frozen stole stolen wrote written rode ridden
		drove driven rose risen ate eaten fell fallen saw seen knew known grew grown threw thrown flew flown drew drawn
		wore worn tore torn swore sworn bore born hid hidden bit bitten forgave forgiven forbade forbidden lay lain sat
		set let put cut hit hurt shut cost quit split spread bet bid cast upset struck stuck stung strung swung hung
		clung flung slung dug spun won shone overpaid underpaid prepaid repaid unpaid`)
	modern = wordSet(`internet online offline email emails website websites smartphone smartphones laptop laptops app apps
		software hardware download downloads upload uploads video videos youtube instagram tiktok facebook
		google wifi computer computers selfie selfies gaming gamer gamers podcast podcasts blog blogs vlog
		covid pandemic lockdown homeschooling teenager teenagers multitasking screenshot screenshots
		anymore addictive coordination carpool carpooling cyberbullying influencer influencers streaming`)
	informalWords = wordSet(`lol lmao lmfao rofl omg omfg btw idk tbh imo imho fyi smh wtf jk ikr nvm brb ttyl gonna wanna gotta
		kinda sorta dunno lemme gimme gotcha ya yeah yep yup nope nah meh ugh hmm mhm uhh umm erm yay woohoo aww eww ooh ahh
		whoa wow hey hiya ok okay cuz coz cos tho thru alright`)
	vesWords = wordSet(`life wife knife leaf loaf half calf wolf shelf self elf thief sheaf`)
	suffixes = [][2]string{
		{"ies", "y"}, {"ier", "y"}, {"iest", "y"}, {"ied", "y"},
		{"es", ""}, {"s", ""}, {"ed", ""}, {"ed", "e"},
		{"d", ""}, {"ing", ""}, {"ing", "e"}, {"ly", ""}, {"ily", "y"},
		{"er", ""}, {"r", ""}, {"est", ""}, {"st", ""},
		{"ness", ""}, {"ment", ""}, {"ments", ""},
	}
	britishToUS = [][2]string{
		{"is", "iz"}, {"ys", "yz"}, {"our", "or"}, {"tre", "ter"},
		{"ence", "ense"}, {"ogue", "og"}, {"ise", "ice"},
		{"oeuvre", "euver"}, {"ae", "e"}, {"oe", "e"},
	}
)

func wordSet(s string) map[string]struct{} {
	m := map[string]struct{}{}
	for w := range strings.FieldsSeq(s) {
		m[w] = struct{}{}
	}
	return m
}

func loadDicts() {
	loadOnce.Do(func() {
		freqMap = make(map[string]int, 165000)
		dictSet = make(map[string]struct{}, 360000)

		if raw, err := dataFS.ReadFile("data/words_modern.txt.gz"); err == nil {
			if gz, err := gzip.NewReader(bytes.NewReader(raw)); err == nil {
				sc := bufio.NewScanner(gz)
				for sc.Scan() {
					w, rest, _ := strings.Cut(sc.Text(), " ")
					if w == "" {
						continue
					}
					c, _ := strconv.Atoi(strings.TrimSpace(rest))
					freqMap[w] = c
					dictSet[w] = struct{}{}
				}
				_ = gz.Close()
			}
		}
		if raw, err := dataFS.ReadFile("data/words.txt.gz"); err == nil {
			if gz, err := gzip.NewReader(bytes.NewReader(raw)); err == nil {
				sc := bufio.NewScanner(gz)
				for sc.Scan() {
					if w := strings.TrimSpace(sc.Text()); w != "" {
						dictSet[w] = struct{}{}
					}
				}
				_ = gz.Close()
			}
		}
		for w := range modern {
			dictSet[w] = struct{}{}
		}
		for w := range irregular {
			dictSet[w] = struct{}{}
		}
	})
}

func isCommon(w string, minFreq int) bool {
	if freqMap[w] >= minFreq {
		return true
	}
	_, okM := modern[w]
	_, okI := irregular[w]
	return okM || okI
}

// IsWord reports whether lowercase w is a known English word (inflected or not,
// British or American).
func IsWord(w string) bool {
	loadDicts()
	if _, ok := dictSet[w]; ok || len(w) <= 3 {
		return true
	}
	if head, _, ok := strings.Cut(w, "'"); ok {
		if len(head) <= 3 {
			return true
		}
		return IsWord(head)
	}
	for _, sr := range suffixes {
		suf, rep := sr[0], sr[1]
		if !strings.HasSuffix(w, suf) || len(w)-len(suf) < 2 {
			continue
		}
		base := w[:len(w)-len(suf)] + rep
		if suf == "s" {
			if _, ok := vesWords[base]; ok {
				continue // "lifes", "wifes"
			}
		}
		if suf == "es" && !esEndRe.MatchString(base) {
			continue
		}
		if _, ok := dictSet[base]; ok {
			return true
		}
		if (suf == "ed" || suf == "ing" || suf == "er" || suf == "est") &&
			len(base) > 3 && base[len(base)-1] == base[len(base)-2] {
			if _, ok := dictSet[base[:len(base)-1]]; ok {
				return true // banned, running, bigger
			}
		}
	}
	for _, pair := range britishToUS {
		if strings.Contains(w, pair[0]) {
			if _, ok := dictSet[strings.ReplaceAll(w, pair[0], pair[1])]; ok {
				return true
			}
		}
	}
	return false
}

// IsCompound reports whether w splits into two modern dictionary words of at
// least three letters each ("timespan", "newswire").
func IsCompound(w string) bool {
	loadDicts()
	for i := 3; i <= len(w)-3; i++ {
		if _, ok1 := freqMap[w[:i]]; ok1 {
			if _, ok2 := freqMap[w[i:]]; ok2 {
				return true
			}
		}
	}
	return false
}

// IsInformal reports whether w is laughter, chat shorthand, or a word
// stretched for emphasis ("hahaha", "lol", "sooo", "pleaseee").
func IsInformal(w string) bool {
	if _, ok := informalWords[w]; ok || laughRe.MatchString(w) {
		return true
	}
	if hasTripleRepeat(w) {
		once := collapseRepeats(w, 1)
		twice := collapseRepeats(w, 2)
		if IsWord(once) || IsWord(twice) {
			return true
		}
		_, ok := informalWords[once]
		return ok
	}
	return false
}

func hasTripleRepeat(s string) bool {
	run := 1
	for i := 1; i < len(s); i++ {
		if s[i] == s[i-1] {
			run++
			if run >= 3 {
				return true
			}
		} else {
			run = 1
		}
	}
	return false
}

func collapseRepeats(s string, maxRun int) string {
	var b strings.Builder
	b.Grow(len(s))
	run := 0
	var prev byte
	for i := 0; i < len(s); i++ {
		if i > 0 && s[i] == prev {
			run++
		} else {
			prev = s[i]
			run = 1
		}
		if run <= maxRun {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func edits1(w string) []string {
	n := len(w)
	seen := make(map[string]struct{}, 54*n+25)
	out := make([]string, 0, 54*n+25)
	add := func(s string) {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	// deletions
	for i := range n {
		add(w[:i] + w[i+1:])
	}
	// transpositions
	for i := range n - 1 {
		if w[i] != w[i+1] {
			add(w[:i] + string([]byte{w[i+1], w[i]}) + w[i+2:])
		}
	}
	// replacements
	for i := range n {
		for c := range len(alphabet) {
			if alphabet[c] != w[i] {
				add(w[:i] + alphabet[c:c+1] + w[i+1:])
			}
		}
	}
	// insertions
	for i := range n + 1 {
		for c := range len(alphabet) {
			add(w[:i] + alphabet[c:c+1] + w[i:])
		}
	}
	return out
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= unicode.MaxASCII {
			return false
		}
	}
	return true
}

func isAllLower(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) && !unicode.IsLower(r) {
			return false
		}
	}
	return true
}

// IsSlip reports whether lowercase token w is a likely misspelling: not a
// known word or informal slang, and within 1 edit of a common word (or 2 edits
// of a very common word for 6+ letter tokens).
func IsSlip(w string) bool {
	if len(w) < 4 || strings.ContainsRune(w, '\'') || !isASCII(w) {
		return false
	}
	cacheMu.RLock()
	if v, ok := slipCache[w]; ok {
		cacheMu.RUnlock()
		return v
	}
	cacheMu.RUnlock()

	loadDicts()
	res := computeSlip(w)

	cacheMu.Lock()
	if len(slipCache) < 20000 {
		slipCache[w] = res
	}
	cacheMu.Unlock()
	return res
}

func computeSlip(w string) bool {
	if IsWord(w) || IsInformal(w) {
		return false
	}
	e1 := edits1(w)
	for _, x := range e1 {
		if isCommon(x, common1) {
			return true
		}
	}
	// Check compounds after 1-edit: "propably" splits as "prop"+"ably" yet is
	// one letter away from "probably".
	if IsCompound(w) {
		return false
	}
	if len(w) >= 6 {
		for _, x := range e1 {
			for _, y := range edits1(x) {
				if isCommon(y, common2) {
					return true
				}
			}
		}
	}
	return false
}

// Find returns the likely spelling slips in text in document order. Tokens
// containing any capital letter (names, "iPhone") or non-ASCII accent are
// skipped.
func Find(text string) []string {
	var out []string
	for _, tok := range wordRe.FindAllString(aposRepl.Replace(text), -1) {
		if isAllLower(tok) && IsSlip(tok) {
			out = append(out, tok)
		}
	}
	return out
}

// Kinds categorises a list of slips into human-readable descriptions (most
// common first), so prompts describe the writer's slip habits without quoting
// specific typos for the model to copy.
func Kinds(found []string) []string {
	loadDicts()
	counts := map[string]int{}
	for _, w := range found {
		e1 := edits1(w)
		slices.Sort(e1)
		fix := ""
		for _, x := range e1 {
			if _, isMod := modern[x]; !isMod && IsWord(x) {
				fix = x
				break
			}
		}
		switch {
		case fix == "":
			counts["a word misspelled the way it sounds"]++
		case len(fix) > len(w):
			idx := firstDiff(w, fix)
			doubled := (idx > 0 && fix[idx] == fix[idx-1]) || (idx+1 < len(fix) && fix[idx] == fix[idx+1])
			if doubled {
				counts["one consonant where English doubles it"]++
			} else {
				counts["a missing letter"]++
			}
		case len(fix) < len(w):
			counts["an extra letter"]++
		case sortedBytes(fix) == sortedBytes(w):
			counts["two letters swapped"]++
		default:
			idx := firstDiff(w, fix)
			if isVowel(w[idx]) && isVowel(fix[idx]) {
				counts["the wrong vowel"]++
			} else {
				counts["a letter that sounds alike swapped in"]++
			}
		}
	}
	type kv struct {
		k string
		v int
	}
	all := make([]kv, 0, len(counts))
	for k, v := range counts {
		all = append(all, kv{k, v})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].v != all[j].v {
			return all[i].v > all[j].v
		}
		return all[i].k < all[j].k
	})
	out := make([]string, len(all))
	for i, e := range all {
		out[i] = e.k
	}
	return out
}

func firstDiff(a, b string) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

func sortedBytes(s string) string {
	b := []byte(s)
	slices.Sort(b)
	return string(b)
}

func isVowel(c byte) bool {
	return c == 'a' || c == 'e' || c == 'i' || c == 'o' || c == 'u'
}
