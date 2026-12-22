// Package ingest reads writing samples from disk verbatim. Nothing is
// corrected: the writer's typos, odd capitals and run-ons are the fingerprint.
package ingest

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/kocieusz/ghostwriter/internal/stylo"
)

// Extensions lists the file types Read understands.
var Extensions = []string{".txt", ".md", ".markdown", ".text", ".docx", ".pdf", ".eml"}

// Supported reports whether path has an extension Read understands.
func Supported(path string) bool {
	return slices.Contains(Extensions, strings.ToLower(filepath.Ext(path)))
}

// Read extracts the text of a sample. "-" reads stdin.
func Read(path string) (string, error) {
	if path == "-" {
		b, err := io.ReadAll(os.Stdin)
		return Clean(string(b)), err
	}
	var (
		text string
		err  error
	)
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".docx":
		text, err = readDocx(path)
	case ".pdf":
		text, err = readPDF(path)
	case ".eml":
		text, err = readEML(path)
	default:
		var b []byte
		b, err = os.ReadFile(path)
		text = string(b)
	}
	if err != nil {
		return "", err
	}
	text = Clean(text)
	if ext == ".pdf" {
		text = Reflow(text)
	}
	return text, nil
}

var (
	bigGap   = regexp.MustCompile(`\n{3,}`)
	paraGap  = regexp.MustCompile(`\n[ \t]*\n`)
	sentEnd  = regexp.MustCompile(`[.!?…]["')\]”’]*$`)
	headRe   = regexp.MustCompile(`(?i)^heading\s*(\d)$`)
)

// Clean normalises line endings and whitespace only.
func Clean(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.TrimSpace(bigGap.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// Reflow reconstructs real paragraphs (blank lines between them) from
// hard-wrapped text such as PDF extraction output, while keeping titles,
// list items, and Markdown tables intact.
func Reflow(text string) string {
	var out []string
	for _, block := range paraGap.Split(text, -1) {
		var lines []string
		for l := range strings.SplitSeq(block, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				lines = append(lines, l)
			}
		}
		if len(lines) < 2 {
			out = append(out, lines...)
			continue
		}
		allTable := true
		for _, l := range lines {
			if !strings.HasPrefix(l, "|") {
				allTable = false
				break
			}
		}
		if allTable {
			out = append(out, strings.Join(lines, "\n"))
			continue
		}
		widths := make([]int, len(lines))
		for i, l := range lines {
			widths[i] = len([]rune(l))
		}
		slices.Sort(widths)
		width := float64(widths[int(0.9*float64(len(widths)-1))])
		if width > 130 {
			out = append(out, lines...)
			continue
		}
		var para []string
		for i, line := range lines {
			nxt := ""
			if i+1 < len(lines) {
				nxt = lines[i+1]
			}
			if stylo.IsHeadingLine(line) || (stylo.IsListLine(line) && len(para) > 0) {
				if len(para) > 0 {
					out = append(out, strings.Join(para, " "))
					para = nil
				}
				if stylo.IsHeadingLine(line) {
					out = append(out, line)
					continue
				}
			}
			para = append(para, line)
			w := float64(len([]rune(line)))
			ends := w < 0.5*width ||
				(sentEnd.MatchString(line) && w < 0.85*width) ||
				nxt == "" ||
				stylo.IsHeadingLine(nxt) ||
				stylo.IsListLine(nxt)
			if ends {
				out = append(out, strings.Join(para, " "))
				para = nil
			}
		}
		if len(para) > 0 {
			out = append(out, strings.Join(para, " "))
		}
	}
	return strings.Join(out, "\n\n")
}

type numKey struct {
	numID string
	level int
}

// readDocx extracts text and formatting (headings, bulleted/numbered lists,
// bold, italics, links, and tables) as Markdown from a .docx archive.
func readDocx(path string) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = zr.Close() }()

	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	docFile, ok := files["word/document.xml"]
	if !ok {
		return "", errors.New("not a Word document (no word/document.xml)")
	}
	var fmts map[numKey]string
	if nf, ok := files["word/numbering.xml"]; ok {
		if rc, err := nf.Open(); err == nil {
			fmts = docxNumbering(rc)
			_ = rc.Close()
		}
	}
	var rels map[string]string
	if rf, ok := files["word/_rels/document.xml.rels"]; ok {
		if rc, err := rf.Open(); err == nil {
			rels = docxRels(rc)
			_ = rc.Close()
		}
	}
	rc, err := docFile.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	return docxText(rc, fmts, rels)
}

