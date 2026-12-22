package voice

import (
	"regexp"
	"slices"
	"strings"

	"github.com/kocieusz/ghostwriter/internal/stylo"
)

const unseenGenreWiden = 1.5

// genreBoundFeatures move more with the genre than with the writer (an email
// carries more "I", "you" and contractions than a report; a post's sentences
// are far shorter than an article's). When scoring a genre with no samples,
// these are skipped instead of forcing another genre's habits onto the draft.
var genreBoundFeatures = map[string]bool{
	"first_person_rate":              true,
	"second_person_rate":             true,
	"i_think_rate":                   true,
	"contraction_rate":               true,
	"hedge_rate":                     true,
	"discourse_marker_rate":          true,
	"pct_para_initial_connective":    true,
	"pct_sent_start_conjunction":     true,
	"mean_paragraph_sentences":       true,
	"pct_single_sentence_paragraphs": true,
	"signature_rate":                 true,
	"mean_sentence_len":              true,
	"std_sentence_len":               true,
	"pct_long_sentences":             true,
	"comma_per_sentence":             true,
}

var personalRequestRe = regexp.MustCompile(`(?i)\b(?:i|i'm|i've|i'd|me|my|mine|myself)\b`)

// IsPersonalRequest reports whether the user's request is about the writer
// ("how I study", "my landlord"), in which case first-person pronouns are
// expected regardless of how impersonal their samples of that genre are.
func IsPersonalRequest(request string) bool {
	if strings.TrimSpace(request) == "" {
		return false
	}
	return personalRequestRe.MatchString(stylo.Normalize(request))
}

// OpenerWarning names a recurring opening phrase from another genre that should
// not leak into a draft of the requested genre.
type OpenerWarning struct {
	Opening string `json:"opening"`
	Genre   string `json:"genre"`
}

var nonOpeningLineRe = regexp.MustCompile(`^\s*(?:#|\||[-*•]\s|\d+[.)]\s)`)

func firstProseWords(text string, n int) string {
	norm := stylo.Normalize(text)
	for line := range strings.SplitSeq(norm, "\n") {
		if nonOpeningLineRe.MatchString(line) {
			continue
		}
		ws := stylo.Words(line)
		if len(ws) >= 4 {
			take := make([]string, min(n, len(ws)))
			for i := range take {
				take[i] = strings.ToLower(ws[i])
			}
			return strings.Join(take, " ")
		}
	}
	return ""
}

// CrossGenreOpeners finds two-word openings that appear in at least two samples
// of another genre and zero samples of targetGenre.
func CrossGenreOpeners(docs []Doc, targetGenre string) []OpenerWarning {
	byGenre := map[string]map[string]int{}
	for _, d := range docs {
		w := firstProseWords(d.Text, 2)
		if w == "" {
			continue
		}
		if byGenre[d.Genre] == nil {
			byGenre[d.Genre] = map[string]int{}
		}
		byGenre[d.Genre][w]++
	}
	mine := byGenre[targetGenre]
	genres := make([]string, 0, len(byGenre))
	for g := range byGenre {
		if g != targetGenre {
			genres = append(genres, g)
		}
	}
	slices.Sort(genres)
	var out []OpenerWarning
	for _, g := range genres {
		counts := byGenre[g]
		type kv struct {
			w string
			n int
		}
		var pairs []kv
		for w, n := range counts {
			if n >= 2 && mine[w] == 0 {
				pairs = append(pairs, kv{w, n})
			}
		}
		slices.SortFunc(pairs, func(a, b kv) int {
			if a.n != b.n {
				return b.n - a.n
			}
			return strings.Compare(a.w, b.w)
		})
		for _, p := range pairs {
			out = append(out, OpenerWarning{Opening: p.w, Genre: g})
		}
	}
	return out
}

// partitionSignatures splits p.Signatures into per-genre phrases (seen in at
// least one sample of that genre) and cross-genre phrases (seen in >=2 genres),
// and updates each genre's signature_rate mean accordingly.
func partitionSignatures(sig []string, docs []Doc, genres map[string]Genre) []string {
	if len(sig) == 0 || len(docs) == 0 {
		return nil
	}
	type docNorm struct {
		genre string
		text  string
		raw   string
	}
	normDocs := make([]docNorm, len(docs))
	for i, d := range docs {
		toks := stylo.Lower(stylo.Mask(stylo.Unmark(stylo.MaskCode(stylo.Normalize(d.Text)))))
		normDocs[i] = docNorm{
			genre: d.Genre,
			text:  " " + strings.Join(toks, " ") + " ",
			raw:   d.Text,
		}
	}
	perGenre := map[string][]string{}
	var cross []string
	for _, phrase := range sig {
		needle := " " + phrase + " "
		seenGenres := map[string]bool{}
		for _, nd := range normDocs {
			if strings.Contains(nd.text, needle) {
				seenGenres[nd.genre] = true
			}
		}
		for g := range seenGenres {
			perGenre[g] = append(perGenre[g], phrase)
		}
		if len(seenGenres) >= 2 {
			cross = append(cross, phrase)
		}
	}
	for g, genre := range genres {
		gsig := perGenre[g]
		genre.Signatures = gsig
		if len(gsig) > 0 && !slices.Equal(gsig, sig) {
			var rates []float64
			opt := stylo.Options{Signatures: gsig}
			for _, nd := range normDocs {
				if nd.genre == g {
					rates = append(rates, stylo.Features(nd.raw, opt)["signature_rate"])
				}
			}
			if len(rates) > 0 {
				genre.Features["signature_rate"] = mean(rates)
			}
		}
		genres[g] = genre
	}
	return cross
}
