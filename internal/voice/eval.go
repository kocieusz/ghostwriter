package voice

import (
	"errors"
	"math"
	"math/rand/v2"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/kocieusz/ghostwriter/internal/stylo"
)

// EvalOptions controls an evaluation run.
type EvalOptions struct {
	Target             float64
	ByGenre            bool
	NoDefaultImpostors bool
}

// ScoreSummary summarises a set of overall scores.
type ScoreSummary struct {
	N      int     `json:"n"`
	Min    float64 `json:"min"`
	Median float64 `json:"median"`
	Max    float64 `json:"max"`
}

// ScoredDoc is one document's evaluation score.
type ScoredDoc struct {
	Name  string  `json:"name"`
	Genre string  `json:"genre,omitempty"`
	Score float64 `json:"score"`
}

// PassCounts records how many documents cleared the target.
type PassCounts struct {
	Genuine   int `json:"genuine"`
	Impostors int `json:"impostors"`
	Stuffed   int `json:"stuffed"`
}

// CrossGenreEval holds cross-genre holdout scores.
type CrossGenreEval struct {
	Genuine        ScoreSummary `json:"genuine"`
	AUCVsImpostors float64      `json:"auc_vs_impostors"`
	Scores         []ScoredDoc  `json:"scores"`
}

// EvalReport measures how well the scorer separates genuine writing from
// impostors and marker-stuffed gaming attacks.
type EvalReport struct {
	NDocs                     int             `json:"n_docs"`
	TotalWords                int             `json:"total_words"`
	Target                    float64         `json:"target"`
	GenuineLOO                ScoreSummary    `json:"genuine_loo"`
	Impostors                 ScoreSummary    `json:"impostors"`
	StuffedImpostors          ScoreSummary    `json:"stuffed_impostors"`
	PassAtTarget              PassCounts      `json:"pass_at_target"`
	AUCVsImpostors            float64         `json:"auc_vs_impostors"`
	AUCVsImpostorsCI95        [2]float64      `json:"auc_vs_impostors_ci95"`
	AUCVsStuffed              float64         `json:"auc_vs_stuffed"`
	EER                       float64         `json:"eer"`
	EERThreshold              float64         `json:"eer_threshold"`
	BestThreshold             float64         `json:"best_threshold"`
	BestThresholdGenuinePass  float64         `json:"best_threshold_genuine_pass"`
	BestThresholdImpostorPass float64         `json:"best_threshold_impostor_pass"`
	Genuine                   []ScoredDoc     `json:"genuine"`
	ImpostorScores            []ScoredDoc     `json:"impostor_scores"`
	StuffedScores             []ScoredDoc     `json:"stuffed_scores"`
	CrossGenre                *CrossGenreEval `json:"cross_genre,omitempty"`
}

// DefaultImpostors loads the embedded generic AI drafts used as baseline impostors.
func DefaultImpostors() []Doc {
	entries, _ := airef.ReadDir("airef")
	out := make([]Doc, 0, len(entries))
	for _, e := range entries {
		b, err := airef.ReadFile(path.Join("airef", e.Name()))
		if err != nil {
			continue
		}
		genre := strings.TrimSuffix(e.Name(), ".txt")
		text := string(b)
		out = append(out, Doc{
			Name:  "ai:" + genre,
			Genre: genre,
			Words: stylo.WordCount(text),
			Text:  text,
		})
	}
	return out
}

// Stuff pads each paragraph of text with the writer's markers and top signature
// phrases — a crude gaming attack that leaves the underlying AI prose intact.
func Stuff(text string, p *Profile) string {
	sigs := ""
	if p != nil && len(p.Signatures) > 0 {
		sigs = strings.Join(p.Signatures[:min(4, len(p.Signatures))], ", ")
	}
	tail := " I think it is really very important, for example, and also maybe so yes."
	if sigs != "" {
		tail = " I think it is really very important, for example, and also maybe " + sigs + ", so yes."
	}
	paras := stylo.Paragraphs(text)
	if len(paras) == 0 {
		return text
	}
	out := make([]string, 0, len(paras))
	for _, para := range paras {
		rs := []rune(para)
		if len(rs) > 0 {
			rs[0] = unicode.ToLower(rs[0])
		}
		out = append(out, "So, I think that for sure, "+string(rs)+tail)
	}
	return strings.Join(out, "\n\n")
}

