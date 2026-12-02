package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/testenv"
)

var readyActions = []string{"Sync", "Show the diffs", "Cancel"}

func readyToSync() doctor.SyncView {
	return doctor.SyncView{Files: []doctor.SyncFile{
		{Agent: "Claude Code", Dir: "~/.claude/", Name: "CLAUDE.md", Change: "1 rule updated"},
		{Agent: "Codex", Dir: "~/.codex/", Name: "AGENTS.md", Change: "1 rule updated"},
		{Agent: "Codex", Dir: "~/.codex/", Name: "config.toml", Change: "1 MCP server added"},
	}}
}

func syncedAll() doctor.SyncedView {
	return doctor.SyncedView{Count: 3, AllInSync: true, Snapshot: "20261130T154200Z-1a2b"}
}

func TestSyncedShowsItsNotes(t *testing.T) {
	p, out := sized(t, 80, 40, map[string]string{"NO_COLOR": "1"})
	v := syncedAll()
	v.Notes = []string{"Note: " + doctor.NoteCodexHooks + "."}

	p.Synced(v)

	if !strings.Contains(ansi.Strip(out.String()), "\n  Note: "+doctor.NoteCodexHooks+".\n") {
		t.Errorf("no note:\n%s", out.String())
	}
}

func readyFrame(t *testing.T, p *Prompter, v doctor.SyncView) string {
	t.Helper()
	at := 0
	s, _ := p.readyScreen(v, readyActions, &at)
	s.Init()
	cols, rows := p.size()
	s.Update(tea.WindowSizeMsg{Width: cols, Height: rows})
	return s.View().Content
}

func TestSyncGolden(t *testing.T) {
	cases := map[string]func(*testing.T, *Prompter, *watched) string{
		"ready": func(t *testing.T, p *Prompter, _ *watched) string { return readyFrame(t, p, readyToSync()) + "\n" },
		"synced": func(_ *testing.T, p *Prompter, out *watched) string {
			p.Synced(syncedAll())
			return out.String()
		},
	}
	for name, show := range cases {
		for _, width := range []int{80, 120} {
			t.Run(fmt.Sprintf("%s %d", name, width), func(t *testing.T) {
				p, out := sized(t, width, 40, map[string]string{"NO_COLOR": "1"})

				shown := ansi.Strip(show(t, p, out))

				fitsWidth(t, shown, width-1)
				testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("%s-%d.txt", name, width)), []byte(shown))
			})
			t.Run(fmt.Sprintf("%s %d ansi", name, width), func(t *testing.T) {
				p, out := sized(t, width, 40, map[string]string{"COLORFGBG": "15;0"})
				p.profile = colorprofile.TrueColor

				shown := show(t, p, out)

				testenv.Golden(t, filepath.Join("testdata", "golden", fmt.Sprintf("%s-%d-ansi.txt", name, width)), []byte(shown))
			})
		}
	}
}

func TestSyncColoursWhatMatters(t *testing.T) {
	p, out := sized(t, 80, 40, map[string]string{"COLORFGBG": "15;0"})
	p.profile = colorprofile.TrueColor
	st := p.styles()
	plain := lipgloss.NewStyle()

	view := readyFrame(t, p, readyToSync())
	p.Synced(syncedAll())

	for what, want := range map[string]string{
		"the title":      plain.Bold(true).Render("Ready to sync 3 files"),
		"the dim folder": st.gray.Render("~/.claude/"),
		"the change":     plain.Foreground(st.green).Render("1 MCP server added"),
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %s:\n%s", what, view)
		}
	}
	if !strings.Contains(out.String(), pill("UNDO", st.gray.GetForeground())) {
		t.Errorf("no UNDO pill:\n%s", out.String())
	}
}

func TestSyncedClaimsOnlyWhatTheViewSays(t *testing.T) {
	p, out := sized(t, 80, 40, map[string]string{"NO_COLOR": "1"})

	p.Synced(doctor.SyncedView{Count: 1})

	shown := ansi.Strip(out.String())
	if !strings.Contains(shown, "✓ Synced 1 file.") || strings.Contains(shown, "matches the library") || strings.Contains(shown, "UNDO") {
		t.Errorf("shown:\n%s", shown)
	}
}

