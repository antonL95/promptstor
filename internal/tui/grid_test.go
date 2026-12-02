package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/testenv"
)

type cell = doctor.GridCell

const testLead = "Every agent gets everything shared. Where two disagree, Claude Code's version is used."

func sixAgentView() doctor.SummaryView {
	return doctor.SummaryView{
		Title: "Here is what PromptStor will do",
		Lead:  testLead,
		Grid: doctor.AgentGrid{
			Agents: []string{"Claude Code", "Codex", "Gemini CLI", "opencode", "Antigravity", "Cursor"},
			Kinds: []doctor.GridRow{
				{Label: "Rules", Cells: []cell{{Has: 16, Gains: 3}, {Has: 3, Gains: 16}, {Gains: 19}, {Gains: 19}, {Has: 2, Gains: 17}, {Gains: 19}}},
				{Label: "Skills", Cells: []cell{{Has: 14, Gains: 2}, {Gains: 16}, {Has: 2, Gains: 14}, {Gains: 16}, {Gains: 16}, {Gains: 16}}},
				{Label: "Denies", Cells: []cell{{Has: 1}, {Cannot: 1}, {Partly: 1}, {Gains: 1}, {Partly: 1}, {Cannot: 1}}},
				{Label: "MCP servers", Kept: true, Cells: []cell{{Has: 5}, {Has: 3}, {}, {}, {}, {}}},
			},
		},
		Gains: []string{
			"Claude Code  gains 3 rules, 2 skills",
			"Codex        gains 16 rules, 16 skills; cannot take 1 deny",
			"Gemini CLI   gains 19 rules, 14 skills, 1 deny; takes 1 deny only partly",
			"opencode     gains 19 rules, 16 skills, 1 deny",
			"Antigravity  gains 17 rules, 16 skills, 1 deny; takes 1 deny only partly",
			"Cursor       gains 19 rules, 16 skills; cannot take 1 deny",
		},
		Rows: []doctor.SummaryRow{
			{Group: doctor.GroupDifferent, Value: "2 items, Claude Code's version replaces the others"},
		},
		Also: []string{"Everything is backed up first. Undo with one command."},
	}
}

func drawnSummary(t *testing.T, cols int, v doctor.SummaryView) string {
	t.Helper()
	p, _ := sized(t, cols, 60, nil)
	return ansi.Strip(p.renderSummary(v, summaryLayout{}))
}

func rowStartingWith(view, label string) bool {
	for _, line := range lines(view) {
		if strings.HasPrefix(line, "│ "+label+" ") {
			return true
		}
	}
	return false
}

func TestSummaryGridPutsAgentsAcrossWhenTheyFit(t *testing.T) {
	view := drawnSummary(t, 80, maintainerView())

	for _, kind := range []string{"Rules", "Skills", "Denies", "Permissions", "MCP servers", "Hooks"} {
		if !rowStartingWith(view, kind) {
			t.Errorf("no row for %s:\n%s", kind, view)
		}
	}
	if !strings.Contains(view, "│ Claude Code │ Codex") {
		t.Errorf("agents are not the header:\n%s", view)
	}
	fitsWidth(t, view, 79)
}

func TestSummaryGridFlipsWhenTooWide(t *testing.T) {
	view := drawnSummary(t, 80, sixAgentView())

	fitsWidth(t, view, 79)
	for _, agent := range sixAgentView().Grid.Agents {
		if !rowStartingWith(view, agent) {
			t.Errorf("no row for %s:\n%s", agent, view)
		}
	}
	if rowStartingWith(view, "Rules") {
		t.Errorf("kinds are still rows:\n%s", view)
	}
	if !strings.Contains(view, "│ Rules ") || strings.Contains(view, "gains 3 rules") {
		t.Errorf("kinds are not the header:\n%s", view)
	}
}

func sixAgentSixKindView() doctor.SummaryView {
	v := sixAgentView()
	kinds := v.Grid.Kinds
	permissions := doctor.GridRow{Label: "Permissions", Kept: true, Cells: []cell{{Has: 1}, {}, {}, {}, {}, {}}}
	hooks := doctor.GridRow{Label: "Hooks", Kept: true, Cells: []cell{{Has: 3}, {}, {}, {}, {}, {}}}
	v.Grid.Kinds = []doctor.GridRow{kinds[0], kinds[1], kinds[2], permissions, kinds[3], hooks}
	v.Kept = "1 permission, 8 MCP servers, 3 hooks"
	return v
}

