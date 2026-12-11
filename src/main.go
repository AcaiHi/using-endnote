package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/AcaiHi/using-endnote/internal/bridge"
	"github.com/AcaiHi/using-endnote/internal/env"
	"github.com/AcaiHi/using-endnote/internal/pdf"
	"github.com/AcaiHi/using-endnote/internal/ris"
)

// version is injected at build time via -ldflags "-X main.version=v1.0.0".
var version = "dev"

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	case "-v", "--version", "version":
		fmt.Fprintf(stdout, "endnote-ctl %s\n", version)
		return 0
	case "doctor", "check-env":
		return cmdDoctor(rest, stdout, stderr)
	case "inspect-ris", "inspect", "ris":
		return cmdInspectRIS(rest, stdout, stderr)
	case "bib2ris", "from-bib":
		return cmdBib2RIS(rest, stdout, stderr)
	case "list-pdfs", "pdfs":
		return cmdListPDFs(rest, stdout, stderr)
	case "diff", "report":
		return cmdDiff(rest, stdout, stderr)
	case "run", "find-full-text":
		return cmdRun(rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "[ERROR] unknown command %q. Run 'endnote-ctl --help' for usage.\n", cmd)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `endnote-ctl - Non-intrusive EndNote 2025 Find Full Text CLI & bibliographic utility

Usage:
  endnote-ctl <command> [flags] [args...]

Commands:
  doctor, check-env     Check tiered environment readiness (EndNote, Python/pywinauto, bridge, running PIDs)
  inspect-ris           Pre-check UTF-8 RIS syntax, DOI coverage, and publisher distribution
  bib2ris, from-bib     Convert BibTeX (.bib) into EndNote-ready UTF-8 RIS (.ris)
  list-pdfs             Read-only scan of .enl / .Data/PDF with %PDF- magic-header verification
  diff, report          Cross-reference RIS records against downloaded PDFs and list missing DOI URLs
  run, find-full-text   Run RIS pre-check (--dry-run works cross-platform) or launch Windows EndNote UIA bridge
  version, --version    Print CLI version

Run 'endnote-ctl <command> --help' for command-specific flags.
`)
}

// reorderFlags moves flags before positional arguments so callers can place flags
// in any order (avoiding Go flag.FlagSet stopping at the first positional arg).
func reorderFlags(args []string, valueFlags map[string]bool) []string {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && valueFlags[a] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positional = append(positional, a)
	}
	return append(flags, positional...)
}

func writeJSON(w io.Writer, v any) int {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return 1
	}
	return 0
}

func cmdDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "Output machine-readable JSON")
	bridgePath := fs.String("bridge", "", "Explicit path to scripts/uia_bridge.py")

	if err := fs.Parse(reorderFlags(args, map[string]bool{"--bridge": true, "-bridge": true})); err != nil {
		return 2
	}

	rep := env.RunDoctor(*bridgePath)
	if *asJSON {
		return writeJSON(stdout, rep)
	}

	fmt.Fprintf(stdout, "OS: %s/%s\n", rep.OS, rep.Arch)
	fmt.Fprintf(stdout, "[OK] Tier 0 (pure Go: inspect-ris, bib2ris, list-pdfs, diff, run --dry-run): ready\n")
	if rep.EndNoteExe != "" {
		fmt.Fprintf(stdout, "[OK] EndNote executable (%s): %s\n", rep.EndNoteSource, rep.EndNoteExe)
	} else {
		fmt.Fprintf(stdout, "[INFO] EndNote executable: not found\n")
	}
	if rep.PythonPath != "" {
		fmt.Fprintf(stdout, "[OK] Python: %s (%s)\n", rep.PythonVersion, rep.PythonPath)
	} else {
		fmt.Fprintf(stdout, "[INFO] Python: not found\n")
	}
	if rep.PyWinAutoReady {
		fmt.Fprintf(stdout, "[OK] pywinauto: %s\n", rep.PyWinAutoVersion)
	} else if rep.OS == "windows" {
		fmt.Fprintf(stdout, "[WARN] pywinauto: not installed\n")
	}
	if rep.BridgeScript != "" {
		fmt.Fprintf(stdout, "[OK] UIA bridge: %s\n", rep.BridgeScript)
	} else {
		fmt.Fprintf(stdout, "[INFO] UIA bridge: not found\n")
	}
	if len(rep.RunningEndNotePIDs) > 0 {
		fmt.Fprintf(stdout, "[WARN] EndNote.exe running (PIDs: %s) - close before running Find Full Text\n", strings.Join(rep.RunningEndNotePIDs, ", "))
	} else if rep.OS == "windows" {
		fmt.Fprintf(stdout, "[OK] No conflicting EndNote.exe process running\n")
	}
	for _, n := range rep.Notes {
		fmt.Fprintf(stdout, "[NOTE] %s\n", n)
	}
	if rep.Tier1Ready {
		fmt.Fprintf(stdout, "[OK] Tier 1 (Windows EndNote 2025 UIA automation): ready\n")
	} else {
		fmt.Fprintf(stdout, "[INFO] Tier 1 (Windows EndNote 2025 UIA automation): not ready\n")
	}
	return 0
}