// Eval evaluates separation between leave-one-out genuine samples, impostors,
// and marker-stuffed impostor copies.
func Eval(docs []Doc, extraImpostors []Doc, opts EvalOptions) (*EvalReport, error) {
	groups := map[string]bool{}
	totalWords := 0
	for _, d := range docs {
		groups[sourceGroup(d.Name)] = true
		if d.Words > 0 {
			totalWords += d.Words
		} else {
			totalWords += stylo.WordCount(d.Text)
		}
	}
	if len(groups) < 3 {
		return nil, errors.New("need at least 3 independent source documents for leave-one-out evaluation")
	}

	var impostors []Doc
	if !opts.NoDefaultImpostors {
		impostors = append(impostors, DefaultImpostors()...)
	}
	impostors = append(impostors, extraImpostors...)
	if len(impostors) == 0 {
		return nil, errors.New("no impostor texts found; pass --impostors <dir> or omit --no-default-impostors")
	}

	full := Build(docs)
	target := opts.Target
	if target <= 0 {
		target = DefaultTarget
		if cal := Calibrate(full, docs); cal != nil {
			target = cal.Target
		}
	}

	genuineDocs, genuineVals := evalGenuine(docs, false)
	impDocs := make([]ScoredDoc, 0, len(impostors))
	impVals := make([]float64, 0, len(impostors))
	stfDocs := make([]ScoredDoc, 0, len(impostors))
	stfVals := make([]float64, 0, len(impostors))
	for _, imp := range impostors {
		r := Score(full, imp.Text, Options{Genre: imp.Genre, Target: target})
		impDocs = append(impDocs, ScoredDoc{Name: imp.Name, Genre: imp.Genre, Score: r.Overall})
		impVals = append(impVals, r.Overall)

		sr := Score(full, Stuff(imp.Text, full), Options{Genre: imp.Genre, Target: target})
		stfDocs = append(stfDocs, ScoredDoc{Name: imp.Name, Genre: imp.Genre, Score: sr.Overall})
		stfVals = append(stfVals, sr.Overall)
	}

	neg := append(slices.Clone(impVals), stfVals...)
	ci := AUCCI(genuineVals, impVals, 2000, 1234)
	eerVal, eerThresh := EER(genuineVals, neg)
	bestT, genPass, impPass := BestThreshold(genuineVals, neg)

	rep := &EvalReport{
		NDocs:                     len(docs),
		TotalWords:                totalWords,
		Target:                    round(target, 1),
		GenuineLOO:                summarizeScores(genuineVals),
		Impostors:                 summarizeScores(impVals),
		StuffedImpostors:          summarizeScores(stfVals),
		PassAtTarget:              PassCounts{Genuine: countAtLeast(genuineVals, target), Impostors: countAtLeast(impVals, target), Stuffed: countAtLeast(stfVals, target)},
		AUCVsImpostors:            round(AUC(genuineVals, impVals), 3),
		AUCVsImpostorsCI95:        [2]float64{round(ci[0], 3), round(ci[1], 3)},
		AUCVsStuffed:              round(AUC(genuineVals, stfVals), 3),
		EER:                       round(eerVal, 3),
		EERThreshold:              round(eerThresh, 1),
		BestThreshold:             round(bestT, 1),
		BestThresholdGenuinePass:  round(genPass, 3),
		BestThresholdImpostorPass: round(impPass, 3),
		Genuine:                   genuineDocs,
		ImpostorScores:            impDocs,
		StuffedScores:             stfDocs,
	}

	if opts.ByGenre {
		cgDocs, cgVals := evalGenuine(docs, true)
		rep.CrossGenre = &CrossGenreEval{
			Genuine:        summarizeScores(cgVals),
			AUCVsImpostors: round(AUC(cgVals, impVals), 3),
			Scores:         cgDocs,
		}
	}
	return rep, nil
}

func evalGenuine(docs []Doc, byGenre bool) ([]ScoredDoc, []float64) {
	scored := make([]ScoredDoc, 0, len(docs))
	vals := make([]float64, 0, len(docs))
	for _, held := range docs {
		heldGroup := sourceGroup(held.Name)
		var rest []Doc
		for _, other := range docs {
			if byGenre {
				if other.Genre != held.Genre {
					rest = append(rest, other)
				}
			} else if sourceGroup(other.Name) != heldGroup {
				rest = append(rest, other)
			}
		}
		if len(rest) == 0 {
			continue
		}
		r := Score(Build(rest), held.Text, Options{Genre: held.Genre, Target: 1})
		scored = append(scored, ScoredDoc{Name: held.Name, Genre: held.Genre, Score: r.Overall})
		vals = append(vals, r.Overall)
	}
	return scored, vals
}

