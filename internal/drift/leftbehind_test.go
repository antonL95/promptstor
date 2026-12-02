package drift_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/managed"
)

func TestDriftReportsSectionLeftInARulesFileManagedElsewhere(t *testing.T) {
	for _, name := range []string{"symlinked", "external"} {
		t.Run(name, func(t *testing.T) {
			env := home(t)
			e := newEngine(env, adapter.ClaudeCode)
			mustSync(t, e, "")
			rules := at(env, ".claude/CLAUDE.md")
			real := rules
			if name == "symlinked" {
				real = filepath.Join(t.TempDir(), "CLAUDE.md")
				if err := os.Rename(rules, real); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(real, rules); err != nil {
					t.Fatal(err)
				}
			} else {
				e.Config.External = []string{rules}
			}

			r := mustCheck(t, e, "")

			left := ofKind(r.Findings, drift.KindLeftBehind)
			if len(left) != 1 || left[0].Path != rules || left[0].Tool != adapter.ClaudeCode || left[0].Item != ruleID {
				t.Errorf("left behind:\n%s", dump(r.Findings))
			}
			if r.Clean() {
				t.Errorf("a section left behind keeps the report clean:\n%s", dump(r.Findings))
			}

			cleaned, err := managed.RemoveSection([]byte(readFile(t, real)))
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, real, string(cleaned))

			r = mustCheck(t, e, "")

			if left := ofKind(r.Findings, drift.KindLeftBehind); len(left) != 0 {
				t.Errorf("still left behind after removing the section:\n%s", dump(r.Findings))
			}
		})
	}
}