func cmdInspectRIS(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("inspect-ris", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "Output machine-readable JSON")
	includeRecords := fs.Bool("records", false, "Include individual parsed records in JSON output")

	if err := fs.Parse(reorderFlags(args, nil)); err != nil {
		return 2
	}
	files := fs.Args()
	if len(files) == 0 {
		fmt.Fprintln(stderr, "[ERROR] inspect-ris requires at least one .ris file.")
		return 2
	}

	summary, err := ris.InspectFiles(files)
	if err != nil {
		fmt.Fprintf(stderr, "[ERROR] %v\n", err)
		return 1
	}

	if *asJSON {
		if !*includeRecords {
			summary.Records = nil
		}
		return writeJSON(stdout, summary)
	}

	printRISSummary(stdout, summary)
	return 0
}

func printRISSummary(w io.Writer, s ris.InspectSummary) {
	pubs := ris.SortedPublishers(s.Publishers)
	parts := make([]string, 0, len(pubs))
	for _, p := range pubs {
		parts = append(parts, fmt.Sprintf("%s=%d", p, s.Publishers[p]))
	}
	pubStr := "none"
	if len(parts) > 0 {
		pubStr = strings.Join(parts, ", ")
	}
	fmt.Fprintf(w, "RIS pre-check: %d records, %d with DOI (%d missing DOI), publishers=[%s]\n",
		s.TotalRecords, s.WithDOI, s.MissingDOI, pubStr)
	if s.ElsevierCaveat {
		fmt.Fprintln(w, "[NOTE] Elsevier (10.1016/) DOIs typically return 'Found URL' rather than 'Found PDF' in EndNote Find Full Text.")
	}
	for _, warn := range s.Warnings {
		fmt.Fprintf(w, "[WARN] %s\n", warn)
	}
}

func cmdBib2RIS(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bib2ris", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPath := fs.String("o", "", "Output .ris file path (default: stdout)")
	outLong := fs.String("out", "", "Output .ris file path (alias for -o)")

	if err := fs.Parse(reorderFlags(args, map[string]bool{"-o": true, "--out": true, "-out": true})); err != nil {
		return 2
	}
	files := fs.Args()
	if len(files) != 1 {
		fmt.Fprintln(stderr, "[ERROR] bib2ris requires exactly one input .bib file.")
		return 2
	}

	raw, err := os.ReadFile(files[0])
	if err != nil {
		fmt.Fprintf(stderr, "[ERROR] read BibTeX %s: %v\n", files[0], err)
		return 1
	}
	risText, recs, warns, err := ris.ConvertBibTeX(string(raw))
	if err != nil {
		fmt.Fprintf(stderr, "[ERROR] parse BibTeX: %v\n", err)
		return 1
	}
	for _, w := range warns {
		fmt.Fprintf(stderr, "[WARN] %s\n", w)
	}

	target := *outPath
	if target == "" {
		target = *outLong
	}
	if target == "" {
		fmt.Fprint(stdout, risText)
		return 0
	}

	if dir := filepath.Dir(target); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(stderr, "[ERROR] create output dir: %v\n", err)
			return 1
		}
	}
	if err := os.WriteFile(target, []byte(risText), 0o644); err != nil {
		fmt.Fprintf(stderr, "[ERROR] write RIS %s: %v\n", target, err)
		return 1
	}
	fmt.Fprintf(stdout, "Converted %d BibTeX entries -> %s\n", len(recs), target)
	return 0
}