func attrVal(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

func docxNumbering(r io.Reader) map[numKey]string {
	dec := xml.NewDecoder(r)
	abstract := map[string]map[int]string{}
	out := map[numKey]string{}
	var curAbstract, curNum string
	curLvl := -1
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "abstractNum":
				curAbstract = attrVal(t.Attr, "abstractNumId")
				if abstract[curAbstract] == nil {
					abstract[curAbstract] = map[int]string{}
				}
			case "lvl":
				if curAbstract != "" {
					if lvl, err := strconv.Atoi(attrVal(t.Attr, "ilvl")); err == nil {
						curLvl = lvl
						if _, ok := abstract[curAbstract][curLvl]; !ok {
							abstract[curAbstract][curLvl] = "bullet"
						}
					}
				}
			case "numFmt":
				if curAbstract != "" && curLvl >= 0 {
					if v := attrVal(t.Attr, "val"); v != "" {
						abstract[curAbstract][curLvl] = v
					}
				}
			case "num":
				curNum = attrVal(t.Attr, "numId")
			case "abstractNumId":
				if curNum != "" {
					aid := attrVal(t.Attr, "val")
					for lvl, fmtName := range abstract[aid] {
						out[numKey{curNum, lvl}] = fmtName
					}
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "abstractNum":
				curAbstract = ""
				curLvl = -1
			case "lvl":
				curLvl = -1
			case "num":
				curNum = ""
			}
		}
	}
	return out
}

func docxRels(r io.Reader) map[string]string {
	dec := xml.NewDecoder(r)
	out := map[string]string{}
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if t, ok := tok.(xml.StartElement); ok && t.Name.Local == "Relationship" {
			if strings.Contains(strings.ToLower(attrVal(t.Attr, "Type")), "hyperlink") {
				id, target := attrVal(t.Attr, "Id"), attrVal(t.Attr, "Target")
				if id != "" && target != "" {
					out[id] = target
				}
			}
		}
	}
	return out
}

type docxRun struct {
	text   string
	bold   bool
	italic bool
	link   string
}

func docxText(r io.Reader, fmts map[numKey]string, rels map[string]string) (string, error) {
	dec := xml.NewDecoder(r)
	counters := map[numKey]int{}
	var blocks []string
	inBody := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "body":
				inBody = true
			case "p":
				if inBody {
					b, err := parseDocxParagraph(dec, fmts, rels, counters)
					if err != nil {
						return "", err
					}
					if b != "" {
						blocks = append(blocks, b)
					}
				}
			case "tbl":
				if inBody {
					b, err := parseDocxTable(dec)
					if err != nil {
						return "", err
					}
					if b != "" {
						blocks = append(blocks, b)
					}
				}
			}
		case xml.EndElement:
			if t.Name.Local == "body" {
				inBody = false
			}
		}
	}
	return strings.Join(blocks, "\n\n"), nil
}

func parseDocxParagraph(dec *xml.Decoder, fmts map[numKey]string, rels map[string]string, counters map[numKey]int) (string, error) {
	var (
		style, numID string
		ilvl         int
		runs         []docxRun
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "pPr":
				s, nid, lvl, err := parseDocxPPr(dec)
				if err != nil {
					return "", err
				}
				style, numID, ilvl = s, nid, lvl
			case "r":
				run, err := parseDocxRun(dec)
				if err != nil {
					return "", err
				}
				if run.text != "" {
					runs = append(runs, run)
				}
			case "hyperlink":
				url := rels[attrVal(t.Attr, "id")]
				hRuns, err := parseDocxHyperlink(dec, url)
				if err != nil {
					return "", err
				}
				runs = append(runs, hRuns...)
			}
		case xml.EndElement:
			if t.Name.Local == "p" {
				return renderDocxParagraph(style, numID, ilvl, runs, fmts, counters), nil
			}
		}
	}
}

func parseDocxPPr(dec *xml.Decoder) (style, numID string, ilvl int, err error) {
	inNumPr := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", "", 0, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "pStyle":
				style = attrVal(t.Attr, "val")
			case "numPr":
				inNumPr = true
			case "numId":
				if inNumPr {
					numID = attrVal(t.Attr, "val")
				}
			case "ilvl":
				if inNumPr {
					if v, convErr := strconv.Atoi(attrVal(t.Attr, "val")); convErr == nil {
						ilvl = v
					}
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "numPr":
				inNumPr = false
			case "pPr":
				return style, numID, ilvl, nil
			}
		}
	}
}

