package doctor_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
)

type primaryProbe struct {
	*script
	labels []string
	def    int
}

func (p *primaryProbe) Select(q string, opts []string, def int) (int, error) {
	if strings.Contains(q, choosePrimary) && p.labels == nil {
		p.labels, p.def = opts, def
	}
	return p.script.Select(q, opts, def)
}

func probePrimary(t *testing.T, prepare func(home string)) *primaryProbe {
	t.Helper()
	env := fixtureHome(t)
	if err := os.MkdirAll(filepath.Join(env.Home, ".gemini", "antigravity"), 0o700); err != nil {
		t.Fatal(err)
	}
	prepare(env.Home)
	p := &primaryProbe{script: &script{}}
	run(t, env, p, doctor.Options{DryRun: true})
	if p.labels == nil {
		t.Fatal("primary question not asked")
	}
	return p
}

func label(labels []string, agent string) string {
	for _, l := range labels {
		if strings.HasPrefix(l, agent+doctor.DetailSep) {
			return l
		}
	}
	return ""
}

func TestPrimaryDefaultCountsOwnItems(t *testing.T) {
	t.Run("shared file does not count", func(t *testing.T) {
		var rules strings.Builder
		for _, name := range []string{"One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine"} {
			fmt.Fprintf(&rules, "## %s\n\nRule %s.\n\n", name, name)
		}
		p := probePrimary(t, func(home string) {
			write(t, filepath.Join(home, "notes", "gemini.md"), rules.String())
		})
		if got := p.labels[p.def]; !strings.HasPrefix(got, "Gemini CLI"+doctor.DetailSep) {
			t.Errorf("default %q in %v", got, p.labels)
		}
		if got := label(p.labels, "Antigravity"); got != "Antigravity"+doctor.DetailSep+"0 items" {
			t.Errorf("Antigravity label %q", got)
		}
		if got := label(p.labels, "Gemini CLI"); got != "Gemini CLI"+doctor.DetailSep+"9 items" {
			t.Errorf("Gemini CLI label %q", got)
		}
	})
	t.Run("one item is singular", func(t *testing.T) {
		p := probePrimary(t, func(string) {})
		if got := label(p.labels, "Gemini CLI"); got != "Gemini CLI"+doctor.DetailSep+"1 item" {
			t.Errorf("Gemini CLI label %q in %q", got, p.labels)
		}
	})
	t.Run("ties follow the tool order", func(t *testing.T) {
		p := probePrimary(t, func(home string) {
			for _, dir := range []string{".claude", ".codex", ".gemini"} {
				if err := os.RemoveAll(filepath.Join(home, dir)); err != nil {
					t.Fatal(err)
				}
			}
			for _, dir := range []string{".claude", ".codex", ".gemini/antigravity"} {
				if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
					t.Fatal(err)
				}
			}
		})
		if got := p.labels[p.def]; got != "Claude Code"+doctor.DetailSep+"0 items" {
			t.Errorf("default %q in %v", got, p.labels)
		}
	})
}
