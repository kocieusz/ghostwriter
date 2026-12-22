package voice

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// corpus loads the fictional writer in testdata: casual, uses em dashes and
// "in conclusion", signs off with "haha" and "thanks a lot".
func corpus(t *testing.T) []Doc {
	t.Helper()
	paths, err := filepath.Glob("testdata/writer/*.txt")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	var docs []Doc
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(p)
		docs = append(docs, Doc{Name: name, Genre: strings.SplitN(name, "_", 2)[0], Text: string(b)})
	}
	return docs
}

const inVoice = `So the printer on our floor is broken again — it jams on every second page and then just blinks at you. Great. I tried Tomek's reset trick a couple times and it barely held for five minutes.

Honestly I think we should stop fixing it. It's the third time this month and I'm really done, so let's just ask for a new one, I'm happy to write to facilities if nobody else wants to, it's not a big deal.

Also if anyone needs to print something urgent, the one on the fourth floor works fine, I checked this morning haha.`

// inVoiceStuffed keeps the writer's markers but is otherwise default AI prose.
const inVoiceStuffed = `Honestly I think the printer situation is not just an inconvenience — it is a fundamental challenge to our productivity, collaboration, and morale haha.

At its core, a reliable printer plays a crucial role in our workflow, highlighting the profound connection between tools and performance. Also it's kind of a pivotal moment, honestly, so we must navigate the complexities of this evolving landscape.

In conclusion, a new printer stands as a testament to our commitment to excellence. It's not just about printing; it's about how we work, and I think that's really true.`

func TestCalibrationSeparatesWriterFromAI(t *testing.T) {
	docs := corpus(t)
	p := Build(docs)
	c := Calibrate(p, docs)
	if c == nil {
		t.Fatal("expected calibration with 6 docs")
	}
	if !c.Separated || c.LOOMean < c.AIMax+20 {
		t.Fatalf("writer and AI drafts should be far apart: %+v", c)
	}
}

func TestScoreRanksVoiceAboveStuffedAI(t *testing.T) {
	docs := corpus(t)
	p := Build(docs)
	Calibrate(p, docs)

	good := Score(p, inVoice, Options{Genre: "email"})
	bad := Score(p, inVoiceStuffed, Options{Genre: "email"})
	if !good.Pass {
		t.Errorf("in-voice draft should pass: overall %.1f target %.1f notes %v", good.Overall, good.Target, good.Notes)
	}
	if bad.Pass || bad.TellPenalty < 20 {
		t.Errorf("stuffed AI draft should fail on tells: overall %.1f tells %.1f", bad.Overall, bad.TellPenalty)
	}
	if good.Overall-bad.Overall < 30 {
		t.Errorf("want a wide gap, got good %.1f bad %.1f", good.Overall, bad.Overall)
	}
}

// The writer uses em dashes and "in conclusion", so those must not be
// penalised in their drafts.
func TestBaselineKeepsWritersOwnHabits(t *testing.T) {
	docs := corpus(t)
	p := Build(docs)
	r := Score(p, inVoice, Options{})
	for _, f := range r.Tells.Findings {
		if f.Rule == "em_dash" && f.Penalty > 0 {
			t.Fatalf("writer's own dash habit penalised: %+v", f)
		}
	}
}

func TestBandedFeaturesPenaliseStuffing(t *testing.T) {
	docs := corpus(t)
	p := Build(docs)
	stuffed := strings.Repeat("I think maybe I probably kind of guess honestly. ", 20)
	r := Score(p, stuffed, Options{})
	if fs := r.Features["hedge_rate"]; fs.Score > 0.5 {
		t.Fatalf("hedge stuffing should cost points: %+v", fs)
	}
}

func TestFactCheckBlocksInventedNumbers(t *testing.T) {
	docs := corpus(t)
	p := Build(docs)
	brief := "Printer on our floor broken again. Tomek's trick worked briefly. Ask facilities for a new one."
	r := Score(p, inVoice+"\n\nIt has jammed 47 times since March.", Options{Source: brief})
	if r.Pass || r.Facts == nil || !slices.Contains(r.Facts.AddedNumbers, "47") {
		t.Fatalf("invented number should block: pass=%v facts=%+v", r.Pass, r.Facts)
	}
}

