package voice

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/kocieusz/ghostwriter/internal/facts"
	"github.com/kocieusz/ghostwriter/internal/format"
	"github.com/kocieusz/ghostwriter/internal/slips"
	"github.com/kocieusz/ghostwriter/internal/stylo"
	"github.com/kocieusz/ghostwriter/internal/tells"
)

// feature describes how one feature contributes to resemblance.
type feature struct {
	weight float64
	// banded features are voice density: reaching the writer's mean earns
	// full credit up to band std-devs above it, and only beyond that does
	// overshooting cost (an LLM told to "add hedges" stuffs them in).
	banded bool
	// quirk features earn full credit within [0.5*mean, 1.5*mean]: too clean
	// misses the voice, too many reads as parody.
	quirk bool
	// highOnly features only cost points when the draft sits above
	// mean + max(2*std, 10) (e.g. noun-heavy nominalizations).
	highOnly bool
	low      string // note when the draft is under the writer
	high     string // note when it is over
}

var features = map[string]feature{
	"mean_sentence_len": {1.0, false, false, false,
		"Sentences too short (avg %.0f vs the writer's ~%.0f words); chain clauses the way they do.",
		"Sentences too long (avg %.0f vs the writer's ~%.0f words); split some to match their rhythm."},
	"std_sentence_len": {0.5, false, false, false,
		"Sentence lengths too even (spread %.0f vs ~%.0f); mix short and long ones.", ""},
	"cv_sentence_len": {0.75, false, false, false,
		"Rhythm too uniform (variation %.2f vs ~%.2f); real writing alternates short and long sentences.",
		"Rhythm more erratic than the writer's (variation %.2f vs ~%.2f)."},
	"pct_long_sentences":  {0.5, false, false, false, "", ""},
	"pct_short_sentences": {0.5, false, false, false, "", "Too many very short sentences (%.0f%% vs ~%.0f%%); fragments for effect are an AI habit."},
	"mean_paragraph_sentences": {0.5, false, false, false,
		"Paragraphs too short (%.1f vs ~%.1f sentences); merge some.",
		"Paragraphs too long (%.1f vs ~%.1f sentences); break them up like the writer does."},
	"pct_single_sentence_paragraphs": {0.5, false, false, false, "",
		"Too many one-sentence paragraphs (%.0f%% vs ~%.0f%%); fold one-liners into the paragraph they belong to."},
	"mean_word_len": {0.75, false, false, false, "",
		"Vocabulary too heavy (avg word %.1f vs ~%.1f letters); use the writer's plainer words."},
	"mattr": {0.5, false, false, false, "", ""},
	"discourse_marker_rate": {1.25, true, false, false,
		"Too few of the writer's connectives (%.0f vs ~%.0f per 1000 words); reuse the ones in STYLE.md.",
		"Too much signposting (%.0f vs ~%.0f per 1000 words); ease off."},
	"pct_para_initial_connective": {0.75, true, false, false,
		"Only %.0f%% of paragraphs open with a connective vs the writer's ~%.0f%%; match how they start paragraphs.", ""},
	"pct_sent_start_conjunction": {0.5, true, false, false,
		"Few sentences start with So/And/But/Also (%.0f%% vs ~%.0f%%).", ""},
	"pct_writer_openers": {0.75, false, false, false,
		"Sentence openings don't sound like the writer (%.0f%% vs ~%.0f%% start with their usual words).", ""},
	"comma_per_sentence": {0.75, true, false, false,
		"Few commas per sentence (%.1f vs ~%.1f); the writer's sentences carry more.", ""},
	"pct_run_on_sentences": {0.75, true, false, false,
		"Sentences too tidy (%.0f%% long multi-comma sentences vs ~%.0f%%); let clauses run together like the writer does.", ""},
	"semicolon_rate": {0.3, false, false, false, "",
		"More semicolons than the writer uses (%.1f vs ~%.1f per 1000 words)."},
	"question_rate":    {0.3, false, false, false, "", ""},
	"exclamation_rate": {0.3, false, false, false, "The writer uses more exclamation marks (%.1f vs ~%.1f per 1000 words).", ""},
	"paren_rate":       {0.3, false, false, false, "", ""},
	"first_person_rate": {1.25, true, false, false,
		"Not personal enough (%.0f vs ~%.0f first-person words per 1000); more I, my, we.", ""},
	"second_person_rate": {0.5, false, false, false, "", ""},
	"i_think_rate": {0.75, true, false, false,
		"Add the writer's opinion framing (\"I think\", \"I feel\"): now %.0f vs ~%.0f per 1000 words.", ""},
	"hedge_rate": {0.75, true, false, false,
		"Add hedging (%.0f vs ~%.0f per 1000 words): probably, maybe, kind of.",
		"Hedging overdone (%.0f vs ~%.0f per 1000 words); keep only real doubt."},
	"intensifier_rate": {0.75, true, false, false,
		"Add intensifiers (%.0f vs ~%.0f per 1000 words): really, so, super.",
		"Intensifiers overdone (%.0f vs ~%.0f per 1000 words)."},
	"signature_rate": {1.0, true, false, false,
		"Missing the writer's signature phrases (%.0f vs ~%.0f per 1000 words)", ""},
	"contraction_rate": {0.75, false, false, false,
		"Too few contractions (%.0f vs ~%.0f per 1000 words); the writer contracts (it's, don't).",
		"Too many contractions (%.0f vs ~%.0f per 1000 words); the writer spells them out."},
	"nominalization_rate": {0.75, false, false, true, "",
		"Noun-heavy phrasing (%.0f vs ~%.0f -tion/-ment/-ness words per 1000); use plainer verbs like the writer does."},
	"spelling_deviation_rate": {0.5, false, true, false,
		"Text reads too clean (%.1f vs ~%.1f spelling slips per 1000 words); make fresh slips of the writer's kind rather than reusing sample typos.",
		"Too many spelling slips (%.1f vs ~%.1f per 1000 words); keep only one or two."},
	"lowercase_i_rate": {0.3, false, true, false,
		"The writer often types a lowercase \"i\" (%.0f vs ~%.0f per 1000 words); keep that quirk.",
		"Too many lowercase \"i\" (%.0f vs ~%.0f per 1000 words); keep it occasional."},
	"cap_anomaly_rate": {0.2, false, true, false,
		"No stray capitals (%.1f vs ~%.1f per 1000 words); the writer occasionally capitalises an ordinary word mid-sentence.",
		"Too many stray capitals (%.1f vs ~%.1f per 1000 words); keep it occasional."},
}