func TestSummaryGridDropsItsBorderBeforeFallingBackToText(t *testing.T) {
	view := drawnSummary(t, 80, sixAgentSixKindView())

	fitsWidth(t, view, 79)
	if strings.Contains(view, "gains 3 rules") || strings.Contains(view, "KEPT") || strings.Contains(view, "┬") {
		t.Errorf("not a borderless grid alone:\n%s", view)
	}
	for _, want := range []string{"Antigravity  Cursor", "\n Permissions ", "\n MCP servers ", "\n Hooks ", "has today"} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
}

func TestSummaryGridFallsBackToGainsLines(t *testing.T) {
	v := sixAgentSixKindView()
	v.Rows = nil

	view := drawnSummary(t, 40, v)

	fitsWidth(t, view, 39)
	if strings.Contains(view, "Denies") || strings.Contains(view, "has today") {
		t.Errorf("a grid or its legend is still drawn:\n%s", view)
	}
	joined := strings.Join(strings.Fields(view), " ")
	for _, want := range []string{"Claude Code gains 3 rules, 2 skills", "Cursor gains 19 rules, 16 skills; cannot take 1 deny"} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
	if !strings.Contains(view, "\n  Claude Code  gains 3 rules, 2 skills\n") {
		t.Errorf("gains lines are not indented two spaces:\n%s", view)
	}
}

func TestSummaryTextFallbackSaysWhatStays(t *testing.T) {
	v := sixAgentSixKindView()

	view := drawnSummary(t, 50, v)

	kept, differs := strings.Index(view, "KEPT"), strings.Index(view, "DIFFERS")
	if kept < 0 || differs < kept || strings.Index(view, "gains 3 rules") > kept {
		t.Errorf("want the gains lines, then KEPT above DIFFERS:\n%s", view)
	}
	joined := strings.Join(strings.Fields(strings.ReplaceAll(view, "│", " ")), " ")
	if !strings.Contains(joined, "8 MCP servers") || !strings.Contains(joined, "3 hooks") {
		t.Errorf("view lost the kept counts:\n%s", view)
	}
	if len(v.Rows) != 1 {
		t.Errorf("the view's rows were changed: %+v", v.Rows)
	}
}

func TestSummaryTextFallbackWithOnlyKeptKindsStillSaysSo(t *testing.T) {
	v := sixAgentSixKindView()
	v.Lead, v.Gains, v.Rows, v.Also = "", nil, nil, nil

	view := drawnSummary(t, 40, v)

	joined := strings.Join(strings.Fields(strings.ReplaceAll(view, "│", " ")), " ")
	if !strings.Contains(joined, "KEPT") || !strings.Contains(joined, "8 MCP servers") {
		t.Errorf("view:\n%s", view)
	}
}

func TestSummaryGridDrawsAnEmptyCellForAMissingOne(t *testing.T) {
	for _, cols := range []int{80, 120} {
		v := sixAgentView()
		v.Grid.Kinds[0].Cells = v.Grid.Kinds[0].Cells[:2]

		view := drawnSummary(t, cols, v)

		if !strings.Contains(view, "Cursor") || !strings.Contains(view, "─ ") {
			t.Errorf("%d columns:\n%s", cols, view)
		}
	}
}

func TestSummaryGridShowsACrossForTheCommandsCodexCannotUse(t *testing.T) {
	view := drawnSummary(t, 80, maintainerView())

	if !strings.Contains(view, "│ Commands    │ 3           │ 0 ✗3 ") {
		t.Errorf("the note about 3 commands has no cell:\n%s", view)
	}
}

func TestSummaryGridLegendFitsOneLineAtEightyColumns(t *testing.T) {
	const legend = "\n  n has today · +n gains · part only partly · ✗n cannot take · stays not shared\n"
	for name, layout := range map[string]summaryLayout{"bordered": {}, "borderless": {borderless: true, collapsed: true}} {
		t.Run(name, func(t *testing.T) {
			p, _ := sized(t, 80, 60, nil)

			view := ansi.Strip(p.renderSummary(maintainerView(), layout))

			if !strings.Contains(view, legend) {
				t.Errorf("view:\n%s", view)
			}
		})
	}
}

func TestSummaryGridWithoutGainsDrawsNothingWhenTooWide(t *testing.T) {
	v := sixAgentView()
	v.Lead, v.Gains, v.Rows, v.Also = "", nil, nil, nil

	view := drawnSummary(t, 40, v)

	if view != "Here is what PromptStor will do" {
		t.Errorf("view = %q", view)
	}
}

func TestSummaryGridShowsTheLeadAboveIt(t *testing.T) {
	view := drawnSummary(t, 120, maintainerView())

	if !strings.Contains(view, "Here is what PromptStor will do\n"+testLead+"\n╭") {
		t.Errorf("view:\n%s", view)
	}
}

