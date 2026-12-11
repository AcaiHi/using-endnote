//go:build !windows

package env

import "strings"

// FindRunningEndNotePIDs is a no-op on non-Windows platforms where EndNote Windows UIA is unavailable.
func FindRunningEndNotePIDs() []string {
	return nil
}

// ParseTasklistCSV extracts PIDs from Windows `tasklist /FO CSV /NH` output (kept cross-platform for unit testing).
func ParseTasklistCSV(raw string) []string {
	var pids []string
	for _, line := range strings.Split(raw, "\n") {
		if !strings.Contains(line, "EndNote.exe") {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) >= 2 {
			pid := strings.Trim(strings.TrimSpace(parts[1]), `"`)
			if pid != "" {
				pids = append(pids, pid)
			}
		}
	}
	return pids
}
