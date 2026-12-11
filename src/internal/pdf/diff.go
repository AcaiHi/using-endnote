package pdf

import (
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/AcaiHi/using-endnote/internal/ris"
)

// MatchedEntry records a RIS item successfully matched to a verified local PDF.
type MatchedEntry struct {
	Title       string `json:"title"`
	FirstAuthor string `json:"first_author,omitempty"`
	Year        string `json:"year,omitempty"`
	DOI         string `json:"doi,omitempty"`
	Publisher   string `json:"publisher"`
	PDFPath     string `json:"pdf_path"`
	PDFName     string `json:"pdf_name"`
	MatchMethod string `json:"match_method"`
}

// MissingEntry records an unmatched RIS item with an actionable DOI link and reason.
type MissingEntry struct {
	Title       string `json:"title"`
	FirstAuthor string `json:"first_author,omitempty"`
	Year        string `json:"year,omitempty"`
	DOI         string `json:"doi,omitempty"`
	DOIURL      string `json:"doi_url,omitempty"`
	Publisher   string `json:"publisher"`
	SourceFile  string `json:"source_file,omitempty"`
	Reason      string `json:"reason"`
}

// DiffReport summarizes RIS-to-PDF download coverage and actionable follow-ups.
type DiffReport struct {
	TotalRecords       int            `json:"total_records"`
	TotalValidPDFs     int            `json:"total_valid_pdfs"`
	MatchedCount       int            `json:"matched_count"`
	MissingCount       int            `json:"missing_count"`
	HitRatePercent     float64        `json:"hit_rate_percent"`
	PublisherBreakdown map[string]int `json:"publisher_breakdown"`
	Matched            []MatchedEntry `json:"matched"`
	Missing            []MissingEntry `json:"missing"`
	UnmatchedPDFs      []string       `json:"unmatched_pdfs,omitempty"`
}

type pdfIndexItem struct {
	info        PDFInfo
	nameLower   string
	nameNorm    string
	nameTokens  map[string]struct{}
	contentLow  string
	contentNorm string
}

// BuildDiffReport cross-references RIS records against verified PDFs to identify
// downloaded papers and generate a missing-DOI follow-up list.
func BuildDiffReport(records []ris.Record, pdfSummary ScanSummary) DiffReport {
	report := DiffReport{
		TotalRecords:       len(records),
		TotalValidPDFs:     pdfSummary.ValidCount,
		PublisherBreakdown: make(map[string]int),
		Matched:            make([]MatchedEntry, 0),
		Missing:            make([]MissingEntry, 0),
	}

	var candidates []pdfIndexItem
	for _, f := range pdfSummary.Files {
		if !f.ValidPDF {
			continue
		}
		candidates = append(candidates, indexPDF(f))
	}
	usedPDF := make([]bool, len(candidates))

	for _, rec := range records {
		report.PublisherBreakdown[rec.Publisher]++
		firstAuthor := ""
		if len(rec.Authors) > 0 {
			firstAuthor = rec.Authors[0]
		}

		matchedIdx, method := findBestPDFMatch(rec, candidates, usedPDF)
		if matchedIdx >= 0 {
			usedPDF[matchedIdx] = true
			report.Matched = append(report.Matched, MatchedEntry{
				Title:       rec.Title,
				FirstAuthor: firstAuthor,
				Year:        rec.Year,
				DOI:         rec.DOI,
				Publisher:   rec.Publisher,
				PDFPath:     candidates[matchedIdx].info.Path,
				PDFName:     candidates[matchedIdx].info.Name,
				MatchMethod: method,
			})
		} else {
			report.Missing = append(report.Missing, MissingEntry{
				Title:       rec.Title,
				FirstAuthor: firstAuthor,
				Year:        rec.Year,
				DOI:         rec.DOI,
				DOIURL:      ris.DOIURL(rec.DOI),
				Publisher:   rec.Publisher,
				SourceFile:  rec.SourceFile,
				Reason:      missingReason(rec),
			})
		}
	}

	for i, c := range candidates {
		if !usedPDF[i] {
			report.UnmatchedPDFs = append(report.UnmatchedPDFs, c.info.Path)
		}
	}

	report.MatchedCount = len(report.Matched)
	report.MissingCount = len(report.Missing)
	if report.TotalRecords > 0 {
		report.HitRatePercent = math.Round((float64(report.MatchedCount)*100.0/float64(report.TotalRecords))*10) / 10
	}
	return report
}

