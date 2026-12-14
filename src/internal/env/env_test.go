package env

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverEndNotePriority(t *testing.T) {
	customExe := filepath.Join(t.TempDir(), "EndNote.exe")
	// 1. ENDNOTE_EXE takes highest priority when file exists.
	exe, src := DiscoverEndNote(
		func(k string) string {
			if k == "ENDNOTE_EXE" {
				return customExe
			}
			return ""
		},
		func(p string) bool {
			return p == customExe || p == DefaultEndNotePaths[0]
		},
	)
	if exe != customExe || src != "ENDNOTE_EXE" {
		t.Fatalf("expected ENDNOTE_EXE override, got (%q, %q)", exe, src)
	}

	// 2. Falls back to 64-bit Program Files EndNote 21 when ENDNOTE_EXE is invalid.
	target64 := DefaultEndNotePaths[3]
	exe, src = DiscoverEndNote(
		func(k string) string { return filepath.Join(t.TempDir(), "missing", "EndNote.exe") },
		func(p string) bool { return p == target64 },
	)
	if exe != target64 || src != "default" {
		t.Fatalf("expected fallback to %q, got (%q, %q)", target64, exe, src)
	}

	// 3. Returns empty when none exist.
	exe, src = DiscoverEndNote(
		func(string) string { return "" },
		func(string) bool { return false },
	)
	if exe != "" || src != "" {
		t.Fatalf("expected empty result, got (%q, %q)", exe, src)
	}
}

func TestParseTasklistCSV(t *testing.T) {
	sample := `"EndNote.exe","1234","Console","1","85,200 K"` + "\r\n" +
		`"EndNote.exe","5678","Console","1","42,100 K"` + "\r\n" +
		`INFO: No tasks are running which match the specified criteria.`
	pids := ParseTasklistCSV(sample)
	if len(pids) != 2 || pids[0] != "1234" || pids[1] != "5678" {
		t.Fatalf("unexpected PIDs: %v", pids)
	}
	if empty := ParseTasklistCSV("INFO: No tasks"); len(empty) != 0 {
		t.Fatalf("expected empty PIDs, got %v", empty)
	}
}

func TestResolveBridgePathAndDoctor(t *testing.T) {
	tmp := t.TempDir()
	fakeBridge := filepath.Join(tmp, "uia_bridge.py")
	_ = os.WriteFile(fakeBridge, []byte("# bridge\n"), 0o644)

	if got := ResolveBridgePath(fakeBridge); got != fakeBridge {
		t.Fatalf("ResolveBridgePath explicit = %q, want %q", got, fakeBridge)
	}

	t.Setenv("ENDNOTE_BRIDGE", fakeBridge)
	if got := ResolveBridgePath(""); got != fakeBridge {
		t.Fatalf("ResolveBridgePath via env = %q, want %q", got, fakeBridge)
	}

	rep := RunDoctor(fakeBridge)
	if rep.OS == "" || rep.Arch == "" || !rep.Tier0Ready {
		t.Fatalf("unexpected doctor report: %+v", rep)
	}

	// Missing explicit --bridge must not silently fall back to embedded.
	missingRep := RunDoctor(filepath.Join(tmp, "does-not-exist.py"))
	if missingRep.BridgeScript != "" {
		t.Fatalf("expected empty BridgeScript for missing explicit override, got %q", missingRep.BridgeScript)
	}

	// Without external bridge or adjacent scripts/, RunDoctor reports embedded bridge readiness.
	t.Setenv("ENDNOTE_BRIDGE", "")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	embeddedRep := RunDoctor("")
	if embeddedRep.BridgeScript != EmbeddedBridgeMarker {
		t.Fatalf("expected BridgeScript=%q when standalone, got %q", EmbeddedBridgeMarker, embeddedRep.BridgeScript)
	}
}
