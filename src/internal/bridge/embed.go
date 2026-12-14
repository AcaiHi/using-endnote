package bridge

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AcaiHi/using-endnote/internal/env"
)

//go:embed assets/uia_bridge.py
var embeddedUIABridge []byte

// EmbeddedScript returns a copy of the embedded minimal Windows UIA bridge script.
func EmbeddedScript() []byte {
	out := make([]byte, len(embeddedUIABridge))
	copy(out, embeddedUIABridge)
	return out
}

// Materialize returns the path to uia_bridge.py and a cleanup function.
// Precedence:
//  1. explicit path (--bridge): must exist on disk, fails fast otherwise.
//  2. disk override via ENDNOTE_BRIDGE or adjacent scripts/uia_bridge.py.
//  3. embedded fallback extracted into a temporary directory and cleaned up on exit.
func Materialize(explicit string) (string, func(), error) {
	return materialize(explicit, env.ResolveBridgePath)
}

func materialize(explicit string, resolver func(string) string) (string, func(), error) {
	noop := func() {}
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		st, err := os.Stat(explicit)
		if err != nil || st.IsDir() {
			return "", noop, fmt.Errorf("explicit bridge script not found: %s", explicit)
		}
		if abs, err := filepath.Abs(explicit); err == nil {
			return abs, noop, nil
		}
		return explicit, noop, nil
	}

	if resolver != nil {
		if diskPath := resolver(""); diskPath != "" {
			return diskPath, noop, nil
		}
	}

	if len(embeddedUIABridge) == 0 {
		return "", noop, fmt.Errorf("embedded uia_bridge.py is empty; pass --bridge or set ENDNOTE_BRIDGE")
	}

	tmpDir, err := os.MkdirTemp("", "endnote-bridge-*")
	if err != nil {
		return "", noop, fmt.Errorf("create temp dir for embedded uia_bridge.py: %w", err)
	}
	scriptPath := filepath.Join(tmpDir, "uia_bridge.py")
	if err := os.WriteFile(scriptPath, embeddedUIABridge, 0o600); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", noop, fmt.Errorf("extract embedded uia_bridge.py: %w", err)
	}
	cleanup := func() {
		_ = os.RemoveAll(tmpDir)
	}
	return scriptPath, cleanup, nil
}
