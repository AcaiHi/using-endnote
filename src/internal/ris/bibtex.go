package ris

import (
	"fmt"
	"strings"
)

var bibTypeToRIS = map[string]string{
	"article":       "JOUR",
	"inproceedings": "CONF",
	"conference":    "CONF",
	"proceedings":   "CONF",
	"book":          "BOOK",
	"incollection":  "CHAP",
	"inbook":        "CHAP",
	"phdthesis":     "THES",
	"mastersthesis": "THES",
	"techreport":    "RPRT",
	"misc":          "GEN",
	"unpublished":   "UNPB",
	"online":        "ELEC",
}

// ConvertBibTeX parses BibTeX content and produces a clean UTF-8 RIS string.
func ConvertBibTeX(input string) (string, []Record, []string, error) {
	input = strings.TrimPrefix(input, "\uFEFF")
	var records []Record
	var warnings []string

	i := 0
	n := len(input)
	for i < n {
		at := strings.IndexByte(input[i:], '@')
		if at < 0 {
			break
		}
		i += at + 1
		// Read entry type identifier.
		typeStart := i
		for i < n && isIdentChar(input[i]) {
			i++
		}
		entryType := strings.ToLower(strings.TrimSpace(input[typeStart:i]))
		for i < n && isSpace(input[i]) {
			i++
		}
		if i >= n || (input[i] != '{' && input[i] != '(') {
			continue
		}
		openDelim := input[i]
		closeDelim := byte('}')
		if openDelim == '(' {
			closeDelim = ')'
		}
		bodyStart := i + 1
		depth := 1
		i++
		for i < n && depth > 0 {
			switch input[i] {
			case openDelim:
				depth++
			case closeDelim:
				depth--
			}
			i++
		}
		if depth != 0 {
			return "", records, warnings, fmt.Errorf("unclosed BibTeX @%s entry near byte %d", entryType, typeStart)
		}
		body := input[bodyStart : i-1]

		if entryType == "comment" || entryType == "preamble" || entryType == "string" {
			continue
		}

		rec, warns := parseBibEntry(entryType, body)
		warnings = append(warnings, warns...)
		records = append(records, rec)
	}

	var out strings.Builder
	for _, r := range records {
		writeRISRecord(&out, r)
	}
	return out.String(), records, warnings, nil
}

func parseBibEntry(entryType, body string) (Record, []string) {
	var warnings []string
	risType := bibTypeToRIS[entryType]
	if risType == "" {
		risType = "GEN"
	}

	// Split citation key from field list.
	commaIdx := strings.IndexByte(body, ',')
	citeKey := ""
	fieldsPart := ""
	if commaIdx >= 0 {
		citeKey = strings.TrimSpace(body[:commaIdx])
		fieldsPart = body[commaIdx+1:]
	} else {
		citeKey = strings.TrimSpace(body)
	}

	fields := parseBibFields(fieldsPart)
	rec := Record{
		Type:    risType,
		Title:   cleanBibValue(fields["title"]),
		Journal: cleanBibValue(firstNonEmpty(fields["journal"], fields["booktitle"], fields["publisher"])),
		Volume:  cleanBibValue(fields["volume"]),
		Issue:   cleanBibValue(firstNonEmpty(fields["number"], fields["issue"])),
		DOI:     NormalizeDOI(cleanBibValue(fields["doi"])),
		URL:     cleanBibValue(fields["url"]),
	}

	if rawYear := cleanBibValue(fields["year"]); rawYear != "" {
		if ym := reYear4.FindString(rawYear); ym != "" {
			rec.Year = ym
		} else {
			rec.Year = rawYear
		}
	}

	if rawPages := cleanBibValue(fields["pages"]); rawPages != "" {
		sp, ep := splitPages(rawPages)
		rec.StartPage = sp
		rec.EndPage = ep
	}

	if rawAuthors := fields["author"]; strings.TrimSpace(rawAuthors) != "" {
		for _, author := range splitBibAuthors(rawAuthors) {
			cleaned := cleanBibValue(author)
			if cleaned != "" {
				rec.Authors = append(rec.Authors, cleaned)
			}
		}
	}

	rec.Publisher = ClassifyDOI(rec.DOI)
	if rec.Title == "" {
		warnings = append(warnings, fmt.Sprintf("BibTeX entry %q missing title", citeKey))
	}
	return rec, warnings
}