func cmdListPDFs(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list-pdfs", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "Output machine-readable JSON")

	if err := fs.Parse(reorderFlags(args, nil)); err != nil {
		return 2
	}
	targets := fs.Args()
	if len(targets) != 1 {
		fmt.Fprintln(stderr, "[ERROR] list-pdfs requires exactly one target (.enl, .Data, or PDF directory).")
		return 2
	}

	summary, err := pdf.ScanDirectory(targets[0])
	if err != nil {
		fmt.Fprintf(stderr, "[ERROR] %v\n", err)
		return 1
	}
	if *asJSON {
		return writeJSON(stdout, summary)
	}

	fmt.Fprintf(stdout, "PDF root: %s\n", summary.Root)
	fmt.Fprintf(stdout, "Total PDFs: %d (valid: %d, invalid: %d)\n", summary.TotalFiles, summary.ValidCount, summary.InvalidCount)
	for _, f := range summary.Files {
		tag := "OK"
		extra := ""
		if !f.ValidPDF {
			tag = "BAD"
			extra = " (" + f.Reason + ")"
		}
		pg := "?p"
		if f.Pages > 0 {
			pg = fmt.Sprintf("%dp", f.Pages)
		}
		fmt.Fprintf(stdout, "  [%s] [%-13s] %7.1f KB %4s | %s%s\n", tag, f.Publisher, f.SizeKB, pg, f.Name, extra)
	}
	return 0
}

func cmdDiff(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pdfTarget := fs.String("pdfs", "", "Path to .enl, .Data, or downloaded PDF directory (required)")
	asJSON := fs.Bool("json", false, "Output machine-readable JSON")
	outPath := fs.String("out", "", "Write JSON report to file")

	valueFlags := map[string]bool{
		"--pdfs": true, "-pdfs": true,
		"--out": true, "-out": true,
	}
	if err := fs.Parse(reorderFlags(args, valueFlags)); err != nil {
		return 2
	}
	risFiles := fs.Args()
	if len(risFiles) == 0 {
		fmt.Fprintln(stderr, "[ERROR] diff requires at least one .ris file.")
		return 2
	}
	if strings.TrimSpace(*pdfTarget) == "" {
		fmt.Fprintln(stderr, "[ERROR] diff requires --pdfs <path_to_enl_or_pdf_dir>.")
		return 2
	}

	risSummary, err := ris.InspectFiles(risFiles)
	if err != nil {
		fmt.Fprintf(stderr, "[ERROR] %v\n", err)
		return 1
	}
	pdfSummary, err := pdf.ScanDirectory(*pdfTarget)
	if err != nil {
		fmt.Fprintf(stderr, "[ERROR] %v\n", err)
		return 1
	}

	report := pdf.BuildDiffReport(risSummary.Records, pdfSummary)
	if *outPath != "" {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "[ERROR] marshal report: %v\n", err)
			return 1
		}
		if dir := filepath.Dir(*outPath); dir != "." && dir != "" {
			_ = os.MkdirAll(dir, 0o755)
		}
		if err := os.WriteFile(*outPath, append(data, '\n'), 0o644); err != nil {
			fmt.Fprintf(stderr, "[ERROR] write report %s: %v\n", *outPath, err)
			return 1
		}
	}

	if *asJSON {
		return writeJSON(stdout, report)
	}

	printDiffReport(stdout, report)
	return 0
}

