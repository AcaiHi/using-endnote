package bridge

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"

	"github.com/AcaiHi/using-endnote/internal/env"
)

// RunOptions configures a Windows EndNote 2025 UIA automation invocation.
type RunOptions struct {
	RISFiles   []string
	Library    string
	OutDir     string
	TimeoutSec int
	Overwrite  bool
	KeepOpen   bool
	BridgePath string
	Stdout     io.Writer
	Stderr     io.Writer
}

// BuildArgs builds the argument slice passed to scripts/uia_bridge.py.
func BuildArgs(bridgeScript, endnoteExe string, opts RunOptions) []string {
	args := []string{
		bridgeScript,
		"--endnote-exe", endnoteExe,
		"--library", opts.Library,
		"--timeout", strconv.Itoa(opts.TimeoutSec),
	}
	if opts.OutDir != "" {
		args = append(args, "--out-dir", opts.OutDir)
	}
	if opts.Overwrite {
		args = append(args, "--overwrite")
	}
	if opts.KeepOpen {
		args = append(args, "--keep-open")
	}
	args = append(args, opts.RISFiles...)
	return args
}

// Run executes the minimal pywinauto UIA bridge on Windows.
func Run(opts RunOptions) error {
	if runtime.GOOS != "windows" {
		return fmt.Errorf("live EndNote desktop automation requires Windows (current OS: %s). Use --dry-run, inspect-ris, bib2ris, list-pdfs, or diff on this platform", runtime.GOOS)
	}

	doc := env.RunDoctor(opts.BridgePath)
	if doc.EndNoteExe == "" {
		return fmt.Errorf("EndNote executable not found (checked ENDNOTE_EXE and 4 default paths)")
	}
	if doc.PythonPath == "" {
		return fmt.Errorf("Python 3 interpreter not found on PATH")
	}
	if !doc.PyWinAutoReady {
		return fmt.Errorf("pywinauto is not installed; run: python -m pip install --user pywinauto")
	}
	if doc.BridgeScript == "" {
		return fmt.Errorf("scripts/uia_bridge.py not found; pass --bridge or set ENDNOTE_BRIDGE")
	}
	if len(doc.RunningEndNotePIDs) > 0 {
		return fmt.Errorf("EndNote.exe is already running (PIDs: %v); close it first so your open library is not disturbed", doc.RunningEndNotePIDs)
	}

	args := BuildArgs(doc.BridgeScript, doc.EndNoteExe, opts)
	cmd := exec.Command(doc.PythonPath, args...)
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8")
	if opts.Stdout != nil {
		cmd.Stdout = opts.Stdout
	} else {
		cmd.Stdout = os.Stdout
	}
	if opts.Stderr != nil {
		cmd.Stderr = opts.Stderr
	} else {
		cmd.Stderr = os.Stderr
	}

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("uia_bridge failed: %w", err)
	}
	return nil
}
