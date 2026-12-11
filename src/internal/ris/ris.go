package ris

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

// Record represents a single parsed RIS bibliographic entry.
type Record struct {
	Type       string   `json:"type"`
	Title      string   `json:"title"`
	Authors    []string `json:"authors,omitempty"`
	Year       string   `json:"year,omitempty"`
	Journal    string   `json:"journal,omitempty"`
	Volume     string   `json:"volume,omitempty"`
	Issue      string   `json:"issue,omitempty"`
	StartPage  string   `json:"start_page,omitempty"`
	EndPage    string   `json:"end_page,omitempty"`
	DOI        string   `json:"doi,omitempty"`
	URL        string   `json:"url,omitempty"`
	Publisher  string   `json:"publisher"`
	SourceFile string   `json:"source_file,omitempty"`
	Line       int      `json:"line,omitempty"`
}

// InspectSummary aggregates pre-check results across one or more RIS files.
type InspectSummary struct {
	Files          []string       `json:"files"`
	TotalRecords   int            `json:"total_records"`
	WithDOI        int            `json:"with_doi"`
	MissingDOI     int            `json:"missing_doi"`
	Publishers     map[string]int `json:"publishers"`
	Warnings       []string       `json:"warnings,omitempty"`
	ElsevierCaveat bool           `json:"elsevier_caveat"`
	Records        []Record       `json:"records,omitempty"`
}

type prefixEntry struct {
	prefix    string
	publisher string
}

var doiPrefixTable = []prefixEntry{
	{"10.1007/", "Springer"},
	{"10.1016/", "Elsevier"},
	{"10.1109/", "IEEE"},
	{"10.1145/", "ACM"},
	{"10.1080/", "Taylor&Francis"},
	{"10.1287/", "INFORMS"},
	{"10.1111/", "Wiley"},
	{"10.1002/", "Wiley"},
	{"10.1177/", "SAGE"},
	{"10.1093/", "Oxford"},
	{"10.3390/", "MDPI"},
	{"10.1038/", "Nature"},
}

var (
	reRISTag = regexp.MustCompile(`^([A-Z0-9]{2})  -(.*)$`)
	reYear4  = regexp.MustCompile(`\b(19|20)\d{2}\b`)
)

// NormalizeDOI trims common URL and prefix wrappers from a DOI string.
func NormalizeDOI(raw string) string {
	s := strings.TrimSpace(raw)
	low := strings.ToLower(s)
	for _, pref := range []string{
		"https://doi.org/",
		"http://doi.org/",
		"https://dx.doi.org/",
		"http://dx.doi.org/",
		"doi:",
	} {
		if strings.HasPrefix(low, pref) {
			s = strings.TrimSpace(s[len(pref):])
			break
		}
	}
	return strings.TrimRight(s, ".,; ")
}

// DOIURL builds a canonical clickable https://doi.org/ URL for a DOI.
func DOIURL(doi string) string {
	norm := NormalizeDOI(doi)
	if norm == "" {
		return ""
	}
	return "https://doi.org/" + norm
}

// ClassifyDOI maps a DOI prefix to its publisher name.
func ClassifyDOI(doi string) string {
	norm := strings.ToLower(NormalizeDOI(doi))
	if norm == "" {
		return "NoDOI"
	}
	for _, entry := range doiPrefixTable {
		if strings.HasPrefix(norm, entry.prefix) {
			return entry.publisher
		}
	}
	return "Other"
}

// FirstAuthorSurname returns the surname (lowercase) of the first author if present.
func (r Record) FirstAuthorSurname() string {
	if len(r.Authors) == 0 {
		return ""
	}
	a := strings.TrimSpace(r.Authors[0])
	if a == "" {
		return ""
	}
	if idx := strings.Index(a, ","); idx > 0 {
		return strings.ToLower(strings.TrimSpace(a[:idx]))
	}
	parts := strings.Fields(a)
	if len(parts) == 0 {
		return ""
	}
	return strings.ToLower(parts[len(parts)-1])
}

