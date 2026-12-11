//go:build windows

package env

import (
	"os/exec"
	"strings"
)

// FindRunningEndNotePIDs returns PID strings for any currently running EndNote.exe processes.
func FindRunningEndNotePIDs() []string {
	out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq EndNote.exe", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return nil
	}
	return ParseTasklistCSV(string(out))
}

// ParseTasklistCSV extracts PIDs from Windows `tasklist /FO CSV /NH` output.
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