func TestSummaryGridColoursEachMark(t *testing.T) {
	p, _ := sized(t, 80, 60, map[string]string{"COLORFGBG": "15;0"})
	p.profile = colorprofile.TrueColor
	view := p.renderSummary(sixAgentView(), summaryLayout{})
	st := p.styles()
	plain := lipgloss.NewStyle()

	for what, want := range map[string]string{
		"a gain":         plain.Foreground(st.green).Render("+3"),
		"a partial gain": plain.Foreground(st.yellow).Render("+1 part"),
		"a refused item": plain.Foreground(st.red).Render("✗1"),
		"a kept count":   st.gray.Render("5 stays"),
		"an empty cell":  st.gray.Render("─"),
		"a kept kind":    st.gray.Render("MCP servers"),
		"a bold header":  plain.Bold(true).Render("Rules"),
		"the dim legend": st.gray.Render("  n has today · +n gains · part only partly · ✗n cannot take · stays not shared"),
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %s %q:\n%q", what, want, view)
		}
	}
}

func TestSummaryGridLegendListsOnlyTheMarksThatOccur(t *testing.T) {
	cases := map[string]struct {
		row  doctor.GridRow
		want string
	}{
		"gains only":  {doctor.GridRow{Label: "Rules", Cells: []cell{{Has: 1}, {Gains: 1}}}, "  n has today · +n gains"},
		"partly only": {doctor.GridRow{Label: "Denies", Cells: []cell{{Has: 1}, {Partly: 1}}}, "  n has today · part only partly"},
		"cannot only": {doctor.GridRow{Label: "Denies", Cells: []cell{{Has: 1}, {Cannot: 1}}}, "  n has today · ✗n cannot take"},
		"kept only":   {doctor.GridRow{Label: "Hooks", Kept: true, Cells: []cell{{Has: 1}, {}}}, "  stays not shared"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			v := doctor.SummaryView{Title: "Title", Grid: doctor.AgentGrid{Agents: []string{"Claude Code", "Codex"}, Kinds: []doctor.GridRow{c.row}}}

			view := drawnSummary(t, 80, v)

			if got := lines(view)[len(lines(view))-1]; got != c.want {
				t.Errorf("legend = %q, want %q:\n%s", got, c.want, view)
			}
		})
	}
}

func TestSummaryGridCellListsEveryPart(t *testing.T) {
	v := doctor.SummaryView{Title: "Title", Grid: doctor.AgentGrid{
		Agents: []string{"Codex"},
		Kinds:  []doctor.GridRow{{Label: "Denies", Cells: []cell{{Has: 2, Gains: 3, Partly: 4, Cannot: 5}}}},
	}}

	view := drawnSummary(t, 80, v)

	if !strings.Contains(view, "│ 2 +3 +4 part ✗5 │") {
		t.Errorf("view:\n%s", view)
	}
}

func TestSummaryGridWithoutBorderDropsEveryRule(t *testing.T) {
	p, _ := sized(t, 80, 60, nil)
	v := maintainerView()
	v.Rows = nil

	view := ansi.Strip(p.renderSummary(v, summaryLayout{borderless: true}))

	if strings.ContainsAny(view, "│╭╮╰╯├┤┼┬┴") {
		t.Errorf("view keeps a border:\n%s", view)
	}
	if !strings.Contains(view, "Claude Code") || !strings.Contains(view, "16 +3") {
		t.Errorf("view lost the grid:\n%s", view)
	}
}

func TestSummaryGridNamesCannotControlTheTerminal(t *testing.T) {
	v := doctor.SummaryView{
		Title: "Title",
		Lead:  "Lead\x07",
		Grid: doctor.AgentGrid{
			Agents: []string{"Codex\x1b]0;owned\x07"},
			Kinds:  []doctor.GridRow{{Label: "Rules\x1b[2J", Cells: []cell{{Has: 1}}}},
		},
		Gains: []string{"Codex\x1b]0;owned\x07  gains nothing"},
	}
	for _, cols := range []int{80, 12} {
		p, _ := sized(t, cols, 60, nil)

		view := p.renderSummary(v, summaryLayout{})

		if strings.Contains(view, "\x1b]0;") || strings.Contains(view, "\x1b[2J") || strings.Contains(view, "\x07") {
			t.Errorf("%d columns carry a control sequence: %q", cols, view)
		}
	}
}

func TestStyledSummarySixAgentsGolden(t *testing.T) {
	p, _ := sized(t, 80, 40, map[string]string{"NO_COLOR": "1"})

	view := ansi.Strip(summaryFrame(t, p, sixAgentView(), summaryActions))

	fitsWidth(t, view, 80)
	testenv.Golden(t, filepath.Join("testdata", "golden", "summary-six-80.txt"), []byte(view+"\n"))
}
