package bridge

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBuildArgs(t *testing.T) {
	got := BuildArgs(
		"/path/uia_bridge.py",
		`C:\Program Files (x86)\EndNote 2025\EndNote.exe`,
		RunOptions{
			RISFiles:   []string{"a.ris", "b.ris"},
			Library:    "batch.enl",
			OutDir:     "fulltext",
			TimeoutSec: 240,
			Overwrite:  true,
			KeepOpen:   true,
		},
	)
	want := []string{
		"/path/uia_bridge.py",
		"--endnote-exe", `C:\Program Files (x86)\EndNote 2025\EndNote.exe`,
		"--library", "batch.enl",
		"--timeout", "240",
		"--out-dir", "fulltext",
		"--overwrite",
		"--keep-open",
		"a.ris",
		"b.ris",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("BuildArgs mismatch:\ngot:  %#v\nwant: %#v", got, want)
	}
}

func TestEmbeddedBridgeMatchesRepoScript(t *testing.T) {
	embedded := EmbeddedScript()
	if len(embedded) == 0 {
		t.Fatal("expected non-empty embedded uia_bridge.py")
	}
	if !strings.Contains(string(embedded), "pywinauto") {
		t.Fatal("embedded uia_bridge.py does not look like the EndNote UIA bridge")
	}

	repoScript := filepath.Join("..", "..", "..", "scripts", "uia_bridge.py")
	diskBytes, err := os.ReadFile(repoScript)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatalf("read repo script: %v", err)
	}
	// Normalize CRLF/LF so git autocrlf differences never cause spurious mismatch.
	normEmbedded := bytes.ReplaceAll(embedded, []byte("\r\n"), []byte("\n"))
	normDisk := bytes.ReplaceAll(diskBytes, []byte("\r\n"), []byte("\n"))
	if !bytes.Equal(normEmbedded, normDisk) {
		t.Fatalf("embedded assets/uia_bridge.py drifted from scripts/uia_bridge.py; keep them synchronized")
	}
}

func TestMaterializeEmbeddedFallbackAndCleanup(t *testing.T) {
	path, cleanup, err := materialize("", func(string) string { return "" })
	if err != nil {
		t.Fatalf("materialize embedded fallback failed: %v", err)
	}
	if filepath.Base(path) != "uia_bridge.py" {
		t.Fatalf("unexpected extracted script name: %q", path)
	}
	extracted, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read extracted script: %v", err)
	}
	if !bytes.Equal(extracted, EmbeddedScript()) {
		t.Fatal("extracted script bytes do not match embedded script")
	}

	tmpDir := filepath.Dir(path)
	cleanup()

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected cleanup to remove extracted script %q, stat err=%v", path, err)
	}
	if _, err := os.Stat(tmpDir); !os.IsNotExist(err) {
		t.Fatalf("expected cleanup to remove temp dir %q, stat err=%v", tmpDir, err)
	}
}

func TestMaterializeOverridePrecedence(t *testing.T) {
	dir := t.TempDir()
	external := filepath.Join(dir, "custom_bridge.py")
	if err := os.WriteFile(external, []byte("# custom override\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Explicit override takes priority and must not be deleted by cleanup.
	got, cleanup, err := materialize(external, func(string) string { return "" })
	if err != nil || got != external {
		t.Fatalf("explicit override failed: got=%q err=%v", got, err)
	}
	cleanup()
	if _, err := os.Stat(external); err != nil {
		t.Fatalf("cleanup must not delete external explicit script: %v", err)
	}

	// Missing explicit override must fail fast instead of silently falling back.
	if _, _, err := materialize(filepath.Join(dir, "missing.py"), func(string) string { return "" }); err == nil {
		t.Fatal("expected error for missing explicit override")
	}

	// Disk override from resolver takes priority over embedded and must not be deleted.
	got, cleanup, err = materialize("", func(string) string { return external })
	if err != nil || got != external {
		t.Fatalf("disk override failed: got=%q err=%v", got, err)
	}
	cleanup()
	if _, err := os.Stat(external); err != nil {
		t.Fatalf("cleanup must not delete disk override script: %v", err)
	}
}