func parseBibFields(s string) map[string]string {
	fields := make(map[string]string)
	i := 0
	n := len(s)
	for i < n {
		for i < n && (isSpace(s[i]) || s[i] == ',') {
			i++
		}
		if i >= n {
			break
		}
		keyStart := i
		for i < n && (isIdentChar(s[i]) || s[i] == '-' || s[i] == '_') {
			i++
		}
		key := strings.ToLower(strings.TrimSpace(s[keyStart:i]))
		for i < n && isSpace(s[i]) {
			i++
		}
		if i >= n || s[i] != '=' {
			// Skip until next comma to recover cleanly.
			for i < n && s[i] != ',' {
				i++
			}
			continue
		}
		i++ // skip '='
		for i < n && isSpace(s[i]) {
			i++
		}
		if i >= n {
			break
		}

		var val string
		switch s[i] {
		case '{':
			valStart := i + 1
			depth := 1
			i++
			for i < n && depth > 0 {
				switch s[i] {
				case '{':
					depth++
				case '}':
					depth--
				}
				i++
			}
			if depth == 0 {
				val = s[valStart : i-1]
			} else {
				val = s[valStart:]
			}
		case '"':
			valStart := i + 1
			depth := 0
			i++
			for i < n {
				if s[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if s[i] == '{' {
					depth++
				} else if s[i] == '}' && depth > 0 {
					depth--
				} else if s[i] == '"' && depth == 0 {
					break
				}
				i++
			}
			val = s[valStart:i]
			if i < n && s[i] == '"' {
				i++
			}
		default:
			valStart := i
			for i < n && s[i] != ',' && s[i] != '\n' && s[i] != '\r' {
				i++
			}
			val = strings.TrimSpace(s[valStart:i])
		}

		if key != "" {
			fields[key] = val
		}
	}
	return fields
}

// splitBibAuthors splits authors on top-level " and " outside braces so corporate
// authors wrapped in braces (e.g. "{Research and Development Group}") stay intact.
func splitBibAuthors(raw string) []string {
	var result []string
	var cur strings.Builder
	depth := 0
	i := 0
	n := len(raw)
	for i < n {
		ch := raw[i]
		if ch == '{' {
			depth++
			cur.WriteByte(ch)
			i++
			continue
		}
		if ch == '}' {
			if depth > 0 {
				depth--
			}
			cur.WriteByte(ch)
			i++
			continue
		}
		if depth == 0 && matchWordAnd(raw, i) {
			part := strings.TrimSpace(cur.String())
			if part != "" {
				result = append(result, part)
			}
			cur.Reset()
			// Skip whitespace + "and" + whitespace.
			for i < n && isSpace(raw[i]) {
				i++
			}
			i += 3
			for i < n && isSpace(raw[i]) {
				i++
			}
			continue
		}
		cur.WriteByte(ch)
		i++
	}
	if tail := strings.TrimSpace(cur.String()); tail != "" {
		result = append(result, tail)
	}
	return result
}

func matchWordAnd(s string, pos int) bool {
	if pos >= len(s) || !isSpace(s[pos]) {
		return false
	}
	i := pos
	for i < len(s) && isSpace(s[i]) {
		i++
	}
	if i+3 >= len(s) {
		return false
	}
	if !strings.EqualFold(s[i:i+3], "and") {
		return false
	}
	return isSpace(s[i+3])
}

func cleanBibValue(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.ReplaceAll(s, `\&`, "&")
	s = strings.ReplaceAll(s, `\%`, "%")
	s = strings.ReplaceAll(s, `\_`, "_")
	s = strings.ReplaceAll(s, "---", "-")
	s = strings.ReplaceAll(s, "--", "-")
	s = strings.ReplaceAll(s, "{", "")
	s = strings.ReplaceAll(s, "}", "")
	return strings.Join(strings.Fields(s), " ")
}

func splitPages(raw string) (string, string) {
	s := strings.ReplaceAll(raw, "\u2013", "-")
	s = strings.ReplaceAll(s, "\u2014", "-")
	s = strings.ReplaceAll(s, "--", "-")
	parts := strings.SplitN(s, "-", 2)
	sp := strings.TrimSpace(parts[0])
	ep := ""
	if len(parts) == 2 {
		ep = strings.TrimSpace(parts[1])
	}
	return sp, ep
}

func writeRISRecord(b *strings.Builder, r Record) {
	b.WriteString("TY  - " + r.Type + "\n")
	if r.Title != "" {
		b.WriteString("TI  - " + r.Title + "\n")
	}
	for _, au := range r.Authors {
		b.WriteString("AU  - " + au + "\n")
	}
	if r.Year != "" {
		b.WriteString("PY  - " + r.Year + "\n")
	}
	if r.Journal != "" {
		b.WriteString("JO  - " + r.Journal + "\n")
	}
	if r.Volume != "" {
		b.WriteString("VL  - " + r.Volume + "\n")
	}
	if r.Issue != "" {
		b.WriteString("IS  - " + r.Issue + "\n")
	}
	if r.StartPage != "" {
		b.WriteString("SP  - " + r.StartPage + "\n")
	}
	if r.EndPage != "" {
		b.WriteString("EP  - " + r.EndPage + "\n")
	}
	if r.DOI != "" {
		b.WriteString("DO  - " + r.DOI + "\n")
	}
	if r.URL != "" {
		b.WriteString("UR  - " + r.URL + "\n")
	}
	b.WriteString("ER  - \n\n")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func isIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}
