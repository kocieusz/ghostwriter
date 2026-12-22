package ingest

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadDocx(t *testing.T) {
	path := filepath.Join(t.TempDir(), "essay.docx")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.Write([]byte(`<?xml version="1.0"?><w:document xmlns:w="x"><w:body>` +
		`<w:p><w:r><w:t>First para,</w:t></w:r><w:r><w:t xml:space="preserve"> i wrote it.</w:t></w:r></w:p>` +
		`<w:p><w:r><w:t>Second one.</w:t></w:r></w:p></w:body></w:document>`))
	if err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	text, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if text != "First para, i wrote it.\n\nSecond one." {
		t.Fatalf("got %q", text)
	}
}

func TestReadEMLDropsHeadersAndQuotes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.eml")
	body := "From: me\r\nSubject: hi\r\n\r\nSure, friday works!\r\n\r\nOn Mon, 1 Jan 2024 at 10:00, Bob <b@x> wrote:\r\n> can you do friday?\r\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	text, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if text != "Sure, friday works!" {
		t.Fatalf("got %q", text)
	}
}

func TestGenre(t *testing.T) {
	for in, want := range map[string]string{
		"email_to_landlord.txt": "email", "Uni_Essay_2024.docx": "essay", "blog-post.md": "article",
		"random.txt": "other", "thread.eml": "email",
	} {
		if got := Genre(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestClean(t *testing.T) {
	if got := Clean("a  \r\nb\n\n\n\nc  "); got != "a\nb\n\nc" || strings.Contains(got, "\r") {
		t.Fatalf("got %q", got)
	}
}

func TestReadDocxRichFormatting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.docx")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	addFile := func(name, content string) {
		t.Helper()
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	addFile("word/numbering.xml", `<?xml version="1.0"?><w:numbering xmlns:w="x">`+
		`<w:abstractNum w:abstractNumId="1"><w:lvl w:ilvl="0"><w:numFmt w:val="bullet"/></w:lvl><w:lvl w:ilvl="1"><w:numFmt w:val="decimal"/></w:lvl></w:abstractNum>`+
		`<w:num w:numId="1"><w:abstractNumId w:val="1"/></w:num></w:numbering>`)
	addFile("word/_rels/document.xml.rels", `<?xml version="1.0"?><Relationships xmlns="x">`+
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="https://example.com/board"/></Relationships>`)
	addFile("word/document.xml", `<?xml version="1.0"?><w:document xmlns:w="x" xmlns:r="y"><w:body>`+
		`<w:p><w:pPr><w:pStyle w:val="Title"/></w:pPr><w:r><w:t>Sprint Report</w:t></w:r></w:p>`+
		`<w:p><w:pPr><w:pStyle w:val="Heading2"/></w:pPr><w:r><w:t>Overview</w:t></w:r></w:p>`+
		`<w:p><w:r><w:t>We closed </w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>seven</w:t></w:r><w:r><w:t> of ten </w:t></w:r><w:r><w:rPr><w:i/></w:rPr><w:t>planned</w:t></w:r><w:r><w:t> tasks on </w:t></w:r><w:hyperlink r:id="rId1"><w:r><w:t>the board</w:t></w:r></w:hyperlink><w:r><w:t>.</w:t></w:r></w:p>`+
		`<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>top item</w:t></w:r></w:p>`+
		`<w:p><w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>nested first</w:t></w:r></w:p>`+
		`<w:p><w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>nested second</w:t></w:r></w:p>`+
		`<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Task</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Status</w:t></w:r></w:p></w:tc></w:tr>`+
		`<w:tr><w:tc><w:p><w:r><w:t>API</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>done</w:t></w:r></w:p></w:tc></w:tr></w:tbl>`+
		`</w:body></w:document>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	got, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"# Sprint Report",
		"## Overview",
		"We closed **seven** of ten *planned* tasks on [the board](https://example.com/board).",
		"- top item",
		"    1. nested first",
		"    2. nested second",
		"| Task | Status |\n| --- | --- |\n| API | done |",
	}, "\n\n")
	if got != want {
		t.Fatalf("got:\n%s\n\nwant:\n%s", got, want)
	}
}

func TestReflowPDFParagraphs(t *testing.T) {
	in := strings.Join([]string{
		"Sprint Report",
		"We closed seven of the ten tasks we planned for the first sprint and",
		"carried three over to next week because the API changed mid-sprint.",
		"Next steps",
		"We will run shorter standups every morning and check API changes",
		"before starting implementation so nobody blocks.",
		"- daily standups",
		"- shorter sprints",
	}, "\n")
	got := Reflow(in)
	want := strings.Join([]string{
		"Sprint Report",
		"We closed seven of the ten tasks we planned for the first sprint and carried three over to next week because the API changed mid-sprint.",
		"Next steps",
		"We will run shorter standups every morning and check API changes before starting implementation so nobody blocks.",
		"- daily standups",
		"- shorter sprints",
	}, "\n\n")
	if got != want {
		t.Fatalf("got:\n%s\n\nwant:\n%s", got, want)
	}
}