func printDiffReport(w io.Writer, r pdf.DiffReport) {
	fmt.Fprintf(w, "Coverage: %d/%d matched (%.1f%%), %d missing, %d valid PDFs scanned\n",
		r.MatchedCount, r.TotalRecords, r.HitRatePercent, r.MissingCount, r.TotalValidPDFs)
	if len(r.Matched) > 0 {
		fmt.Fprintln(w, "\nMatched:")
		for _, m := range r.Matched {
			fmt.Fprintf(w, "  [OK] (%s) %s -> %s\n", m.MatchMethod, m.Title, m.PDFName)
		}
	}
	if len(r.Missing) > 0 {
		fmt.Fprintln(w, "\nMissing (follow-up list):")
		for _, m := range r.Missing {
			link := m.DOIURL
			if link == "" {
				link = "(no DOI)"
			}
			fmt.Fprintf(w, "  [MISS] [%s] %s | %s | %s\n", m.Publisher, m.Title, link, m.Reason)
		}
	}
}

func cmdRun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	library := fs.String("library", "", "Path for the isolated .enl library (required unless --dry-run)")
	outDir := fs.String("out-dir", "", "Optional directory to copy verified PDFs into")
	timeoutSec := fs.Int("timeout", 360, "Max seconds to wait for Find Full Text")
	overwrite := fs.Bool("overwrite", false, "Remove existing --library .enl/.Data before creating")
	keepOpen := fs.Bool("keep-open", false, "Leave EndNote open after completion")
	dryRun := fs.Bool("dry-run", false, "Only run pure-Go RIS pre-check without launching EndNote")
	jsonReport := fs.String("json-report", "", "Optional path to write structured RIS-to-PDF diff JSON report")
	bridgePath := fs.String("bridge", "", "Optional explicit path to scripts/uia_bridge.py")

	valueFlags := map[string]bool{
		"--library": true, "-library": true,
		"--out-dir": true, "-out-dir": true,
		"--timeout": true, "-timeout": true,
		"--json-report": true, "-json-report": true,
		"--bridge": true, "-bridge": true,
	}
	if err := fs.Parse(reorderFlags(args, valueFlags)); err != nil {
		return 2
	}
	risFiles := fs.Args()
	if len(risFiles) == 0 {
		fmt.Fprintln(stderr, "[ERROR] run requires at least one .ris file.")
		return 2
	}
	if *timeoutSec <= 0 {
		fmt.Fprintln(stderr, "[ERROR] --timeout must be a positive integer.")
		return 2
	}

	summary, err := ris.InspectFiles(risFiles)
	if err != nil {
		fmt.Fprintf(stderr, "[ERROR] %v\n", err)
		return 1
	}
	printRISSummary(stdout, summary)

	if *dryRun {
		return 0
	}

	if strings.TrimSpace(*library) == "" {
		fmt.Fprintln(stderr, "[ERROR] --library is required unless --dry-run is specified.")
		return 2
	}
	if !strings.HasSuffix(strings.ToLower(*library), ".enl") {
		fmt.Fprintf(stderr, "[ERROR] --library path must end with .enl: %s\n", *library)
		return 2
	}

	err = bridge.Run(bridge.RunOptions{
		RISFiles:   risFiles,
		Library:    *library,
		OutDir:     *outDir,
		TimeoutSec: *timeoutSec,
		Overwrite:  *overwrite,
		KeepOpen:   *keepOpen,
		BridgePath: *bridgePath,
		Stdout:     stdout,
		Stderr:     stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "[ERROR] %v\n", err)
		return 1
	}

	pdfTarget := *library
	if *outDir != "" {
		pdfTarget = *outDir
	}
	if pdfSummary, scanErr := pdf.ScanDirectory(pdfTarget); scanErr == nil {
		report := pdf.BuildDiffReport(summary.Records, pdfSummary)
		printDiffReport(stdout, report)
		if *jsonReport != "" {
			if data, mErr := json.MarshalIndent(report, "", "  "); mErr == nil {
				if dir := filepath.Dir(*jsonReport); dir != "." && dir != "" {
					_ = os.MkdirAll(dir, 0o755)
				}
				_ = os.WriteFile(*jsonReport, append(data, '\n'), 0o644)
			}
		}
	}
	return 0
}