// AUC computes the exact ROC-AUC (Mann-Whitney U statistic) between positive
// (genuine) and negative (impostor) scores.
func AUC(pos, neg []float64) float64 {
	if len(pos) == 0 || len(neg) == 0 {
		return 0
	}
	wins := 0.0
	for _, p := range pos {
		for _, n := range neg {
			switch {
			case p > n:
				wins += 1
			case p == n:
				wins += 0.5
			}
		}
	}
	return wins / float64(len(pos)*len(neg))
}

// AUCCI computes a deterministic bootstrap 95% confidence interval for AUC.
func AUCCI(pos, neg []float64, nBoot int, seed uint64) [2]float64 {
	if len(pos) == 0 || len(neg) == 0 || nBoot <= 0 {
		return [2]float64{}
	}
	rng := rand.New(rand.NewPCG(seed, 1))
	vals := make([]float64, nBoot)
	pSample := make([]float64, len(pos))
	nSample := make([]float64, len(neg))
	for b := range nBoot {
		for i := range pos {
			pSample[i] = pos[rng.IntN(len(pos))]
		}
		for i := range neg {
			nSample[i] = neg[rng.IntN(len(neg))]
		}
		vals[b] = AUC(pSample, nSample)
	}
	slices.Sort(vals)
	loIdx := int(0.025 * float64(nBoot))
	hiIdx := max(0, int(0.975*float64(nBoot))-1)
	return [2]float64{vals[loIdx], vals[hiIdx]}
}

func candidateThresholds(pos, neg []float64) []float64 {
	all := make([]float64, 0, len(pos)+len(neg))
	all = append(all, pos...)
	all = append(all, neg...)
	slices.Sort(all)
	uniq := slices.Compact(all)
	if len(uniq) == 0 {
		return []float64{DefaultTarget}
	}
	out := make([]float64, 0, len(uniq)+1)
	out = append(out, uniq[0]-0.1)
	for i := 0; i+1 < len(uniq); i++ {
		out = append(out, (uniq[i]+uniq[i+1])/2)
	}
	out = append(out, uniq[len(uniq)-1]+0.1)
	return out
}

func errorRates(t float64, pos, neg []float64) (frr, far float64) {
	if len(pos) > 0 {
		miss := 0
		for _, p := range pos {
			if p < t {
				miss++
			}
		}
		frr = float64(miss) / float64(len(pos))
	}
	if len(neg) > 0 {
		pass := 0
		for _, n := range neg {
			if n >= t {
				pass++
			}
		}
		far = float64(pass) / float64(len(neg))
	}
	return frr, far
}

// EER returns the equal-error rate and the threshold at which FRR ≈ FAR.
func EER(pos, neg []float64) (float64, float64) {
	if len(pos) == 0 || len(neg) == 0 {
		return 0, DefaultTarget
	}
	bestT := float64(DefaultTarget)
	bestDiff := math.Inf(1)
	bestEER := 0.0
	for _, t := range candidateThresholds(pos, neg) {
		frr, far := errorRates(t, pos, neg)
		if diff := math.Abs(frr - far); diff < bestDiff {
			bestDiff = diff
			bestT = t
			bestEER = (frr + far) / 2
		}
	}
	return bestEER, bestT
}

// BestThreshold finds the Youden's J threshold maximizing (genuine pass rate -
// impostor pass rate), breaking ties toward the stricter (higher) threshold.
func BestThreshold(pos, neg []float64) (threshold, genuinePass, impostorPass float64) {
	if len(pos) == 0 || len(neg) == 0 {
		return DefaultTarget, 0, 0
	}
	bestJ := math.Inf(-1)
	for _, t := range candidateThresholds(pos, neg) {
		frr, far := errorRates(t, pos, neg)
		j := (1 - frr) - far
		if j > bestJ || (j == bestJ && t > threshold) {
			bestJ = j
			threshold = t
			genuinePass = 1 - frr
			impostorPass = far
		}
	}
	return threshold, genuinePass, impostorPass
}

func summarizeScores(xs []float64) ScoreSummary {
	if len(xs) == 0 {
		return ScoreSummary{}
	}
	cp := slices.Clone(xs)
	slices.Sort(cp)
	var med float64
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		med = cp[mid]
	} else {
		med = (cp[mid-1] + cp[mid]) / 2
	}
	return ScoreSummary{
		N:      len(cp),
		Min:    round(cp[0], 1),
		Median: round(med, 1),
		Max:    round(cp[len(cp)-1], 1),
	}
}

func countAtLeast(xs []float64, t float64) int {
	n := 0
	for _, x := range xs {
		if x >= t {
			n++
		}
	}
	return n
}
