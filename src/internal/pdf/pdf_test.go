package pdf

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AcaiHi/using-endnote/internal/ris"
)

func makeFakePDF(body string) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.7\n1 0 obj << /Type /Pages /Count 2 >> endobj\n")
	buf.WriteString("2 0 obj << /Type /Page >> endobj\n3 0 obj << /Type /Page >> endobj\n")
	buf.WriteString(body)
	buf.WriteString("\n")
	for buf.Len() < 2048 {
		buf.WriteString("0123456789abcdef")
	}
	return buf.Bytes()
}

func TestResolvePDFRoot(t *testing.T) {
	tmp := t.TempDir()
	enl := filepath.Join(tmp, "batch.enl")
	wantENLRoot := filepath.Join(tmp, "batch.Data", "PDF")
	if got := ResolvePDFRoot(enl); got != wantENLRoot {
		t.Errorf("ResolvePDFRoot(.enl) = %q, want %q", got, wantENLRoot)
	}

	dataDir := filepath.Join(tmp, "batch.Data")
	pdfSub := filepath.Join(dataDir, "PDF")
	_ = os.MkdirAll(pdfSub, 0o755)
	if got := ResolvePDFRoot(dataDir); got != pdfSub {
		t.Errorf("ResolvePDFRoot(.Data) = %q, want %q", got, pdfSub)
	}
	if got := ResolvePDFRoot(pdfSub); got != pdfSub {
		t.Errorf("ResolvePDFRoot(PDF) = %q, want %q", got, pdfSub)
	}
}

func TestIsValidPDFAndInspectFile(t *testing.T) {
	tmp := t.TempDir()

	good := filepath.Join(tmp, "springer_paper.pdf")
	_ = os.WriteFile(good, makeFakePDF("Published by Springer Nature 10.1007/s10951-024-00001"), 0o644)
	info := InspectFile(good)
	if !info.ValidPDF || info.Pages != 2 || info.Publisher != "springer" {
		t.Fatalf("unexpected valid PDF inspection: %+v", info)
	}

	htmlFake := filepath.Join(tmp, "cloudflare_block.pdf")
	_ = os.WriteFile(htmlFake, []byte("<!DOCTYPE html><html><body>Just a moment...</body></html>"+strings.Repeat(" ", 2048)), 0o644)
	badHTML := InspectFile(htmlFake)
	if badHTML.ValidPDF || !strings.Contains(badHTML.Reason, "HTML") {
		t.Fatalf("expected HTML rejection, got %+v", badHTML)
	}

	tiny := filepath.Join(tmp, "tiny.pdf")
	_ = os.WriteFile(tiny, []byte("%PDF-1.7 tiny"), 0o644)
	badTiny := InspectFile(tiny)
	if badTiny.ValidPDF || !strings.Contains(badTiny.Reason, "too small") {
		t.Fatalf("expected too-small rejection, got %+v", badTiny)
	}

	plain := filepath.Join(tmp, "plain.pdf")
	_ = os.WriteFile(plain, bytes.Repeat([]byte("A"), 2048), 0o644)
	badPlain := InspectFile(plain)
	if badPlain.ValidPDF || !strings.Contains(badPlain.Reason, "magic header") {
		t.Fatalf("expected magic header rejection, got %+v", badPlain)
	}

	if ok, _, _ := IsValidPDF(tmp); ok {
		t.Fatalf("expected directory path to be invalid PDF")
	}
	if ok, _, _ := IsValidPDF(filepath.Join(tmp, "nope.pdf")); ok {
		t.Fatalf("expected missing file to be invalid PDF")
	}
}

