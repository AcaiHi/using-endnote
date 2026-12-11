package ris

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeDOIAndClassify(t *testing.T) {
	cases := []struct {
		raw      string
		wantNorm string
		wantPub  string
		wantURL  string
	}{
		{"https://doi.org/10.1007/s10951-024-00801-2.", "10.1007/s10951-024-00801-2", "Springer", "https://doi.org/10.1007/s10951-024-00801-2"},
		{"http://dx.doi.org/10.1016/j.ejor.2023.04.011", "10.1016/j.ejor.2023.04.011", "Elsevier", "https://doi.org/10.1016/j.ejor.2023.04.011"},
		{"DOI: 10.1109/TEVC.2024.1234567;", "10.1109/TEVC.2024.1234567", "IEEE", "https://doi.org/10.1109/TEVC.2024.1234567"},
		{"10.1145/3583131.3590412", "10.1145/3583131.3590412", "ACM", "https://doi.org/10.1145/3583131.3590412"},
		{"10.1080/00207543.2022.1111111", "10.1080/00207543.2022.1111111", "Taylor&Francis", "https://doi.org/10.1080/00207543.2022.1111111"},
		{"10.1287/opre.2021.2100", "10.1287/opre.2021.2100", "INFORMS", "https://doi.org/10.1287/opre.2021.2100"},
		{"10.1002/net.22100", "10.1002/net.22100", "Wiley", "https://doi.org/10.1002/net.22100"},
		{"10.1177/0018720823000001", "10.1177/0018720823000001", "SAGE", "https://doi.org/10.1177/0018720823000001"},
		{"10.1093/imanum/drac001", "10.1093/imanum/drac001", "Oxford", "https://doi.org/10.1093/imanum/drac001"},
		{"10.3390/app14010001", "10.3390/app14010001", "MDPI", "https://doi.org/10.3390/app14010001"},
		{"10.1038/s41586-024-00001-x", "10.1038/s41586-024-00001-x", "Nature", "https://doi.org/10.1038/s41586-024-00001-x"},
		{"10.9999/unknown.1", "10.9999/unknown.1", "Other", "https://doi.org/10.9999/unknown.1"},
		{"   ", "", "NoDOI", ""},
	}
	for _, tc := range cases {
		if got := NormalizeDOI(tc.raw); got != tc.wantNorm {
			t.Errorf("NormalizeDOI(%q) = %q, want %q", tc.raw, got, tc.wantNorm)
		}
		if got := ClassifyDOI(tc.raw); got != tc.wantPub {
			t.Errorf("ClassifyDOI(%q) = %q, want %q", tc.raw, got, tc.wantPub)
		}
		if got := DOIURL(tc.raw); got != tc.wantURL {
			t.Errorf("DOIURL(%q) = %q, want %q", tc.raw, got, tc.wantURL)
		}
	}
}

func TestParseBytesBOMContinuationAndWarnings(t *testing.T) {
	input := "\xef\xbb\xbf" + strings.Join([]string{
		"ER  - ", // stray ER
		"TY  - JOUR",
		"TI  - Adaptive Metaheuristics for Large-Scale",
		"  Combinatorial Optimization Problems",
		"AU  - Chen, Mei-Ling",
		"AU  - 王大明",
		"PY  - 2024/05/12",
		"JO  - Journal of",
		"  Heuristics",
		"VL  - 30",
		"IS  - 2",
		"SP  - 101",
		"EP  - 125",
		"DO  - https://doi.org/10.1007/s10732-024-09500-1",
		"UR  - https://example.org/paper1",
		"ER  - ",
		"TY  - CONF",
		"AU  - John Smith",
		"PY  - 2023",
		// Intentionally missing TI and ER
	}, "\r\n")

	recs, warns := ParseBytes([]byte(input), "test.ris")
	if len(recs) != 2 {
		t.Fatalf("expected 2 records, got %d", len(recs))
	}
	r0 := recs[0]
	if r0.Title != "Adaptive Metaheuristics for Large-Scale Combinatorial Optimization Problems" {
		t.Errorf("unexpected title: %q", r0.Title)
	}
	if r0.Journal != "Journal of Heuristics" {
		t.Errorf("unexpected journal: %q", r0.Journal)
	}
	if r0.Year != "2024" || r0.Volume != "30" || r0.Issue != "2" || r0.StartPage != "101" || r0.EndPage != "125" {
		t.Errorf("unexpected metadata: %+v", r0)
	}
	if r0.Publisher != "Springer" || r0.DOI != "10.1007/s10732-024-09500-1" {
		t.Errorf("unexpected DOI/publisher: %q / %q", r0.DOI, r0.Publisher)
	}
	if r0.FirstAuthorSurname() != "chen" {
		t.Errorf("expected surname 'chen', got %q", r0.FirstAuthorSurname())
	}
	if recs[1].FirstAuthorSurname() != "smith" {
		t.Errorf("expected surname 'smith', got %q", recs[1].FirstAuthorSurname())
	}
	if len(warns) < 3 {
		t.Fatalf("expected >= 3 warnings (stray ER, missing ER, missing title), got %v", warns)
	}
}