func longReady(files int) doctor.SyncView {
	var v doctor.SyncView
	for i := range files {
		v.Files = append(v.Files, doctor.SyncFile{Agent: "Claude Code", Dir: "~/.claude/skills/a-rather-long-skill-folder-name/references/", Name: fmt.Sprintf("file-%02d.md", i), Change: "1 skill updated"})
	}
	return v
}

func TestReadyFitsEightyByTwentyFour(t *testing.T) {
	for name, files := range map[string]int{"a few long paths": 3, "more rows than the screen": 30} {
		t.Run(name, func(t *testing.T) {
			p, _ := sized(t, 80, 24, nil)

			view := ansi.Strip(readyFrame(t, p, longReady(files)))

			if got := len(lines(view)); got > 23 {
				t.Errorf("%d rows, want at most 23:\n%s", got, view)
			}
			fitsWidth(t, view, 79)
			for _, want := range []string{"Sync", "Show the diffs", "Cancel"} {
				if !strings.Contains(view, want) {
					t.Errorf("view lacks %q:\n%s", want, view)
				}
			}
		})
	}
}

func TestWhatTheReadyScreenCannotHoldStaysInTheScrollback(t *testing.T) {
	p, out := sized(t, 80, 24, map[string]string{"NO_COLOR": "1"}, enter)

	if _, err := p.Ready(longReady(30), readyActions, 0); err != nil {
		t.Fatal(err)
	}

	if shown := ansi.Strip(out.String()); !strings.Contains(shown, "file-00.md") || !strings.Contains(shown, "file-29.md") {
		t.Errorf("files were never shown:\n%s", shown)
	}
}

func TestReadyWrapsPathsOnANarrowTerminal(t *testing.T) {
	p, _ := sized(t, 50, 40, nil)

	view := ansi.Strip(readyFrame(t, p, longReady(2)))

	fitsWidth(t, view, 49)
	joined := strings.NewReplacer(" ", "", "\n", "", "│", "").Replace(view)
	if !strings.Contains(joined, "file-01.md") {
		t.Errorf("a file name is lost:\n%s", view)
	}
}

func TestReadyAnswersAndCancels(t *testing.T) {
	p, out := sized(t, 80, 40, nil, enter)
	got, err := p.Ready(readyToSync(), readyActions, 1)
	if err != nil || got != 1 {
		t.Fatalf("Ready = %d, %v; want 1", got, err)
	}
	if !strings.HasSuffix(ansi.Strip(out.String()), "✓ Ready to sync 3 files  Show the diffs\n") {
		t.Errorf("output ends with %q", tail(out.String()))
	}
	for name, press := range map[string]string{"ctrl c": ctrlC, "esc": esc} {
		t.Run(name, func(t *testing.T) {
			p, _ := sized(t, 80, 40, nil, press)

			if _, err := p.Ready(readyToSync(), readyActions, 0); !errors.Is(err, doctor.ErrCancelled) {
				t.Fatalf("err = %v; want ErrCancelled", err)
			}
		})
	}
}

func TestSyncTextCannotControlTheTerminal(t *testing.T) {
	p, out := sized(t, 80, 40, nil, enter)
	hostile := "x\x1b]0;owned\x07"

	if _, err := p.Ready(doctor.SyncView{Files: []doctor.SyncFile{{Agent: hostile, Dir: hostile, Name: hostile, Change: hostile}}}, readyActions, 0); err != nil {
		t.Fatal(err)
	}
	p.Synced(doctor.SyncedView{Count: 1, Snapshot: hostile, Notes: []string{hostile}})

	if strings.Contains(out.String(), "\x1b]0;") || strings.Contains(out.String(), "\x07") {
		t.Errorf("output carries a control sequence: %q", out.String())
	}
}
