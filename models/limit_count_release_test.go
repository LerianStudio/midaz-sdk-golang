package models

import (
	"os"
	"strings"
	"testing"
)

// Count limits first ship in Midaz v4.8.0-beta.74; v4.8.0-rc.1 does not carry
// them (its server drops countPer). No line that documents them may claim
// plain "4.8.0 and later".
func TestCountLimitDocsDoNotClaimPlain480(t *testing.T) {
	files := []string{
		"../README.md", "../docs/README.md", "../docs/mapping/external_apis.md",
		"../docs/errors.md", "../pkg/errors/tracer_codes.go", "limit.go",
	}
	markers := []string{"countPer", "CountPer", "intervalMinutes", "INTERVAL", "0618", "0619"}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(raw), "\n")
		for i, l := range lines {
			if !strings.Contains(l, "4.8.0 and later") {
				continue
			}
			window := l
			for j := i - 1; j >= max(0, i-2) && strings.TrimSpace(lines[j]) != ""; j-- {
				window += "\n" + lines[j]
			}
			for _, m := range markers {
				if strings.Contains(window, m) {
					t.Errorf("%s:%d claims count limits in plain 4.8.0 and later", f, i+1)
					break
				}
			}
		}
	}
}