func TestInspectFilesMultiFileAndElsevierCaveat(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "a.ris")
	f2 := filepath.Join(dir, "b.ris")

	_ = os.WriteFile(f1, []byte("TY  - JOUR\nTI  - Paper A\nDO  - 10.1007/a\nER  - \nTY  - JOUR\nTI  - Paper B\nER  - \n"), 0o644)
	_ = os.WriteFile(f2, []byte("TY  - JOUR\nTI  - Paper C\nDO  - 10.1016/c\nER  - \nTY  - JOUR\nTI  - Paper D\nDO  - 10.1016/d\nER  - \n"), 0o644)

	sum, err := InspectFiles([]string{f1, f2})
	if err != nil {
		t.Fatalf("InspectFiles failed: %v", err)
	}
	if sum.TotalRecords != 4 || sum.WithDOI != 3 || sum.MissingDOI != 1 {
		t.Fatalf("unexpected counts: %+v", sum)
	}
	if !sum.ElsevierCaveat {
		t.Fatalf("expected ElsevierCaveat=true")
	}
	ordered := SortedPublishers(sum.Publishers)
	if len(ordered) != 2 || ordered[0] != "Elsevier" || ordered[1] != "Springer" {
		t.Fatalf("unexpected publisher order: %v", ordered)
	}

	if _, err := InspectFiles([]string{filepath.Join(dir, "missing.ris")}); err == nil {
		t.Fatalf("expected error for missing RIS file")
	}
}

func TestConvertBibTeXAndRoundTrip(t *testing.T) {
	bib := "\uFEFF" + `
@comment{ignored comment block}
@preamble{"ignored"}
@article{alpha2024,
  title = {{A Hybrid Optimization Framework for {R\&D} Scheduling}},
  author = {Lin, Wei-Chen and {Institute of Electrical and Electronics Engineers} and Alice Brown},
  journal = {Computers \& Operations Research},
  year = {2024},
  volume = "162",
  number = {3},
  pages = {10--25},
  doi = {https://doi.org/10.1016/j.cor.2024.106001},
  url = {https://example.org/alpha}
}
@inproceedings{beta2023,
  title = "Fast Local Search for Graph Partitioning",
  author = {Doe, Jane},
  booktitle = {Proceedings of GECCO},
  year = 2023,
  pages = {100--108},
  doi = {10.1145/3583131.3590111}
}
@phdthesis{gamma2022,
  author = {Tanaka, Kenji},
  year = {2022}
}
`
	risOut, recs, warns, err := ConvertBibTeX(bib)
	if err != nil {
		t.Fatalf("ConvertBibTeX failed: %v", err)
	}
	if len(recs) != 3 {
		t.Fatalf("expected 3 records, got %d", len(recs))
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "gamma2022") {
		t.Fatalf("expected 1 missing-title warning for gamma2022, got %v", warns)
	}
	if len(recs[0].Authors) != 3 {
		t.Fatalf("expected 3 authors (preserving corporate author 'and'), got %v", recs[0].Authors)
	}
	if recs[0].Authors[1] != "Institute of Electrical and Electronics Engineers" {
		t.Errorf("corporate author mangled: %q", recs[0].Authors[1])
	}
	if recs[0].Journal != "Computers & Operations Research" {
		t.Errorf("expected unescaped ampersand, got %q", recs[0].Journal)
	}
	if recs[0].StartPage != "10" || recs[0].EndPage != "25" {
		t.Errorf("unexpected pages: %q-%q", recs[0].StartPage, recs[0].EndPage)
	}
	if recs[1].Type != "CONF" || recs[2].Type != "THES" {
		t.Errorf("unexpected RIS types: %q, %q", recs[1].Type, recs[2].Type)
	}

	// Round-trip: parse emitted RIS back with ParseBytes.
	rtRecs, rtWarns := ParseBytes([]byte(risOut), "roundtrip.ris")
	if len(rtRecs) != 3 {
		t.Fatalf("round-trip parsed %d records, want 3", len(rtRecs))
	}
	if rtRecs[0].DOI != "10.1016/j.cor.2024.106001" || rtRecs[1].DOI != "10.1145/3583131.3590111" {
		t.Errorf("round-trip DOI mismatch: %+v", rtRecs)
	}
	if len(rtWarns) != 1 {
		t.Errorf("expected only gamma2022 missing title warning on roundtrip, got %v", rtWarns)
	}

	// Unclosed entry should return error.
	if _, _, _, err := ConvertBibTeX("@article{broken, title={oops"); err == nil {
		t.Fatalf("expected error for unclosed BibTeX entry")
	}
}

func BenchmarkParseRIS(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 200; i++ {
		prefix := "10.1007/s10951"
		if i%2 == 0 {
			prefix = "10.1016/j.ejor"
		}
		fmt.Fprintf(&sb, "TY  - JOUR\nTI  - Benchmark Paper Number %d on Metaheuristic Search\nAU  - Author, Test %d\nPY  - 2024\nJO  - Operations Research Letters\nDO  - %s-%06d\nER  - \n\n", i, i, prefix, i)
	}
	payload := []byte(sb.String())
	b.SetBytes(int64(len(payload)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		recs, _ := ParseBytes(payload, "bench.ris")
		if len(recs) != 200 {
			b.Fatalf("got %d records", len(recs))
		}
	}
}

func BenchmarkConvertBibTeX(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&sb, "@article{key%d,\n  title = {{Optimization Benchmark Paper %d}},\n  author = {Smith, Alice and Chen, Bob},\n  journal = {Journal of Heuristics},\n  year = {2024},\n  pages = {1--18},\n  doi = {10.1007/s10732-024-%05d}\n}\n\n", i, i, i)
	}
	payload := sb.String()
	b.SetBytes(int64(len(payload)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, recs, _, err := ConvertBibTeX(payload)
		if err != nil || len(recs) != 200 {
			b.Fatalf("unexpected benchmark result: len=%d err=%v", len(recs), err)
		}
	}
}
