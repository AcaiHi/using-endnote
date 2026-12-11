package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCLIVersionAndHelp(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runCLI([]string{"--version"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "endnote-ctl") {
		t.Fatalf("unexpected version output: %q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runCLI([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected exit 0 for --help, got %d", code)
	}
	if !strings.Contains(out.String(), "inspect-ris") || !strings.Contains(out.String(), "bib2ris") {
		t.Fatalf("help output missing core commands: %q", out.String())
	}
}
