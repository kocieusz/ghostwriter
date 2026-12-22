package voice

import (
	"regexp"
	"slices"
	"strings"

	"github.com/kocieusz/ghostwriter/internal/slips"
	"github.com/kocieusz/ghostwriter/internal/stylo"
)

var (
	locateContractionRe = regexp.MustCompile(`\b\p{L}+'(?:t|s|re|ve|ll|d|m)\b`)
	locateLowerIRe      = regexp.MustCompile(`(?:^|[^\p{L}'])i(?:[^\p{L}']|$)`)
)

// locateFeature returns up to 2 clipped sentences (or paragraphs) from draft
// that best explain why feature feat deviated from the writer's baseline.
func locateFeature(feat string, high bool, draft string, sigs []string) []string {
	text := stylo.Mask(stylo.Measured(stylo.MaskCode(stylo.Normalize(draft))))
	sents := stylo.Sentences(text)
	if len(sents) == 0 {
		return nil
	}

	var picked []string
	switch feat {
	case "mean_sentence_len":
		cp := slices.Clone(sents)
		slices.SortStableFunc(cp, func(a, b string) int {
			la, lb := len(stylo.Words(a)), len(stylo.Words(b))
			if high {
				return lb - la
			}
			return la - lb
		})
		picked = cp[:min(2, len(cp))]
	case "pct_short_sentences":
		if high {
			for _, s := range sents {
				if len(stylo.Words(s)) <= 6 {
					picked = append(picked, s)
					if len(picked) == 2 {
						break
					}
				}
			}
		}
	case "pct_long_sentences":
		if high {
			picked = topSentences(sents, func(s string) float64 {
				n := len(stylo.Words(s))
				if n > 30 {
					return float64(n)
				}
				return 0
			}, 2)
		}
	case "mean_word_len":
		if high {
			picked = topSentences(sents, avgWordLen, 2)
		}
	case "pct_para_initial_connective":
		if !high {
			for _, p := range stylo.Paragraphs(text) {
				if !stylo.StartsWithAny(p, stylo.DiscourseMarkers) {
					picked = append(picked, p)
					if len(picked) == 2 {
						break
					}
				}
			}
		}
	case "nominalization_rate":
		if high {
			picked = topSentences(sents, func(s string) float64 {
				return float64(stylo.Nominalizations(s))
			}, 2)
		}
	case "discourse_marker_rate":
		if high {
			picked = topSentences(sents, phraseCount(stylo.DiscourseMarkers), 2)
		}
	case "hedge_rate":
		if high {
			picked = topSentences(sents, phraseCount(stylo.Hedges), 2)
		}
	case "intensifier_rate":
		if high {
			picked = topSentences(sents, phraseCount(stylo.Intensifiers), 2)
		}
	case "signature_rate":
		if high && len(sigs) > 0 {
			picked = topSentences(sents, phraseCount(sigs), 2)
		}
	case "i_think_rate":
		if high {
			picked = topSentences(sents, phraseCount([]string{"i think", "i would", "i feel", "i guess", "i believe"}), 2)
		}
	case "first_person_rate":
		if high {
			picked = topSentences(sents, phraseCount([]string{"i", "me", "my", "mine", "we", "our", "us", "i'm", "i've", "i'd", "i'll"}), 2)
		}
	case "pct_sent_start_conjunction":
		if high {
			for _, s := range sents {
				if stylo.StartsWithAny(s, []string{"so", "also", "and", "but"}) {
					picked = append(picked, s)
					if len(picked) == 2 {
						break
					}
				}
			}
		}
	case "contraction_rate":
		if high {
			picked = topSentences(sents, func(s string) float64 {
				return float64(len(locateContractionRe.FindAllString(strings.ToLower(s), -1)))
			}, 2)
		}
	case "semicolon_rate":
		if high {
			picked = topSentences(sents, func(s string) float64 {
				return float64(strings.Count(s, ";"))
			}, 2)
		}
	case "lowercase_i_rate":
		if high {
			picked = topSentences(sents, func(s string) float64 {
				return float64(len(locateLowerIRe.FindAllString(s, -1)))
			}, 2)
		}
	case "cap_anomaly_rate":
		if high {
			lowerVocab := map[string]bool{}
			for _, w := range stylo.Words(text) {
				if w == strings.ToLower(w) {
					lowerVocab[w] = true
				}
			}
			picked = topSentences(sents, func(s string) float64 {
				return float64(len(stylo.CapAnomalies([]string{s}, lowerVocab)))
			}, 2)
		}
	case "spelling_deviation_rate":
		if high {
			picked = topSentences(sents, func(s string) float64 {
				return float64(len(slips.Find(s)))
			}, 2)
		}
	}

	if len(picked) == 0 {
		return nil
	}
	out := make([]string, 0, len(picked))
	for _, s := range picked {
		if c := clipSentence(s, 90); c != "" {
			out = append(out, c)
		}
	}
	return out
}

func phraseCount(phrases []string) func(string) float64 {
	return func(s string) float64 {
		return float64(stylo.CountPhrases(stylo.Lower(s), phrases))
	}
}

func avgWordLen(s string) float64 {
	ws := stylo.Words(s)
	if len(ws) == 0 {
		return 0
	}
	total := 0
	for _, w := range ws {
		total += len([]rune(w))
	}
	return float64(total) / float64(len(ws))
}

func topSentences(sents []string, key func(string) float64, k int) []string {
	type scored struct {
		s string
		v float64
	}
	ranked := make([]scored, len(sents))
	for i, s := range sents {
		ranked[i] = scored{s: s, v: key(s)}
	}
	slices.SortStableFunc(ranked, func(a, b scored) int {
		switch {
		case a.v > b.v:
			return -1
		case a.v < b.v:
			return 1
		default:
			return 0
		}
	})
	var out []string
	for i := 0; i < len(ranked) && len(out) < k; i++ {
		if ranked[i].v <= 0 {
			break
		}
		out = append(out, ranked[i].s)
	}
	return out
}

func clipSentence(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	return strings.TrimRight(string(rs[:maxRunes-1]), " ") + "…"
}