func TestSignaturesMergeShiftedWindows(t *testing.T) {
	texts := []string{
		"well at the end of the day it works fine",
		"and at the end of the day we go home",
		"so at the end of the day nobody cares",
	}
	sig := Signatures(texts, 5)
	if len(sig) == 0 || sig[0] != "at the end of the day" {
		t.Fatalf("want the merged phrase first, got %q", sig)
	}
	for _, s := range sig[1:] {
		if strings.Contains("at the end of the day", s) {
			t.Fatalf("fragment %q kept beside the merged phrase: %q", s, sig)
		}
	}
}

// Empty lists must serialise as [] so scripts can iterate them without a
// null check.
func TestJSONEmptyListsAreArrays(t *testing.T) {
	p := Build(corpus(t))
	b, err := json.Marshal(Score(p, "Fine.", Options{Target: 1}))
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"findings":null`, `"notes":null`} {
		if strings.Contains(string(b), field) {
			t.Errorf("JSON contains %s", field)
		}
	}
}

func TestCalibrationGroupsExcerpts(t *testing.T) {
	docs := []Doc{
		{Name: "thesis--a.txt", Genre: "report", Text: inVoice},
		{Name: "thesis--b.txt", Genre: "report", Text: inVoice},
		{Name: "thesis--c.txt", Genre: "report", Text: inVoice},
		{Name: "thesis--d.txt", Genre: "report", Text: inVoice},
	}
	if Calibrate(Build(docs), docs) != nil {
		t.Fatal("chapters of one source must not count as four independent samples")
	}
}

func TestOriginalityBlocksVerbatimCopyAndBorrowedSlips(t *testing.T) {
	docs := []Doc{
		{
			Name:  "essay_one.txt",
			Genre: "essay",
			Text:  "I propably think the old blue bicycle in our garage needs a brand new rear wheel soon. At the end of the day we always fix things ourselves.",
		},
		{
			Name:  "essay_two.txt",
			Genre: "essay",
			Text:  "My neighbours planted tomatoes along the wooden fence last summer and shared baskets with everyone. At the end of the day we always fix things ourselves.",
		},
	}
	p := Build(docs)
	// Round-trip profile through JSON to verify HashSet serialization.
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Profile
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}

	// Verbatim 8-word copy from single sample must block.
	copied := Score(&loaded, "Today I checked and the old blue bicycle in our garage needs a brand new rear wheel soon.", Options{Genre: "essay", Target: 1})
	if copied.Pass || copied.Originality == nil || len(copied.Originality.Copied) == 0 {
		t.Fatalf("verbatim copy should block: pass=%v orig=%+v", copied.Pass, copied.Originality)
	}

	// Span repeated in two independent sources is a writer habit and must not count as copied.
	habit := Score(&loaded, "At the end of the day we always fix things ourselves when the rain stops.", Options{Genre: "essay", Target: 1})
	if habit.Originality != nil && len(habit.Originality.Copied) > 0 {
		t.Fatalf("habitual phrase across 2 sources flagged as copied: %+v", habit.Originality)
	}

	// Reusing single-source typo "propably" must block.
	slip := Score(&loaded, "We will propably walk down to the bakery before noon.", Options{Genre: "essay", Target: 1})
	if slip.Pass || slip.Originality == nil || !slices.Contains(slip.Originality.BorrowedSlips, "propably") {
		t.Fatalf("borrowed one-off slip should block: pass=%v orig=%+v", slip.Pass, slip.Originality)
	}
}

func TestOriginalityYouCheckRespectsGenre(t *testing.T) {
	essayText := strings.Repeat("I walked through the quiet library and read old notebooks about railway stations and bridges. ", 12)
	docs := []Doc{
		{Name: "essay_1.txt", Genre: "essay", Text: essayText},
		{Name: "essay_2.txt", Genre: "essay", Text: essayText},
	}
	p := Build(docs)
	draftWithYou := strings.Repeat("You should check your ticket before you board your train so you avoid delays on your trip. ", 6)
	// Same genre (essay, where writer uses 0 "you") should flag impersonal "you".
	essayRes := Score(p, draftWithYou, Options{Genre: "essay", Target: 1})
	if essayRes.Originality == nil || !essayRes.Originality.YouOver {
		t.Fatalf("expected impersonal you to be flagged in essay: %+v", essayRes.Originality)
	}
	// Unseen genre (email) has no samples, so "you" must not be flagged.
	emailRes := Score(p, draftWithYou, Options{Genre: "email", Target: 1})
	if emailRes.Originality != nil && emailRes.Originality.YouOver {
		t.Fatalf("unseen genre should not flag impersonal you: %+v", emailRes.Originality)
	}
}

func TestCleanModeSkipsSpellingDeviationFeature(t *testing.T) {
	slippy := "I propably went becuase people recieve seperate letters definately every single week and poeple talk about it."
	p := Build([]Doc{
		{Name: "a.txt", Genre: "essay", Text: slippy},
		{Name: "b.txt", Genre: "essay", Text: slippy},
	})
	cleanDraft := "I probably went because people receive separate letters definitely every single week and people talk about it."
	rawRes := Score(p, cleanDraft, Options{Genre: "essay", Target: 1})
	cleanRes := Score(p, cleanDraft, Options{Genre: "essay", Target: 1, Clean: true})
	if _, ok := rawRes.Features["spelling_deviation_rate"]; !ok {
		t.Fatal("expected spelling_deviation_rate to be scored in raw mode")
	}
	if _, ok := cleanRes.Features["spelling_deviation_rate"]; ok {
		t.Fatal("expected spelling_deviation_rate to be skipped in clean mode")
	}
}

func TestUnseenGenreDropsGenreBoundFeatures(t *testing.T) {
	p := Build(corpus(t))
	r := Score(p, inVoice, Options{Genre: "social", Target: 1})
	if !r.UnseenGenre {
		t.Fatal("expected UnseenGenre=true for genre with no samples")
	}
	for _, dropped := range []string{"mean_sentence_len", "first_person_rate", "discourse_marker_rate", "signature_rate"} {
		if _, ok := r.Features[dropped]; ok {
			t.Errorf("genre-bound feature %q should be skipped for unseen genre", dropped)
		}
	}
	if _, ok := r.Features["mean_word_len"]; !ok {
		t.Error("person-level feature mean_word_len should still be scored for unseen genre")
	}
}

func TestPersonalRequestSkipsFirstPersonRate(t *testing.T) {
	p := Build(corpus(t))
	if !IsPersonalRequest("Write an essay on how I study for exams") {
		t.Fatal("expected personal request to be detected")
	}
	if IsPersonalRequest("Write an essay on reducing urban car traffic") {
		t.Fatal("impersonal request misclassified as personal")
	}
	r := Score(p, inVoice, Options{Genre: "report", Request: "Update on my work this week", Target: 1})
	if _, ok := r.Features["first_person_rate"]; ok {
		t.Fatal("first_person_rate should be skipped for personal requests")
	}
}

func TestCrossGenreOpenersSkipsHeadingsAndLists(t *testing.T) {
	docs := []Doc{
		{Name: "essay_1.txt", Genre: "essay", Text: "# Essay Title\n\n- bullet item\n\nThese days many people commute by train."},
		{Name: "essay_2.txt", Genre: "essay", Text: "## Another Heading\n\nThese days remote work is far more common."},
		{Name: "email_1.txt", Genre: "email", Text: "Hi team, please review the slides before Friday."},
	}
	warnings := CrossGenreOpeners(docs, "email")
	if len(warnings) != 1 || warnings[0].Opening != "these days" || warnings[0].Genre != "essay" {
		t.Fatalf("unexpected opener warnings: %+v", warnings)
	}
}

func TestGenreSignaturesFilteredPerGenre(t *testing.T) {
	docs := []Doc{
		{Name: "essay_1.txt", Genre: "essay", Text: "In conclusion modern trains save energy. Honestly speaking fast routes matter."},
		{Name: "essay_2.txt", Genre: "essay", Text: "In conclusion green buses help towns. Honestly speaking tickets should stay cheap."},
		{Name: "email_1.txt", Genre: "email", Text: "Honestly speaking the printer jammed again before lunch."},
		{Name: "email_2.txt", Genre: "email", Text: "Honestly speaking toner needs replacing today."},
	}
	p := Build(docs)
	if !slices.Contains(p.CrossGenreSignatures, "honestly speaking") {
		t.Fatalf("expected 'honestly speaking' in cross-genre signatures, got %q", p.CrossGenreSignatures)
	}
	if slices.Contains(p.Genres["email"].Signatures, "in conclusion") {
		t.Fatalf("essay-only signature leaked into email genre: %q", p.Genres["email"].Signatures)
	}
}

func TestScoreFormattingBudgetAndBlockers(t *testing.T) {
	p := Build(corpus(t))
	// Invented link must block.
	withLink := inVoice + "\n\nSee [details](https://madeup.invalid/printer) for more."
	rLink := Score(p, withLink, Options{Genre: "email", Target: 1})
	if rLink.Pass || rLink.Format == nil || !rLink.Format.HasStrayLinks() {
		t.Fatalf("invented link should block: pass=%v format=%+v", rLink.Pass, rLink.Format)
	}
	// Link given in --source is allowed.
	rAllowed := Score(p, withLink, Options{Genre: "email", Source: "Printer broken. Tomek tried reset. Reference https://madeup.invalid/printer", Target: 1})
	if rAllowed.Format != nil && rAllowed.Format.HasStrayLinks() {
		t.Fatalf("source-provided link should not be flagged as stray: %+v", rAllowed.Format)
	}
	// Missing requested table must block.
	rMissing := Score(p, inVoice, Options{Genre: "email", Request: "Write an email with a table of printers", Target: 1})
	if rMissing.Pass || rMissing.Format == nil || !slices.Contains(rMissing.Format.Missing, "table") {
		t.Fatalf("missing requested table should block: pass=%v format=%+v", rMissing.Pass, rMissing.Format)
	}
	// Plain mode blocks Markdown formatting.
	rPlain := Score(p, "# Printer Update\n\n"+inVoice, Options{Genre: "report", Plain: true, Target: 1})
	if rPlain.Pass || rPlain.FormatPenalty == 0 {
		t.Fatalf("plain mode should reject headings: pass=%v penalty=%.1f", rPlain.Pass, rPlain.FormatPenalty)
	}
}

func TestPerWordAIVocabBaselineInProfile(t *testing.T) {
	docs := []Doc{
		{Name: "a.txt", Genre: "essay", Text: "Good testing is crucial for shipping software reliably every week without regressions."},
		{Name: "b.txt", Genre: "essay", Text: "Clear notes are crucial when handoffs happen across time zones and teams."},
	}
	p := Build(docs)
	if _, ok := p.Tells["ai_vocabulary"].Words["crucial"]; !ok {
		t.Fatalf("expected 'crucial' in per-word ai_vocabulary baseline: %+v", p.Tells["ai_vocabulary"])
	}
	// Draft using "crucial" should not trigger an ai_vocabulary penalty.
	ok := Score(p, "Good logging is crucial for debugging production incidents quickly.", Options{Genre: "essay", Target: 1})
	for _, f := range ok.Tells.Findings {
		if f.Rule == "ai_vocabulary" && f.Penalty > 0 {
			t.Fatalf("writer's own word 'crucial' penalized: %+v", f)
		}
	}
	// Draft using "delve" and "tapestry" must still be penalized.
	bad := Score(p, "We should delve into this vibrant tapestry of logs.", Options{Genre: "essay", Target: 1})
	penalized := false
	for _, f := range bad.Tells.Findings {
		if f.Rule == "ai_vocabulary" && f.Penalty > 0 {
			penalized = true
		}
	}
	if !penalized {
		t.Fatalf("unused AI words should still be penalized: %+v", bad.Tells)
	}
}

func TestVoiceNotesIncludeLookAtSentencePointers(t *testing.T) {
	p := Build(corpus(t))
	nounHeavy := "The implementation of optimization documentation and standardization instrumentation caused fragmentation, frustration, and complication across organization administration."
	r := Score(p, nounHeavy, Options{Genre: "email", Target: 1})
	foundPointer := false
	for _, n := range r.Notes {
		if n.Kind == "voice" && len(n.LookAt) > 0 {
			foundPointer = true
			break
		}
	}
	if !foundPointer {
		t.Fatalf("expected voice notes to include LookAt sentence pointers, got %+v", r.Notes)
	}
	if fs, ok := r.Features["nominalization_rate"]; !ok || fs.Score >= 0.9 {
		t.Fatalf("expected nominalization_rate to penalize noun-heavy text, got %+v", fs)
	}
}

func TestEvalComputesAUCAndGamingResistance(t *testing.T) {
	docs := corpus(t)
	rep, err := Eval(docs, nil, EvalOptions{ByGenre: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.AUCVsImpostors < 0.85 {
		t.Fatalf("expected strong AUC vs impostors, got %.3f", rep.AUCVsImpostors)
	}
	if rep.AUCVsStuffed < 0.85 {
		t.Fatalf("expected strong AUC vs stuffed gaming copies, got %.3f", rep.AUCVsStuffed)
	}
	if rep.AUCVsImpostorsCI95[0] > rep.AUCVsImpostorsCI95[1] {
		t.Fatalf("invalid bootstrap CI: %v", rep.AUCVsImpostorsCI95)
	}
	if rep.CrossGenre == nil || rep.CrossGenre.Genuine.N == 0 {
		t.Fatalf("expected cross-genre eval results: %+v", rep.CrossGenre)
	}
}
