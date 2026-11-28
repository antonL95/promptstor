package doctor_test

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/library"
)

func TestFirstRunAsksWhereASingleToolRuleGoes(t *testing.T) {
	cases := map[string]struct {
		reply       string
		inLibrary   bool
		targets     []string
		inClaudeMD  bool
		inCodexFile bool
	}{
		"share":     {reply: "share with all selected tools", inLibrary: true, inClaudeMD: true, inCodexFile: true},
		"keep only": {reply: "keep only in codex", inLibrary: true, targets: []string{"codex"}, inCodexFile: true},
		"skip":      {reply: "skip", inCodexFile: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			env := fixtureHome(t)

			_, s := firstRun(t, env, answer{pulledCommits, c.reply})

			if !s.wasAsked(pulledCommits) {
				t.Fatalf("never asked about Commits: %v", s.asked)
			}
			if s.wasAsked(`Pull rule "Commits"`) {
				t.Errorf("also asked the pull question: %v", s.asked)
			}
			if s.wasAsked(`Rule "Testing"`) || s.wasAsked(`Rule "Style"`) || s.wasAsked(`Rule "Code review"`) {
				t.Errorf("asked about rules that several tools hold: %v", s.asked)
			}
			it, found := libraryItem(t, env, library.KindRule, "Commits")
			if found != c.inLibrary {
				t.Fatalf("Commits in library = %v, want %v", found, c.inLibrary)
			}
			if found && !slices.Equal(it.Targets.Include, c.targets) {
				t.Errorf("targets %v, want %v", it.Targets.Include, c.targets)
			}
			if got := strings.Contains(read(t, claudeMD(env)), "imperative mood"); got != c.inClaudeMD {
				t.Errorf("Commits in CLAUDE.md = %v, want %v", got, c.inClaudeMD)
			}
			if got := strings.Contains(read(t, codexMD(env)), "imperative mood"); got != c.inCodexFile {
				t.Errorf("Commits in codex AGENTS.md = %v, want %v", got, c.inCodexFile)
			}
		})
	}
}

func TestFirstRunWithYesKeepsASingleToolRuleInItsTool(t *testing.T) {
	env := fixtureHome(t)
	p := doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true)

	run(t, env, p, doctor.Options{})

	commits, found := libraryItem(t, env, library.KindRule, "Commits")
	if !found || !slices.Equal(commits.Targets.Include, []string{"codex"}) {
		t.Errorf("Commits %v targets %v, want only codex", found, commits.Targets.Include)
	}
	if strings.Contains(read(t, claudeMD(env)), "imperative mood") {
		t.Error("a codex only rule was shared with claude-code under --yes")
	}
	shared, found := libraryItem(t, env, library.KindRule, "Testing")
	if !found || len(shared.Targets.Include) != 0 {
		t.Errorf("Testing %v targets %v, want shared", found, shared.Targets.Include)
	}
}