// featureNames fixes the iteration order so equal-impact notes come out the
// same way every run.
var featureNames = slices.Sorted(maps.Keys(features))

const (
	fwWeight  = 0.5
	tolerance = 1.6
	band      = 2.0
	quirkLo   = 0.5
	quirkHi   = 1.5
)

// Options tune one scoring run.
type Options struct {
	Genre   string
	Target  float64 // 0 means the calibrated target, else DefaultTarget
	Source  string  // brief or original text to check facts against; empty skips
	Request string  // user's drafting request (used for personal-request and intent checks)
	Clean   bool    // fix spelling/typo expectations instead of expecting raw slips
	Plain   bool    // require plain paragraphs with no Markdown formatting
}

// DefaultTarget is used when the profile is uncalibrated.
const DefaultTarget = 75

// FeatureScore is one feature's contribution.
type FeatureScore struct {
	Draft  float64 `json:"draft"`
	Mean   float64 `json:"mean"`
	Z      float64 `json:"z"`
	Score  float64 `json:"score"`
	Points float64 `json:"points_lost"`
}

// Note is one actionable instruction, ranked by the points it would recover.
type Note struct {
	Points float64  `json:"points"`
	Kind   string   `json:"kind"` // voice, tell, fact, originality, format
	Text   string   `json:"text"`
	LookAt []string `json:"look_at,omitempty"`
}

// Result is a scored draft.
type Result struct {
	Overall            float64                 `json:"overall"`
	Resemblance        float64                 `json:"resemblance"`
	TellPenalty        float64                 `json:"tell_penalty"`
	FactPenalty        float64                 `json:"fact_penalty"`
	OriginalityPenalty float64                 `json:"originality_penalty,omitempty"`
	FormatPenalty      float64                 `json:"format_penalty,omitempty"`
	Band               string                  `json:"band"`
	Target             float64                 `json:"target"`
	Pass               bool                    `json:"pass"`
	Blockers           []string                `json:"blockers,omitempty"`
	Words              int                     `json:"words"`
	Genre              string                  `json:"genre,omitempty"`
	UnseenGenre        bool                    `json:"unseen_genre,omitempty"`
	Notes              []Note                  `json:"notes"`
	Tells              tells.Assessment        `json:"tells"`
	Facts              *facts.Report           `json:"facts,omitempty"`
	Originality        *OriginalityReport      `json:"originality,omitempty"`
	Format             *format.Report          `json:"format,omitempty"`
	Features           map[string]FeatureScore `json:"features"`
}

