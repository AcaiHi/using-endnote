package bridge

import (
	"reflect"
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
