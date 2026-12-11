package pdf

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	// MinValidPDFBytes guards against truncated stubs or empty responses.
	MinValidPDFBytes = 1024
	maxProbeBytes    = 512 * 1024
)

var (
	pdfMagic      = []byte("%PDF-")
	rePageObj     = regexp.MustCompile(`/Type\s*/Page\b`)
	rePagesObj    = regexp.MustCompile(`/Type\s*/Pages\b`)
	pubKeywords   = []string{
		"elsevier",
		"sciencedirect",
		"springer",
		"wiley",
		"ieee",
		"informs",
		"acm",
		"taylor",
		"sage",
		"oxford",
		"mdpi",
		"nature",
	}
)

// PDFInfo describes one discovered PDF file and its validation metadata.
type PDFInfo struct {
	Path      string  `json:"path"`
	Name      string  `json:"name"`
	SizeBytes int64   `json:"size_bytes"`
	SizeKB    float64 `json:"size_kb"`
	ValidPDF  bool    `json:"valid_pdf"`
	Reason    string  `json:"reason,omitempty"`
	Pages     int     `json:"pages,omitempty"`
	Publisher string  `json:"publisher"`
}

// ScanSummary aggregates validation results for a PDF directory or EndNote library.
type ScanSummary struct {
	Root         string         `json:"root"`
	TotalFiles   int            `json:"total_files"`
	ValidCount   int            `json:"valid_count"`
	InvalidCount int            `json:"invalid_count"`
	Publishers   map[string]int `json:"publishers"`
	Files        []PDFInfo      `json:"files"`
}

// ResolvePDFRoot resolves a .enl file, .Data folder, or direct PDF folder into the PDF directory path.
func ResolvePDFRoot(target string) string {
	abs, err := filepath.Abs(target)
	if err != nil {
		abs = target
	}
	if strings.HasSuffix(strings.ToLower(abs), ".enl") {
		return filepath.Join(abs[:len(abs)-4]+".Data", "PDF")
	}
	sub := filepath.Join(abs, "PDF")
	if info, err := os.Stat(sub); err == nil && info.IsDir() {
		return sub
	}
	return abs
}

// IsValidPDF checks whether a file has >= 1024 bytes and starts with "%PDF-".
func IsValidPDF(path string) (bool, string, int64) {
	st, err := os.Stat(path)
	if err != nil {
		return false, fmt.Sprintf("stat error: %v", err), 0
	}
	if st.IsDir() {
		return false, "path is a directory", 0
	}
	if st.Size() < MinValidPDFBytes {
		return false, fmt.Sprintf("file too small (%d bytes < %d)", st.Size(), MinValidPDFBytes), st.Size()
	}
	fh, err := os.Open(path)
	if err != nil {
		return false, fmt.Sprintf("open error: %v", err), st.Size()
	}
	defer fh.Close()

	head := make([]byte, 32)
	n, err := fh.Read(head)
	if err != nil && err != io.EOF {
		return false, fmt.Sprintf("read error: %v", err), st.Size()
	}
	head = head[:n]
	if len(head) < len(pdfMagic) || !bytes.Equal(head[:len(pdfMagic)], pdfMagic) {
		trimmed := strings.ToLower(strings.TrimSpace(string(head)))
		if strings.HasPrefix(trimmed, "<html") || strings.HasPrefix(trimmed, "<!doctype") {
			return false, "missing %PDF- magic header (detected HTML response)", st.Size()
		}
		return false, "missing %PDF- magic header", st.Size()
	}
	return true, "", st.Size()
}

// InspectFile validates a single PDF and runs lightweight pure-Go page/publisher probing.
func InspectFile(path string) PDFInfo {
	valid, reason, size := IsValidPDF(path)
	info := PDFInfo{
		Path:      path,
		Name:      filepath.Base(path),
		SizeBytes: size,
		SizeKB:    math.Round((float64(size)/1024.0)*10) / 10,
		ValidPDF:  valid,
		Reason:    reason,
		Publisher: "unknown",
	}
	if !valid {
		return info
	}

	fh, err := os.Open(path)
	if err != nil {
		return info
	}
	defer fh.Close()

	buf := make([]byte, maxProbeBytes)
	n, _ := io.ReadFull(fh, buf)
	if n <= 0 {
		return info
	}
	sample := buf[:n]

	// Estimate page count via PDF page object markers (excluding /Type /Pages).
	pageMatches := len(rePageObj.FindAllIndex(sample, -1))
	pagesMatches := len(rePagesObj.FindAllIndex(sample, -1))
	if est := pageMatches - pagesMatches; est > 0 {
		info.Pages = est
	}

	low := strings.ToLower(string(sample))
	for _, kw := range pubKeywords {
		if strings.Contains(low, kw) {
			info.Publisher = kw
			break
		}
	}
	return info
}

// ScanDirectory recursively inspects all *.pdf files under target without launching EndNote.
func ScanDirectory(target string) (ScanSummary, error) {
	root := ResolvePDFRoot(target)
	st, err := os.Stat(root)
	if err != nil {
		return ScanSummary{Root: root, Publishers: map[string]int{}}, fmt.Errorf("PDF directory not found: %s", root)
	}
	if !st.IsDir() {
		return ScanSummary{Root: root, Publishers: map[string]int{}}, fmt.Errorf("PDF root is not a directory: %s", root)
	}

	var paths []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(d.Name()), ".pdf") {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return ScanSummary{Root: root, Publishers: map[string]int{}}, err
	}
	sort.Strings(paths)

	summary := ScanSummary{
		Root:       root,
		Publishers: make(map[string]int),
		Files:      make([]PDFInfo, 0, len(paths)),
	}
	for _, p := range paths {
		rec := InspectFile(p)
		summary.TotalFiles++
		if rec.ValidPDF {
			summary.ValidCount++
		} else {
			summary.InvalidCount++
		}
		summary.Publishers[rec.Publisher]++
		summary.Files = append(summary.Files, rec)
	}
	return summary, nil
}
