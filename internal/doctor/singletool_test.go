package doctor_test

import (
	"io"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/library"
)

func TestFirstRunSharesASingleToolRuleWithEveryAgent(t *testing.T) {
	for name, p := range map[string]func() doctor.Prompter{
		"answers": func() doctor.Prompter { return &script{answers: []answer{{applyChanges, "Apply"}}} },
		"yes":     func() doctor.Prompter { return doctor.LinePrompter(strings.NewReader(""), io.Discard, false, true) },
	} {
		t.Run(name, func(t *testing.T) {
			env := fixtureHome(t)

			run(t, env, p(), doctor.Options{Yes: name == "yes"})

			commits, found := libraryItem(t, env, library.KindRule, "Commits")
			if !found || len(commits.Targets.Include) != 0 || len(commits.Targets.Exclude) != 0 {
				t.Errorf("Commits %v targets %+v, want every agent", found, commits.Targets)
			}
			for path, doc := range map[string]string{claudeMD(env): read(t, claudeMD(env)), codexMD(env): read(t, codexMD(env))} {
				if n := strings.Count(doc, "imperative mood"); n != 1 {
					t.Errorf("Commits appears %d times in %s:\n%s", n, path, doc)
				}
			}
		})
	}
}