func parseDocxRun(dec *xml.Decoder) (docxRun, error) {
	var (
		run            docxRun
		inRPr, inText  bool
		buf            strings.Builder
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			return docxRun{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "rPr":
				inRPr = true
			case "b":
				if inRPr {
					v := strings.ToLower(attrVal(t.Attr, "val"))
					run.bold = v != "0" && v != "false"
				}
			case "i":
				if inRPr {
					v := strings.ToLower(attrVal(t.Attr, "val"))
					run.italic = v != "0" && v != "false"
				}
			case "t":
				inText = true
			case "tab":
				buf.WriteByte('\t')
			case "br", "cr":
				buf.WriteByte('\n')
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "rPr":
				inRPr = false
			case "t":
				inText = false
			case "r":
				run.text = buf.String()
				return run, nil
			}
		case xml.CharData:
			if inText {
				buf.Write(t)
			}
		}
	}
}

func parseDocxHyperlink(dec *xml.Decoder, url string) ([]docxRun, error) {
	var buf strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "r" {
				run, err := parseDocxRun(dec)
				if err != nil {
					return nil, err
				}
				buf.WriteString(run.text)
			}
		case xml.EndElement:
			if t.Name.Local == "hyperlink" {
				text := buf.String()
				if text == "" {
					return nil, nil
				}
				return []docxRun{{text: text, link: url}}, nil
			}
		}
	}
}

func renderDocxParagraph(style, numID string, ilvl int, runs []docxRun, fmts map[numKey]string, counters map[numKey]int) string {
	md := strings.TrimSpace(formatDocxRuns(runs))
	if md == "" {
		return ""
	}
	lowStyle := strings.ToLower(strings.TrimSpace(style))
	if lowStyle == "title" || lowStyle == "subtitle" || headRe.MatchString(lowStyle) {
		level := 1
		if lowStyle == "subtitle" {
			level = 2
		} else if m := headRe.FindStringSubmatch(lowStyle); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				level = min(6, max(1, n))
			}
		}
		var plain strings.Builder
		for _, r := range runs {
			plain.WriteString(r.text)
		}
		return strings.Repeat("#", level) + " " + strings.TrimSpace(plain.String())
	}

	var listID, listFmt string
	listLvl := 0
	if numID != "" && numID != "0" {
		listID, listLvl = numID, ilvl
		listFmt = fmts[numKey{numID, ilvl}]
		if listFmt == "" {
			listFmt = "bullet"
		}
	} else if strings.Contains(lowStyle, "list bullet") || strings.Contains(lowStyle, "list number") {
		listID, listLvl = style, 0
		if strings.Contains(lowStyle, "number") {
			listFmt = "decimal"
		} else {
			listFmt = "bullet"
		}
	} else {
		return md
	}

	key := numKey{listID, listLvl}
	counters[key]++
	for k := range counters {
		if k.numID == listID && k.level > listLvl {
			delete(counters, k)
		}
	}
	marker := "-"
	if listFmt != "bullet" && listFmt != "none" {
		marker = fmt.Sprintf("%d.", counters[key])
	}
	return strings.Repeat("    ", min(listLvl, 2)) + marker + " " + md
}

func formatDocxRuns(runs []docxRun) string {
	var merged []docxRun
	for _, r := range runs {
		if r.link != "" {
			text := r.text
			if strings.TrimSpace(text) != "" {
				text = fmt.Sprintf("[%s](%s)", text, r.link)
			}
			merged = append(merged, docxRun{text: text})
			continue
		}
		if len(merged) > 0 && merged[len(merged)-1].link == "" &&
			merged[len(merged)-1].bold == r.bold && merged[len(merged)-1].italic == r.italic {
			merged[len(merged)-1].text += r.text
		} else {
			merged = append(merged, r)
		}
	}
	var out strings.Builder
	for _, r := range merged {
		if !r.bold && !r.italic {
			out.WriteString(r.text)
			continue
		}
		core := strings.TrimSpace(r.text)
		if core == "" {
			out.WriteString(r.text)
			continue
		}
		trimmedLeft := strings.TrimLeft(r.text, " \t\n")
		lead := r.text[:len(r.text)-len(trimmedLeft)]
		trimmedRight := strings.TrimRight(r.text, " \t\n")
		tail := r.text[len(trimmedRight):]
		openMark, closeMark := "", ""
		if r.bold {
			openMark += "**"
			closeMark = "**" + closeMark
		}
		if r.italic {
			openMark += "*"
			closeMark = "*" + closeMark
		}
		out.WriteString(lead)
		out.WriteString(openMark)
		out.WriteString(core)
		out.WriteString(closeMark)
		out.WriteString(tail)
	}
	return out.String()
}

