package env

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// EmbeddedBridgeMarker indicates that endnote-ctl will extract its embedded uia_bridge.py on demand.
const EmbeddedBridgeMarker = "embedded"

// DefaultEndNotePaths lists the 4 standard Windows installation paths for EndNote 2025 / 21.
var DefaultEndNotePaths = []string{
	`C:\Program Files (x86)\EndNote 2025\EndNote.exe`,
	`C:\Program Files\EndNote 2025\EndNote.exe`,
	`C:\Program Files (x86)\EndNote 21\EndNote.exe`,
	`C:\Program Files\EndNote 21\EndNote.exe`,
}

// DoctorReport describes tiered environment readiness.
type DoctorReport struct {
	OS                 string   `json:"os"`
	Arch               string   `json:"arch"`
	Tier0Ready         bool     `json:"tier0_ready"`
	Tier1Ready         bool     `json:"tier1_ready"`
	EndNoteExe         string   `json:"endnote_exe,omitempty"`
	EndNoteSource      string   `json:"endnote_source,omitempty"`
	PythonPath         string   `json:"python_path,omitempty"`
	PythonVersion      string   `json:"python_version,omitempty"`
	PyWinAutoReady     bool     `json:"pywinauto_ready"`
	PyWinAutoVersion   string   `json:"pywinauto_version,omitempty"`
	PyMuPDFReady       bool     `json:"pymupdf_ready"`
	BridgeScript       string   `json:"bridge_script,omitempty"`
	RunningEndNotePIDs []string `json:"running_endnote_pids,omitempty"`
	Notes              []string `json:"notes,omitempty"`
}

// DiscoverEndNote checks ENDNOTE_EXE first and then the 4 standard EndNote installation paths.
func DiscoverEndNote(getenv func(string) string, fileExists func(string) bool) (string, string) {
	if getenv != nil {
		if p := strings.TrimSpace(getenv("ENDNOTE_EXE")); p != "" && fileExists(p) {
			return p, "ENDNOTE_EXE"
		}
	}
	for _, p := range DefaultEndNotePaths {
		if fileExists(p) {
			return p, "default"
		}
	}
	return "", ""
}

func defaultFileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// ResolveBridgePath locates scripts/uia_bridge.py relative to the CLI executable, env var, or cwd.
func ResolveBridgePath(explicit string) string {
	candidates := make([]string, 0, 5)
	if strings.TrimSpace(explicit) != "" {
		candidates = append(candidates, explicit)
	}
	if envPath := strings.TrimSpace(os.Getenv("ENDNOTE_BRIDGE")); envPath != "" {
		candidates = append(candidates, envPath)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "..", "scripts", "uia_bridge.py"),
			filepath.Join(exeDir, "scripts", "uia_bridge.py"),
		)
	}
	candidates = append(candidates, filepath.Join("scripts", "uia_bridge.py"))

	for _, c := range candidates {
		if defaultFileExists(c) {
			if abs, err := filepath.Abs(c); err == nil {
				return abs
			}
			return c
		}
	}
	return ""
}

// FindPython locates a usable Python 3 interpreter on PATH.
func FindPython() (string, string) {
	names := []string{"python", "python3"}
	if runtime.GOOS != "windows" {
		names = []string{"python3", "python"}
	}
	for _, name := range names {
		p, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		out, err := exec.Command(p, "--version").CombinedOutput()
		if err != nil {
			continue
		}
		ver := strings.TrimSpace(string(out))
		if strings.HasPrefix(ver, "Python 3") {
			return p, ver
		}
	}
	return "", ""
}

func probePythonPackage(pythonPath, pkg string) (bool, string) {
	if pythonPath == "" {
		return false, ""
	}
	code := "import " + pkg + "; print(getattr(" + pkg + ", '__version__', 'installed'))"
	out, err := exec.Command(pythonPath, "-c", code).Output()
	if err != nil {
		return false, ""
	}
	return true, strings.TrimSpace(string(out))
}

// RunDoctor inspects Tier 0 (cross-platform pure Go) and Tier 1 (Windows EndNote UIA) readiness.
func RunDoctor(bridgeHint string) DoctorReport {
	report := DoctorReport{
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		Tier0Ready: true,
	}

	explicitBridge := strings.TrimSpace(bridgeHint)
	if explicitBridge != "" {
		if defaultFileExists(explicitBridge) {
			if abs, err := filepath.Abs(explicitBridge); err == nil {
				report.BridgeScript = abs
			} else {
				report.BridgeScript = explicitBridge
			}
		}
	} else {
		report.BridgeScript = ResolveBridgePath("")
		if report.BridgeScript == "" {
			report.BridgeScript = EmbeddedBridgeMarker
		}
	}
	report.PythonPath, report.PythonVersion = FindPython()

	if runtime.GOOS != "windows" {
		report.Notes = append(report.Notes,
			"Non-Windows OS detected: Tier 0 commands (inspect-ris, bib2ris, list-pdfs, diff, run --dry-run) are fully available; Tier 1 live EndNote GUI automation requires Windows.",
		)
		return report
	}

	report.EndNoteExe, report.EndNoteSource = DiscoverEndNote(os.Getenv, defaultFileExists)
	if report.EndNoteExe == "" {
		report.Notes = append(report.Notes, "EndNote executable not found in ENDNOTE_EXE or default EndNote 2025/21 paths.")
	}

	if report.PythonPath == "" {
		report.Notes = append(report.Notes, "Python 3 not found on PATH (required only for Windows UIA bridge).")
	} else {
		report.PyWinAutoReady, report.PyWinAutoVersion = probePythonPackage(report.PythonPath, "pywinauto")
		if !report.PyWinAutoReady {
			report.Notes = append(report.Notes, "pywinauto not installed. Run: python -m pip install --user pywinauto")
		}
		report.PyMuPDFReady, _ = probePythonPackage(report.PythonPath, "pymupdf")
	}

	if report.BridgeScript == "" {
		report.Notes = append(report.Notes, "Explicit --bridge script not found; omit --bridge to use the embedded UIA bridge.")
	}

	report.RunningEndNotePIDs = FindRunningEndNotePIDs()
	if len(report.RunningEndNotePIDs) > 0 {
		report.Notes = append(report.Notes, "EndNote.exe is currently running; close it before running Find Full Text to avoid interfering with open libraries.")
	}

	report.Tier1Ready = report.EndNoteExe != "" && report.PythonPath != "" && report.PyWinAutoReady && report.BridgeScript != ""
	return report
}