// ParseBytes parses UTF-8 (with optional BOM) RIS content into Records and syntax warnings.
func ParseBytes(data []byte, sourceName string) ([]Record, []string) {
	// Strip UTF-8 BOM if present.
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	lines := strings.Split(text, "\n")
	var records []Record
	var warnings []string

	var cur *Record
	lastTag := ""

	flushRecord := func(closed bool) {
		if cur == nil {
			return
		}
		if !closed {
			warnings = append(warnings, fmt.Sprintf("%s:%d: record started with TY but missing closing ER  -", sourceName, cur.Line))
		}
		cur.DOI = NormalizeDOI(cur.DOI)
		cur.Publisher = ClassifyDOI(cur.DOI)
		if cur.Title == "" {
			warnings = append(warnings, fmt.Sprintf("%s:%d: record missing title (TI/T1)", sourceName, cur.Line))
		}
		records = append(records, *cur)
		cur = nil
		lastTag = ""
	}

	for idx, rawLine := range lines {
		lineNo := idx + 1
		m := reRISTag.FindStringSubmatch(rawLine)
		if m != nil {
			tag := m[1]
			val := strings.TrimSpace(m[2])
			switch tag {
			case "TY":
				if cur != nil {
					flushRecord(false)
				}
				cur = &Record{
					Type:       val,
					SourceFile: sourceName,
					Line:       lineNo,
				}
				lastTag = "TY"
			case "ER":
				if cur == nil {
					warnings = append(warnings, fmt.Sprintf("%s:%d: stray ER  - without preceding TY  -", sourceName, lineNo))
				} else {
					flushRecord(true)
				}
			default:
				if cur == nil {
					continue
				}
				applyTag(cur, tag, val)
				lastTag = tag
			}
			continue
		}

		// Continuation line for multi-line values (e.g. long titles).
		if cur != nil && lastTag != "" && strings.TrimSpace(rawLine) != "" {
			cont := strings.TrimSpace(rawLine)
			switch lastTag {
			case "TI", "T1":
				if cur.Title != "" {
					cur.Title += " " + cont
				} else {
					cur.Title = cont
				}
			case "JO", "JF", "T2":
				if cur.Journal != "" {
					cur.Journal += " " + cont
				}
			}
		}
	}

	if cur != nil {
		flushRecord(false)
	}
	return records, warnings
}

func applyTag(rec *Record, tag, val string) {
	if val == "" {
		return
	}
	switch tag {
	case "TI", "T1":
		if rec.Title == "" {
			rec.Title = val
		}
	case "AU", "A1":
		rec.Authors = append(rec.Authors, val)
	case "PY", "Y1", "DA":
		if rec.Year == "" {
			if ym := reYear4.FindString(val); ym != "" {
				rec.Year = ym
			}
		}
	case "JO", "JF", "T2":
		if rec.Journal == "" {
			rec.Journal = val
		}
	case "VL":
		if rec.Volume == "" {
			rec.Volume = val
		}
	case "IS":
		if rec.Issue == "" {
			rec.Issue = val
		}
	case "SP":
		if rec.StartPage == "" {
			rec.StartPage = val
		}
	case "EP":
		if rec.EndPage == "" {
			rec.EndPage = val
		}
	case "DO":
		if rec.DOI == "" {
			rec.DOI = val
		}
	case "UR":
		if rec.URL == "" {
			rec.URL = val
		}
	}
}

// InspectFiles reads and validates one or more RIS files and returns a combined summary.
func InspectFiles(paths []string) (InspectSummary, error) {
	summary := InspectSummary{
		Files:      append([]string(nil), paths...),
		Publishers: make(map[string]int),
	}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return summary, fmt.Errorf("read RIS %s: %w", p, err)
		}
		recs, warns := ParseBytes(raw, p)
		summary.Warnings = append(summary.Warnings, warns...)
		for _, r := range recs {
			summary.TotalRecords++
			if r.DOI != "" {
				summary.WithDOI++
				summary.Publishers[r.Publisher]++
			} else {
				summary.MissingDOI++
			}
			summary.Records = append(summary.Records, r)
		}
	}
	if summary.Publishers["Elsevier"] > 0 {
		summary.ElsevierCaveat = true
	}
	return summary, nil
}

// SortedPublishers returns publisher names sorted by count descending then name ascending.
func SortedPublishers(counts map[string]int) []string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	return keys
}
