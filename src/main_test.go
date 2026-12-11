package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AcaiHi/using-endnote/internal/env"
	"github.com/AcaiHi/using-endnote/internal/pdf"
	"github.com/AcaiHi/using-endnote/internal/ris"
)

func writeSamplePDF(t *testing.T, path, marker string) {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.7\n1 0 obj << /Type /Pages /Count 1 >> endobj\n2 0 obj << /Type /Page >> endobj\n")
	buf.WriteString(marker)
	buf.WriteString("\n")
	for buf.Len() < 2048 {
		buf.WriteString("abcdefghij")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCLIVersionHelpAndUnknown(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runCLI([]string{}, &out, &errBuf); code != 0 {
		t.Fatalf("empty args expected exit 0, got %d", code)
	}
	out.Reset()
	if code := runCLI([]string{"--version"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "endnote-ctl") {
		t.Fatalf("unexpected version output: %q", out.String())
	}

	out.Reset()
	if code := runCLI([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected exit 0 for --help, got %d", code)
	}
	if !strings.Contains(out.String(), "inspect-ris") || !strings.Contains(out.String(), "bib2ris") {
		t.Fatalf("help output missing core commands: %q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"nonexistent-cmd"}, &out, &errBuf); code != 2 {
		t.Fatalf("unknown cmd expected exit 2, got %d", code)
	}
}

func TestDoctorCLI(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runCLI([]string{"doctor"}, &out, &errBuf); code != 0 {
		t.Fatalf("doctor text expected exit 0, got %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Tier 0") {
		t.Fatalf("doctor text missing Tier 0: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"check-env", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("doctor json expected exit 0, got %d: %s", code, errBuf.String())
	}
	var rep env.DoctorReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("invalid doctor JSON: %v\n%s", err, out.String())
	}
	if !rep.Tier0Ready || rep.OS == "" {
		t.Fatalf("unexpected doctor JSON payload: %+v", rep)
	}
}

func TestInspectRISAndRunDryRunCLI(t *testing.T) {
	tmp := t.TempDir()
	risPath := filepath.Join(tmp, "papers.ris")
	_ = os.WriteFile(risPath, []byte(
		"TY  - JOUR\nTI  - Springer Study\nAU  - Chen, A\nPY  - 2024\nDO  - 10.1007/s001\nER  - \n"+
			"TY  - JOUR\nTI  - Elsevier Study\nAU  - Lin, B\nPY  - 2024\nDO  - 10.1016/j.001\nER  - \n",
	), 0o644)

	// Flags placed AFTER positional arg must still be parsed.
	var out, errBuf bytes.Buffer
	if code := runCLI([]string{"inspect-ris", risPath, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("inspect-ris --json failed: %d %s", code, errBuf.String())
	}
	var sum ris.InspectSummary
	if err := json.Unmarshal(out.Bytes(), &sum); err != nil {
		t.Fatalf("invalid inspect-ris JSON: %v", err)
	}
	if sum.TotalRecords != 2 || !sum.ElsevierCaveat {
		t.Fatalf("unexpected inspect summary: %+v", sum)
	}

	// Regression: `run --dry-run <file.ris>` MUST succeed without --library.
	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"run", risPath, "--dry-run"}, &out, &errBuf); code != 0 {
		t.Fatalf("run --dry-run without --library failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "2 records") || !strings.Contains(out.String(), "Elsevier") {
		t.Fatalf("unexpected dry-run output: %s", out.String())
	}

	// Missing --library without --dry-run must return exit 2.
	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"run", risPath}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 when --library missing, got %d", code)
	}

	// Non-.enl --library must return exit 2.
	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"run", risPath, "--library", "bad.txt"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for non-.enl library, got %d", code)
	}

	// Non-positive --timeout must return exit 2.
	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"run", risPath, "--dry-run", "--timeout", "0"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for --timeout 0, got %d", code)
	}

	// Missing input args must return exit 2.
	if code := runCLI([]string{"inspect-ris"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 when no RIS files passed, got %d", code)
	}
	if code := runCLI([]string{"run"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 when no RIS files passed to run, got %d", code)
	}
}

func TestBib2RISListPDFsAndDiffCLI(t *testing.T) {
	tmp := t.TempDir()
	bibPath := filepath.Join(tmp, "refs.bib")
	risPath := filepath.Join(tmp, "refs.ris")
	_ = os.WriteFile(bibPath, []byte(`
@article{p1,
  title = {Metaheuristic Scheduling for Complex Networks},
  author = {Chen, Wei and Lin, Mei},
  journal = {Journal of Scheduling},
  year = {2024},
  doi = {10.1007/s10951-024-00010}
}
@article{p2,
  title = {Exact Branch and Price Optimization},
  author = {Smith, Alice},
  journal = {European Journal of Operational Research},
  year = {2024},
  doi = {10.1016/j.ejor.2024.00020}
}
`), 0o644)

	// 1. Convert .bib -> .ris file using -o after positional arg.
	var out, errBuf bytes.Buffer
	if code := runCLI([]string{"bib2ris", bibPath, "-o", risPath}, &out, &errBuf); code != 0 {
		t.Fatalf("bib2ris failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Converted 2 BibTeX entries") {
		t.Fatalf("unexpected bib2ris output: %s", out.String())
	}

	// Also verify stdout output mode.
	out.Reset()
	if code := runCLI([]string{"from-bib", bibPath}, &out, &errBuf); code != 0 {
		t.Fatalf("from-bib stdout failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "DO  - 10.1007/s10951-024-00010") {
		t.Fatalf("missing DOI in stdout RIS: %s", out.String())
	}

	// 2. Prepare simulated EndNote .enl + .Data/PDF folder.
	enlPath := filepath.Join(tmp, "batch.enl")
	writeSamplePDF(t, filepath.Join(tmp, "batch.Data", "PDF", "1111111111", "Chen-2024-Metaheuristic.pdf"), "Springer 10.1007/s10951-024-00010")

	out.Reset()
	if code := runCLI([]string{"list-pdfs", enlPath, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("list-pdfs --json failed: %d %s", code, errBuf.String())
	}
	var pdfSum pdf.ScanSummary
	if err := json.Unmarshal(out.Bytes(), &pdfSum); err != nil {
		t.Fatalf("invalid list-pdfs JSON: %v", err)
	}
	if pdfSum.ValidCount != 1 {
		t.Fatalf("expected 1 valid PDF, got %+v", pdfSum)
	}

	// Plain-text list-pdfs.
	out.Reset()
	if code := runCLI([]string{"list-pdfs", enlPath}, &out, &errBuf); code != 0 {
		t.Fatalf("list-pdfs text failed: %d", code)
	}
	if !strings.Contains(out.String(), "[OK]") {
		t.Fatalf("expected [OK] line in list-pdfs text output: %s", out.String())
	}

	// 3. Diff RIS against .enl PDFs and write JSON report via --out.
	reportFile := filepath.Join(tmp, "reports", "diff.json")
	out.Reset()
	if code := runCLI([]string{"diff", risPath, "--pdfs", enlPath, "--out", reportFile}, &out, &errBuf); code != 0 {
		t.Fatalf("diff failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "1/2 matched (50.0%)") || !strings.Contains(out.String(), "https://doi.org/10.1016/j.ejor.2024.00020") {
		t.Fatalf("unexpected diff text output:\n%s", out.String())
	}
	rawRep, err := os.ReadFile(reportFile)
	if err != nil {
		t.Fatalf("expected diff report file at %s: %v", reportFile, err)
	}
	var diffRep pdf.DiffReport
	if err := json.Unmarshal(rawRep, &diffRep); err != nil {
		t.Fatalf("invalid diff JSON file: %v", err)
	}
	if diffRep.MatchedCount != 1 || diffRep.MissingCount != 1 {
		t.Fatalf("unexpected diff report struct: %+v", diffRep)
	}

	// Missing --pdfs returns exit 2.
	if code := runCLI([]string{"diff", risPath}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 when --pdfs omitted, got %d", code)
	}
}