func TestScanDirectoryAndBuildDiffReport(t *testing.T) {
	tmp := t.TempDir()
	enl := filepath.Join(tmp, "study.enl")
	pdfDir1 := filepath.Join(tmp, "study.Data", "PDF", "1000000001")
	pdfDir2 := filepath.Join(tmp, "study.Data", "PDF", "1000000002")
	_ = os.MkdirAll(pdfDir1, 0o755)
	_ = os.MkdirAll(pdfDir2, 0o755)

	// PDF 1: matches by DOI inside PDF content
	_ = os.WriteFile(
		filepath.Join(pdfDir1, "s10951.pdf"),
		makeFakePDF("SpringerLink DOI: 10.1007/s10951-024-00801-2"),
		0o644,
	)
	// PDF 2: matches by title tokens in filename
	_ = os.WriteFile(
		filepath.Join(pdfDir2, "Adaptive_Column_Generation_Scheduling_Framework.pdf"),
		makeFakePDF("IEEE Transactions on Automation"),
		0o644,
	)
	// PDF 3: matches by author + year in filename
	_ = os.WriteFile(
		filepath.Join(pdfDir2, "Tanaka-2023-Notes.pdf"),
		makeFakePDF("Workshop proceedings"),
		0o644,
	)
	// PDF 4: extra unmatched valid PDF
	_ = os.WriteFile(
		filepath.Join(pdfDir2, "Unrelated_Appendix.pdf"),
		makeFakePDF("Appendix material"),
		0o644,
	)
	// PDF 5: invalid HTML masquerading as PDF (must be ignored by diff)
	_ = os.WriteFile(
		filepath.Join(pdfDir2, "Elsevier_Blocked.pdf"),
		[]byte("<html>10.1016/j.ejor.2024.00001</html>"+strings.Repeat(" ", 2048)),
		0o644,
	)

	summary, err := ScanDirectory(enl)
	if err != nil {
		t.Fatalf("ScanDirectory failed: %v", err)
	}
	if summary.TotalFiles != 5 || summary.ValidCount != 4 || summary.InvalidCount != 1 {
		t.Fatalf("unexpected scan summary: %+v", summary)
	}

	records := []ris.Record{
		{Title: "Paper One", Authors: []string{"Chen, Wei"}, Year: "2024", DOI: "10.1007/s10951-024-00801-2", Publisher: "Springer"},
		{Title: "Adaptive Column Generation Scheduling Framework", Authors: []string{"Lin, Ming"}, Year: "2024", DOI: "10.1109/TASE.2024.0001", Publisher: "IEEE"},
		{Title: "Short Note", Authors: []string{"Tanaka, Kenji"}, Year: "2023", DOI: "10.1145/1234.5678", Publisher: "ACM"},
		{Title: "Elsevier ScienceDirect Study", Authors: []string{"Smith, Alice"}, Year: "2024", DOI: "10.1016/j.ejor.2024.00001", Publisher: "Elsevier"},
		{Title: "Local Technical Report Without DOI", Authors: []string{"Wang, Lei"}, Year: "2022", DOI: "", Publisher: "NoDOI"},
	}

	report := BuildDiffReport(records, summary)
	if report.TotalRecords != 5 || report.MatchedCount != 3 || report.MissingCount != 2 {
		t.Fatalf("unexpected diff counts: %+v", report)
	}
	if report.HitRatePercent != 60.0 {
		t.Errorf("expected hit rate 60.0%%, got %.1f%%", report.HitRatePercent)
	}
	if len(report.UnmatchedPDFs) != 1 || !strings.HasSuffix(report.UnmatchedPDFs[0], "Unrelated_Appendix.pdf") {
		t.Errorf("unexpected unmatched PDFs: %v", report.UnmatchedPDFs)
	}
	methods := map[string]bool{}
	for _, m := range report.Matched {
		methods[m.MatchMethod] = true
	}
	if !methods["doi"] || !methods["title"] || !methods["author_year"] {
		t.Errorf("expected doi, title, and author_year match methods, got %v", methods)
	}
	if report.Missing[0].DOIURL != "https://doi.org/10.1016/j.ejor.2024.00001" {
		t.Errorf("unexpected Elsevier missing DOIURL: %+v", report.Missing[0])
	}
	if !strings.Contains(report.Missing[0].Reason, "ScienceDirect") {
		t.Errorf("expected Elsevier-specific reason, got %q", report.Missing[0].Reason)
	}
	if !strings.Contains(report.Missing[1].Reason, "No DOI") {
		t.Errorf("expected No DOI reason, got %q", report.Missing[1].Reason)
	}

	if _, err := ScanDirectory(filepath.Join(tmp, "nonexistent")); err == nil {
		t.Fatalf("expected error for missing PDF directory")
	}
}

func BenchmarkScanDirectory(b *testing.B) {
	tmp := b.TempDir()
	for i := 0; i < 50; i++ {
		p := filepath.Join(tmp, fmt.Sprintf("paper_%03d.pdf", i))
		_ = os.WriteFile(p, makeFakePDF(fmt.Sprintf("Springer 10.1007/s10951-%05d", i)), 0o644)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s, err := ScanDirectory(tmp)
		if err != nil || s.ValidCount != 50 {
			b.Fatalf("unexpected scan result: err=%v valid=%d", err, s.ValidCount)
		}
	}
}

func BenchmarkBuildDiffReport(b *testing.B) {
	tmp := b.TempDir()
	records := make([]ris.Record, 0, 50)
	for i := 0; i < 50; i++ {
		doi := fmt.Sprintf("10.1007/s10951-%05d", i)
		pub := "Springer"
		if i%2 == 0 {
			doi = fmt.Sprintf("10.1016/j.ejor.%05d", i)
			pub = "Elsevier"
		} else {
			p := filepath.Join(tmp, fmt.Sprintf("Author%d-2024-Paper.pdf", i))
			_ = os.WriteFile(p, makeFakePDF("Springer "+doi), 0o644)
		}
		records = append(records, ris.Record{
			Title:     fmt.Sprintf("Scheduling Algorithm Variant %d", i),
			Authors:   []string{fmt.Sprintf("Author%d, Test", i)},
			Year:      "2024",
			DOI:       doi,
			Publisher: pub,
		})
	}
	summary, err := ScanDirectory(tmp)
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rep := BuildDiffReport(records, summary)
		if rep.MatchedCount != 25 || rep.MissingCount != 25 {
			b.Fatalf("unexpected diff result: matched=%d missing=%d", rep.MatchedCount, rep.MissingCount)
		}
	}
}
