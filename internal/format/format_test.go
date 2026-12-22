package format

import (
	"slices"
	"strings"
	"testing"
)

func TestFeaturesCountsElementsAndIgnoresCode(t *testing.T) {
	md := `# Quarterly Update

## Highlights

We shipped **two releases** and fixed *three bugs* with [docs](https://example.com/docs).

- First bullet item
- Second bullet item

| Metric | Value |
| --- | --- |
| Latency | 12ms |

` + "```python\n# not a heading\nx = a * b * c\n**not bold**\n```"

	u := Features(md)
	if u.Title != 1 || u.Headings != 1 || u.Lists != 1 || u.Bold != 1 || u.Italics != 1 || u.Table != 1 || u.Links != 1 {
		t.Fatalf("unexpected usage: %+v", u)
	}
	if !slices.Equal(u.URLs, []string{"https://example.com/docs"}) {
		t.Fatalf("unexpected urls: %q", u.URLs)
	}
}

func TestFeaturesPlainHeadingsSpareGreetingsAndSignoffs(t *testing.T) {
	email := "Hi Kasia\n\nI checked the printer this morning and it is still jamming on every second page so we should replace it.\n\nBest\n\nJakub"
	u := Features(email)
	if u.Title != 0 || u.Headings != 0 {
		t.Fatalf("greetings and sign-offs must not count as title/headings: %+v", u)
	}

	report := "Sprint Notes\n\nWe finished the migration and rolled out the new queue workers across every region without downtime."
	ur := Features(report)
	if ur.Title != 1 || ur.Headings != 0 {
		t.Fatalf("expected plain title over prose, got %+v", ur)
	}
}

func TestAskedEnglishAndPolish(t *testing.T) {
	cases := []struct {
		req  string
		want []string
	}{
		{"Write a summary with a comparison table and bullet points", []string{"table", "lists"}},
		{"Napisz raport w punktach z nagłówkami i tabelką", []string{"lists", "headings", "table"}},
		{"Write an email in plain text with a table", []string{"plain"}},
		{"Napisz to bez formatowania jako zwykły tekst", []string{"plain"}},
		{"Write a formatted memo", []string{"title", "headings", "lists", "bold"}},
	}
	for _, tc := range cases {
		got := Asked(tc.req)
		for _, w := range tc.want {
			if !got[w] {
				t.Errorf("Asked(%q) missing %q (got %v)", tc.req, w, got)
			}
		}
	}
}

func TestCheckFlagsExcessMissingAndStrayLinks(t *testing.T) {
	base := []SampleStats{
		{Genre: "email", Rich: true, Usage: Usage{Words: 200}},
		{Genre: "email", Rich: true, Usage: Usage{Words: 180}},
	}
	a := BuildAllowance(base, "email", "Write an email referencing https://docs.example.com/guide", "", false)
	draft := "# Big Title\n\n## Section\n\nCheck **this** and **that** at [guide](https://docs.example.com/guide) and [invented](https://madeup.invalid/x)."
	r := Check(draft, a)
	if !r.HasStrayLinks() {
		t.Fatalf("expected invented link to be flagged: %+v", r)
	}
	if r.Excess == 0 || r.Penalty() == 0 {
		t.Fatalf("expected excess formatting penalty: %+v", r)
	}
	// Request asking for a table when draft has none must flag missing.
	aTable := BuildAllowance(base, "email", "Reply with a simple table of dates", "", false)
	rMissing := Check("Here are the dates we discussed yesterday in plain prose.", aTable)
	if !slices.Contains(rMissing.Missing, "table") {
		t.Fatalf("expected missing table: %+v", rMissing)
	}
}

func TestTidyDocsAndPlain(t *testing.T) {
	raw := "Subject: Weekly update\n\n# **Weekly Notes**\n\n> Here’s the summary — it’s “clean”… 🚀\n\n- [x] first item\n    - nested item\n\n| A | B |\n| 1 | 2 |"
	docs := Tidy(raw, "docs")
	if strings.Contains(docs, "Subject:") || strings.Contains(docs, "—") || strings.Contains(docs, "🚀") {
		t.Fatalf("docs tidy left non-keyboard or subject artifacts:\n%s", docs)
	}
	if !strings.Contains(docs, "# Weekly Notes") || !strings.Contains(docs, "| --- | --- |") || !strings.Contains(docs, "    - nested item") {
		t.Fatalf("docs tidy dropped expected Google Docs markdown:\n%s", docs)
	}

	plain := Tidy(raw, "plain")
	if strings.Contains(plain, "#") || strings.Contains(plain, "|") || strings.Contains(plain, "- first") {
		t.Fatalf("plain tidy left markdown structure:\n%s", plain)
	}
	if !strings.Contains(plain, "First item.") || !strings.Contains(plain, "1, 2.") {
		t.Fatalf("plain tidy did not convert list/table to sentences:\n%s", plain)
	}
}