func parseDocxTable(dec *xml.Decoder) (string, error) {
	var (
		rows   [][]string
		row    []string
		cell   strings.Builder
		inRow  bool
		inCell bool
		inText bool
		depth  = 1
	)
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				depth++
			case "tr":
				if depth == 1 {
					inRow = true
					row = nil
				}
			case "tc":
				if depth == 1 && inRow {
					inCell = true
					cell.Reset()
				}
			case "p":
				if inCell && cell.Len() > 0 {
					cell.WriteByte(' ')
				}
			case "t":
				if inCell {
					inText = true
				}
			case "tab", "br", "cr":
				if inCell {
					cell.WriteByte(' ')
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "tbl":
				depth--
			case "t":
				inText = false
			case "tc":
				if depth == 1 && inCell {
					txt := strings.ReplaceAll(strings.Join(strings.Fields(cell.String()), " "), "|", "/")
					row = append(row, txt)
					inCell = false
				}
			case "tr":
				if depth == 1 && inRow {
					if len(row) > 0 {
						rows = append(rows, row)
					}
					inRow = false
				}
			}
		case xml.CharData:
			if inText {
				cell.Write(t)
			}
		}
	}
	if len(rows) == 0 {
		return "" , nil
	}
	lines := make([]string, 0, len(rows)+1)
	for _, r := range rows {
		lines = append(lines, "| "+strings.Join(r, " | ")+" |")
	}
	sep := make([]string, len(rows[0]))
	for i := range sep {
		sep[i] = "---"
	}
	lines = slices.Insert(lines, 1, "| "+strings.Join(sep, " | ")+" |")
	return strings.Join(lines, "\n"), nil
}

// readPDF shells out to poppler's pdftotext, the one dependency ghostwriter
// does not bundle; PDF text extraction is too large a job to do well inline.
func readPDF(path string) (string, error) {
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", errors.New("PDF samples need pdftotext (brew install poppler / apt install poppler-utils), or save the file as .txt")
	}
	var out, stderr bytes.Buffer
	cmd := exec.Command(bin, "-enc", "UTF-8", path, "-")
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("pdftotext: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out.String(), nil
}

// readEML keeps the body of a plain-text email and drops its headers and any
// quoted reply, which are not the writer's words.
func readEML(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	if _, body, ok := strings.Cut(s, "\n\n"); ok {
		s = body
	}
	return StripQuotedReply(s), nil
}

var replyHeader = regexp.MustCompile(`(?m)^On .{5,200} wrote:\s*$|^-----Original Message-----|^From: .+\nSent: `)

// StripQuotedReply cuts an email at the start of the quoted thread and drops
// "> " quoted lines.
func StripQuotedReply(s string) string {
	if loc := replyHeader.FindStringIndex(s); loc != nil {
		s = s[:loc[0]]
	}
	var keep []string
	for l := range strings.SplitSeq(s, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), ">") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

var genreKeywords = []struct{ kw, genre string }{
	{"email", "email"}, {"mail", "email"}, {"letter", "email"}, {"message", "email"},
	{"essay", "essay"}, {"report", "report"}, {"memo", "report"},
	{"article", "article"}, {"blog", "article"}, {"post", "article"}, {"newsletter", "article"},
	{"answer", "answer"}, {"reply", "answer"}, {"comment", "answer"}, {"review", "answer"},
	{"slack", "chat"}, {"chat", "chat"}, {"tweet", "social"}, {"linkedin", "social"},
}

// Genre infers a genre from a filename keyword, or "other".
func Genre(path string) string {
	if strings.ToLower(filepath.Ext(path)) == ".eml" {
		return "email"
	}
	low := strings.ToLower(filepath.Base(path))
	for _, g := range genreKeywords {
		if strings.Contains(low, g.kw) {
			return g.genre
		}
	}
	return "other"
}