// Score grades a draft against the profile.
func Score(p *Profile, draft string, o Options) Result {
	sigs := p.Signatures
	unseenGenre := false
	if o.Genre != "" {
		if g, ok := p.Genres[o.Genre]; ok {
			if len(g.Signatures) > 0 {
				sigs = g.Signatures
			}
		} else {
			unseenGenre = true
			sigs = p.CrossGenreSignatures
		}
	}
	opt := stylo.Options{Signatures: sigs, Openers: p.Openers}
	df := stylo.Features(draft, opt)
	words := stylo.WordCount(draft)
	r := Result{Words: words, Features: map[string]FeatureScore{}, Target: o.Target, UnseenGenre: unseenGenre}
	if o.Genre != "" {
		r.Genre = o.Genre
	}
	if r.Target == 0 {
		r.Target = DefaultTarget
		if p.Calibration != nil {
			r.Target = p.Calibration.Target
			if target := p.Calibration.GenreTargets[o.Genre]; target > 0 {
				r.Target = target
			}
		}
	}

	means := map[string]float64{}
	for k, s := range p.Features {
		means[k] = s.Mean
	}
	if g, ok := p.Genres[o.Genre]; ok && o.Genre != "" {
		// shrink the genre mean toward the global one: a genre with two
		// samples is a hint, not a fingerprint
		k := 2.0
		for f, gm := range g.Features {
			if f == "signature_rate" && len(g.Signatures) > 0 && !slices.Equal(g.Signatures, p.Signatures) {
				means[f] = gm
				continue
			}
			means[f] = (float64(g.Docs)*gm + k*means[f]) / (float64(g.Docs) + k)
		}
	}

	// short drafts give noisy rates, so loosen the Gaussian for them
	tol := tolerance
	if words > 0 && p.MedianWords > words {
		tol *= math.Min(2, math.Sqrt(float64(p.MedianWords)/float64(words)))
	}

	personalReq := IsPersonalRequest(o.Request)
	skipFeature := func(name string) bool {
		if _, ok := p.Features[name]; !ok {
			return true
		}
		if name == "spelling_deviation_rate" && (o.Clean || means[name] < slips.CleanPer1000) {
			return true
		}
		if unseenGenre && genreBoundFeatures[name] {
			return true
		}
		if personalReq && name == "first_person_rate" {
			return true
		}
		return false
	}

	var total, got float64
	for _, name := range featureNames {
		if skipFeature(name) {
			continue
		}
		total += features[name].weight
	}
	total += fwWeight

	notes := []Note{}
	for _, name := range featureNames {
		if skipFeature(name) {
			continue
		}
		f := features[name]
		st := p.Features[name]
		mean := means[name]
		sigma := clampSigma(name, mean, st.Std)
		if unseenGenre {
			sigma *= unseenGenreWiden
		}
		d := df[name]
		z := (d - mean) / sigma
		var fs float64
		switch {
		case f.highOnly:
			allowed := mean + math.Max(2*st.Std, 10)
			if d <= allowed {
				fs, z = 1, 0
			} else {
				z = (d - allowed) / sigma
				fs = gauss(z, tol)
			}
		case f.quirk:
			lo, hi := quirkLo*mean, quirkHi*mean
			switch {
			case d >= lo && d <= hi:
				fs, z = 1, 0
			case d < lo:
				z = (d - lo) / sigma
				fs = gauss(z, tol)
			default:
				z = (d - hi) / sigma
				fs = gauss(z, tol)
			}
		case f.banded && d >= mean && d <= mean+band*sigma:
			fs = 1
		case f.banded && d > mean:
			fs = gauss((d-mean-band*sigma)/sigma, tol)
		default:
			fs = gauss(z, tol)
		}
		got += f.weight * fs
		lost := 100 * f.weight * (1 - fs) / total
		r.Features[name] = FeatureScore{round(d, 2), round(mean, 2), round(z, 2), round(fs, 3), round(lost, 1)}
		if fs >= 0.75 {
			continue
		}
		msg := f.low
		if d > mean {
			msg = f.high
		}
		if msg == "" {
			continue
		}
		msg = fmt.Sprintf(msg, d, mean)
		if name == "signature_rate" && len(sigs) > 0 {
			msg += ", e.g. " + quoteList(sigs[:min(4, len(sigs))])
		}
		if name == "pct_writer_openers" && len(p.Openers) > 0 {
			msg += " Their usual openers: " + quoteList(p.Openers) + "."
		}
		notes = append(notes, Note{
			Points: round(lost, 1),
			Kind:   "voice",
			Text:   msg,
			LookAt: locateFeature(name, d > mean, draft, sigs),
		})
	}

	fwc := fwCosine(df, means)
	fws := math.Max(0, math.Min(1, (fwc-0.5)/0.4))
	got += fwWeight * fws
	fwLost := 100 * fwWeight * (1 - fws) / total
	r.Features["function_word_cosine"] = FeatureScore{Draft: round(fwc, 3), Score: round(fws, 3), Points: round(fwLost, 1)}
	if fwc < 0.85 {
		notes = append(notes, Note{Points: round(fwLost, 1), Kind: "voice",
			Text: "The mix of small words (the, and, so, just…) drifts from the writer's; reread a sample and echo its connectors."})
	}
	r.Resemblance = round(100*got/total, 1)

	// AI tells, judged against what this writer does anyway
	baseline := p.Tells
	if genre, ok := p.Genres[o.Genre]; ok && len(genre.Tells) > 0 {
		baseline = make(map[string]tells.Baseline, len(p.Tells))
		weight := float64(genre.Docs) / float64(genre.Docs+2)
		for id, global := range p.Tells {
			local := genre.Tells[id]
			b := tells.Baseline{
				Rate:    weight*local.Rate + (1-weight)*global.Rate,
				DocFrac: weight*local.DocFrac + (1-weight)*global.DocFrac,
			}
			if len(global.Words) > 0 || len(local.Words) > 0 {
				wordsMap := make(map[string]tells.Baseline, len(global.Words)+len(local.Words))
				for w, gw := range global.Words {
					lw := local.Words[w]
					wordsMap[w] = tells.Baseline{
						Rate:    weight*lw.Rate + (1-weight)*gw.Rate,
						DocFrac: weight*lw.DocFrac + (1-weight)*gw.DocFrac,
					}
				}
				for w, lw := range local.Words {
					if _, seen := wordsMap[w]; !seen {
						wordsMap[w] = tells.Baseline{
							Rate:    weight * lw.Rate,
							DocFrac: weight * lw.DocFrac,
						}
					}
				}
				b.Words = wordsMap
			}
			baseline[id] = b
		}
	}
	r.Tells = tells.Assess(tells.Detect(draft), words, baseline)
	r.TellPenalty = r.Tells.Penalty
	for _, f := range r.Tells.Findings {
		if f.Penalty == 0 {
			continue
		}
		where := make([]string, 0, len(f.Examples))
		for _, h := range f.Examples {
			where = append(where, fmt.Sprintf("L%d %q", h.Line, h.Match))
		}
		notes = append(notes, Note{Points: f.Penalty, Kind: "tell", Text: fmt.Sprintf("AI tell, %s (%d× vs %.1f allowed for this writer): %s [%s]",
			f.Name, f.Count, f.Allowed, f.Fix, strings.Join(where, "; "))})
	}
	if r.Tells.HardFail {
		r.Blockers = append(r.Blockers, "contains a hard AI tell (chatbot markup, placeholder or AI self-reference)")
	}

	if o.Source != "" {
		fr := facts.Compare(o.Source, draft)
		r.Facts = &fr
		r.FactPenalty = fr.Penalty()
		add := func(pts float64, what string, items []string) {
			if len(items) > 0 {
				notes = append(notes, Note{Points: pts * float64(len(items)), Kind: "fact", Text: what + quoteList(items)})
			}
		}
		add(5, "Invented numbers not in the source; remove them or ask for the real figures: ", fr.AddedNumbers)
		add(5, "Quotation not in the source; never invent quotes: ", fr.AddedQuotes)
		add(3, "Names not in the source; check they aren't made up: ", fr.AddedNames)
		add(2, "Numbers from the source went missing: ", fr.DroppedNumbers)
		add(1, "Names from the source went missing: ", fr.DroppedNames)
		if fr.Fabricated() {
			r.Blockers = append(r.Blockers, "adds numbers or quotations that are not in the source")
		}
	}

	if orig := checkOriginality(p, draft, o.Genre); orig != nil {
		r.Originality = orig
		r.OriginalityPenalty = round(orig.Penalty(), 1)
		if len(orig.Copied) > 0 {
			shown := make([]string, 0, min(4, len(orig.Copied)))
			for _, c := range orig.Copied[:min(4, len(orig.Copied))] {
				shown = append(shown, fmt.Sprintf("%q", clipRun(c, 80)))
			}
			notes = append(notes, Note{Points: 5 * float64(len(orig.Copied)), Kind: "originality",
				Text: "Copied word for word from a sample; say it in new words: " + strings.Join(shown, "; ")})
			r.Blockers = append(r.Blockers, "copies sentences verbatim from a writing sample")
		}
		if len(orig.BorrowedSlips) > 0 {
			notes = append(notes, Note{Points: 5 * float64(len(orig.BorrowedSlips)), Kind: "originality",
				Text: "Reused one-off misspellings from the samples (" + quoteList(orig.BorrowedSlips) + "); spell them right and make fresh slips instead if the writer makes slips."})
			r.Blockers = append(r.Blockers, "reuses a one-off spelling slip from the samples")
		}
		if orig.SlipsOver > 0 {
			notes = append(notes, Note{Points: 3 * float64(orig.SlipsOver), Kind: "originality",
				Text: fmt.Sprintf("Too many spelling slips (%d vs ~%d allowed for this length); keep one or two and spell the rest right: %s",
					len(orig.FreshSlips), orig.SlipsAllowed, quoteList(orig.FreshSlips[:min(5, len(orig.FreshSlips))]))})
		}
		if orig.PhrasesOver > 0 {
			shown := make([]string, 0, min(5, len(orig.BorrowedPhrases)))
			for _, ph := range orig.BorrowedPhrases[:min(5, len(orig.BorrowedPhrases))] {
				shown = append(shown, fmt.Sprintf("%q", clipRun(ph, 60)))
			}
			notes = append(notes, Note{Points: 3 * float64(orig.PhrasesOver), Kind: "originality",
				Text: fmt.Sprintf("Lines lifted from single samples (%d vs ~%d allowed); rephrase them while keeping only usual connectors: %s",
					len(orig.BorrowedPhrases), orig.PhrasesAllowed, strings.Join(shown, "; "))})
		}
		if orig.YouOver {
			notes = append(notes, Note{Points: 3, Kind: "originality",
				Text: fmt.Sprintf("Too much impersonal \"you\" (%.0f vs ~%.0f per 1000 words in this writer's samples); use \"I\" or \"people\" as they do.",
					orig.YouRate, orig.YouMean)})
		}
		if orig.Excess() >= 2 && len(orig.BorrowedSlips) == 0 {
			r.Blockers = append(r.Blockers, "borrows too many phrases or quirks from the samples")
		}
	}

	if len(p.Formatting) > 0 {
		allow := format.BuildAllowance(p.Formatting, o.Genre, o.Request, o.Source, o.Plain)
		fr := format.Check(draft, allow)
		r.Format = &fr
		r.FormatPenalty = round(fr.Penalty(), 1)
		for _, item := range format.RevisionNotes(fr, o.Genre) {
			notes = append(notes, Note{Points: round(item.Points, 1), Kind: "format", Text: item.Text})
		}
		if fr.HasStrayLinks() {
			r.Blockers = append(r.Blockers, "adds links that are not in the request or source")
		}
		if len(fr.Missing) > 0 {
			r.Blockers = append(r.Blockers, "missing formatting explicitly requested by the prompt")
		}
		if allow.Plain && fr.Excess > 0 {
			r.Blockers = append(r.Blockers, "uses formatting when plain text was requested")
		}
	}

	r.Overall = round(math.Max(0, r.Resemblance-r.TellPenalty-r.FactPenalty-r.OriginalityPenalty-r.FormatPenalty), 1)
	r.Band = "far"
	if r.Overall >= 80 {
		r.Band = "close"
	} else if r.Overall >= 60 {
		r.Band = "medium"
	}
	r.Pass = r.Overall >= r.Target && len(r.Blockers) == 0
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].Points > notes[j].Points })
	r.Notes = notes
	return r
}