func indexPDF(info PDFInfo) pdfIndexItem {
	stem := strings.TrimSuffix(info.Name, filepath.Ext(info.Name))
	nameLower := strings.ToLower(stem)
	nameNorm := normalizeText(stem)
	tokens := toTokenSet(nameNorm)

	var contentLow, contentNorm string
	if fh, err := os.Open(info.Path); err == nil {
		defer fh.Close()
		buf := make([]byte, 256*1024)
		n, _ := io.ReadFull(fh, buf)
		if n > 0 {
			raw := string(buf[:n])
			contentLow = strings.ToLower(raw)
			contentNorm = normalizeText(raw)
		}
	}

	return pdfIndexItem{
		info:        info,
		nameLower:   nameLower,
		nameNorm:    nameNorm,
		nameTokens:  tokens,
		contentLow:  contentLow,
		contentNorm: contentNorm,
	}
}

func findBestPDFMatch(rec ris.Record, candidates []pdfIndexItem, used []bool) (int, string) {
	// Pass 1: exact normalized DOI inside PDF bytes or filename.
	if rec.DOI != "" {
		doiLow := strings.ToLower(rec.DOI)
		doiSlug := strings.ReplaceAll(doiLow, "/", "_")
		for i, c := range candidates {
			if used[i] {
				continue
			}
			if strings.Contains(c.nameLower, doiLow) ||
				strings.Contains(c.nameLower, doiSlug) ||
				strings.Contains(c.contentLow, doiLow) {
				return i, "doi"
			}
		}
	}

	// Pass 2: normalized title substring or strong token overlap in filename/content.
	titleNorm := normalizeText(rec.Title)
	titleTokens := toTokenSet(titleNorm)
	if len(titleNorm) >= 12 {
		bestIdx := -1
		bestScore := 0.0
		for i, c := range candidates {
			if used[i] {
				continue
			}
			if strings.Contains(c.nameNorm, titleNorm) || strings.Contains(c.contentNorm, titleNorm) {
				return i, "title"
			}
			if len(titleTokens) >= 3 && len(c.nameTokens) >= 3 {
				score := overlapRatio(titleTokens, c.nameTokens)
				if score >= 0.6 && score > bestScore {
					bestScore = score
					bestIdx = i
				}
			}
		}
		if bestIdx >= 0 {
			return bestIdx, "title"
		}
	}

	// Pass 3: first author surname + 4-digit year in EndNote-style filename ("Author-Year-Title.pdf").
	surname := normalizeText(rec.FirstAuthorSurname())
	if len(surname) >= 3 && rec.Year != "" {
		for i, c := range candidates {
			if used[i] {
				continue
			}
			if strings.Contains(c.nameNorm, surname) && strings.Contains(c.nameLower, rec.Year) {
				return i, "author_year"
			}
		}
	}

	return -1, ""
}

func missingReason(rec ris.Record) string {
	if rec.DOI == "" {
		return "No DOI in RIS record; locate full text manually"
	}
	switch rec.Publisher {
	case "Elsevier":
		return "Elsevier ScienceDirect typically returns Found URL in EndNote; check OA or download in browser"
	case "ACM", "Taylor&Francis", "IEEE":
		return "Publisher full-text hit rate depends on campus/OpenURL access; verify via DOI in browser"
	default:
		return "Not matched to a verified PDF; check DOI link in browser"
	}
}

func normalizeText(s string) string {
	var b strings.Builder
	prevSpace := true
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevSpace = false
		} else if !prevSpace {
			b.WriteByte(' ')
			prevSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func toTokenSet(norm string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, tok := range strings.Fields(norm) {
		if len(tok) < 3 {
			continue
		}
		set[tok] = struct{}{}
	}
	return set
}

func overlapRatio(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if _, ok := b[k]; ok {
			inter++
		}
	}
	denom := len(a)
	if len(b) < denom {
		denom = len(b)
	}
	return float64(inter) / float64(denom)
}
