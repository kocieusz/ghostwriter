package voice

import (
	"embed"
	"math"
	"path"
	"slices"
	"strings"
)

// airef holds deliberately generic, assistant-style drafts in the common
// genres. Calibration scores them against the writer's profile to show how far
// a default LLM draft lands from their voice.
//
//go:embed airef/*.txt
var airef embed.FS

// Calibration records how well the profile separates the writer from a
// default AI draft, and the pass mark that follows from it.
type Calibration struct {
	// leave-one-out: each real sample scored against a profile built from the others
	LOOMean float64 `json:"loo_mean"`
	LOOLow  float64 `json:"loo_p25"`
	LOOMin  float64 `json:"loo_min"`
	// generic assistant drafts scored against the full profile
	AIMean      float64 `json:"ai_mean"`
	AIMax       float64 `json:"ai_max"`
	StuffedMean float64 `json:"stuffed_mean,omitempty"`
	StuffedMax  float64 `json:"stuffed_max,omitempty"`
	// Target is the suggested pass mark; Separated reports whether real
	// samples clear it while AI drafts don't.
	Target       float64            `json:"target"`
	Separated    bool               `json:"separated"`
	Samples      []Check            `json:"samples"`
	GenreTargets map[string]float64 `json:"genre_targets,omitempty"`
}

// Check is one calibration score.
type Check struct {
	Name    string  `json:"name"`
	Overall float64 `json:"overall"`
	AI      bool    `json:"ai,omitempty"`
}

// MinCalibrationDocs is the smallest corpus leave-one-out makes sense for.
const MinCalibrationDocs = 4

// Calibrate fills p.Calibration using leave-one-out over docs. It returns nil
// (and leaves p alone) when the corpus is too small.
func Calibrate(p *Profile, docs []Doc) *Calibration {
	groups := map[string][]Doc{}
	for _, d := range docs {
		groups[sourceGroup(d.Name)] = append(groups[sourceGroup(d.Name)], d)
	}
	if len(groups) < MinCalibrationDocs {
		return nil
	}
	c := &Calibration{GenreTargets: map[string]float64{}}
	var loo []float64
	groupScores := map[string][]float64{}
	genreScores := map[string]map[string][]float64{}
	for _, d := range docs {
		group := sourceGroup(d.Name)
		var rest []Doc
		for _, other := range docs {
			if sourceGroup(other.Name) != group {
				rest = append(rest, other)
			}
		}
		r := Score(Build(rest), d.Text, Options{Genre: d.Genre, Target: 1})
		groupScores[group] = append(groupScores[group], r.Overall)
		if genreScores[d.Genre] == nil {
			genreScores[d.Genre] = map[string][]float64{}
		}
		genreScores[d.Genre][group] = append(genreScores[d.Genre][group], r.Overall)
		c.Samples = append(c.Samples, Check{Name: d.Name, Overall: r.Overall})
	}
	for _, scores := range groupScores {
		loo = append(loo, mean(scores))
	}
	entries, _ := airef.ReadDir("airef")
	var ai, stuffed []float64
	aiByGenre := map[string]float64{}
	for _, e := range entries {
		b, err := airef.ReadFile(path.Join("airef", e.Name()))
		if err != nil {
			continue
		}
		genre := strings.TrimSuffix(e.Name(), ".txt")
		text := string(b)
		r := Score(p, text, Options{Genre: genre, Target: 1})
		ai = append(ai, r.Overall)
		aiByGenre[genre] = r.Overall
		c.Samples = append(c.Samples, Check{Name: "ai:" + genre, Overall: r.Overall, AI: true})

		sr := Score(p, Stuff(text, p), Options{Genre: genre, Target: 1})
		stuffed = append(stuffed, sr.Overall)
		if sr.Overall > aiByGenre[genre] {
			aiByGenre[genre] = sr.Overall
		}
	}

	slices.Sort(loo)
	slices.Sort(ai)
	slices.Sort(stuffed)
	c.LOOMean = round(mean(loo), 1)
	c.LOOLow = round(percentile(loo, 0.25), 1)
	c.LOOMin = round(loo[0], 1)
	c.AIMean = round(mean(ai), 1)
	c.AIMax = round(ai[len(ai)-1], 1)
	if len(stuffed) > 0 {
		c.StuffedMean = round(mean(stuffed), 1)
		c.StuffedMax = round(stuffed[len(stuffed)-1], 1)
	}

	// Pass mark: low enough that three in four of the writer's own pieces
	// pass, but never at or below the best generic (or marker-stuffed) AI draft.
	// When those conflict the profile can't tell the two apart yet, so split the
	// difference and say so.
	t := c.LOOLow
	negMax := math.Max(c.AIMax, c.StuffedMax)
	c.Separated = t > negMax+5
	if !c.Separated {
		t = (c.LOOMean + negMax) / 2
	}
	c.Target = math.Round(math.Max(55, math.Min(90, t)))
	for genre, groups := range genreScores {
		benchmark, ok := aiByGenre[genre]
		if !ok || len(groups) < MinCalibrationDocs {
			continue
		}
		var scores []float64
		for _, group := range groups {
			scores = append(scores, mean(group))
		}
		slices.Sort(scores)
		target := percentile(scores, 0.25)
		if target <= benchmark+5 {
			target = (mean(scores) + benchmark) / 2
		}
		c.GenreTargets[genre] = math.Round(math.Max(55, math.Min(90, target)))
	}
	p.Calibration = c
	return c
}

// A shared prefix before "--" identifies excerpts of the same original document.
func sourceGroup(name string) string {
	group, _, _ := strings.Cut(name, "--")
	return group
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var s float64
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

// percentile assumes xs is sorted.
func percentile(xs []float64, q float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	pos := q * float64(len(xs)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	return xs[lo] + (xs[hi]-xs[lo])*(pos-float64(lo))
}