// clampSigma keeps a feature's spread inside sensible bounds. Too narrow and a
// writer who never used a semicolon fails any draft with one; too wide and the
// feature stops discriminating.
func clampSigma(name string, mean, std float64) float64 {
	floor := 0.15 * math.Abs(mean)
	switch {
	case strings.HasSuffix(name, "_rate"):
		floor = math.Max(floor, 1.5)
	case strings.HasPrefix(name, "pct_"):
		floor = math.Max(floor, 4)
	case name == "mean_sentence_len" || name == "std_sentence_len":
		floor = math.Max(floor, 1.5)
	default:
		floor = math.Max(floor, 0.02)
	}
	ceil := math.Max(0.6*math.Abs(mean), floor)
	return math.Min(math.Max(std, floor), ceil)
}

func gauss(z, tol float64) float64 { return math.Exp(-0.5 * (z / tol) * (z / tol)) }

func fwCosine(draft, means map[string]float64) float64 {
	var dot, na, nb float64
	for _, w := range stylo.FunctionWords {
		a, b := draft["fw_"+w], means["fw_"+w]
		dot += a * b
		na += a * a
		nb += b * b
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / math.Sqrt(na*nb)
}

func round(x float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(x*p) / p
}

func quoteList(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = fmt.Sprintf("%q", x)
	}
	return strings.Join(q, ", ")
}
