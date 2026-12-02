package doctor

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/fsx"
)

const (
	questionPrimary   = "Which agent do you use most?\nPromptStor gathers the rules, skills and commands of every agent into one library and gives the whole library back to each of them. When two agents have different versions of the same item, this one's version is used."
	noToolsDetected   = "No supported agent was found on this machine. Nothing to do.\n"
	errUnknownPrimary = "primary tool %q is not installed"
	errUnknownTool    = "tool %q is not installed"
)

type detected struct {
	a         adapter.Adapter
	installed bool
	paths     []string
}

func (d *doctor) detect() []detected {
	var found []detected
	for _, a := range d.e.Adapters {
		if a.ID() == adapter.AgentsMD {
			continue
		}
		det := a.Detect(d.e.Env)
		found = append(found, detected{a: a, installed: det.Installed || len(det.Paths) > 0, paths: det.Paths})
	}
	return found
}

func (d *doctor) printDetected(found []detected) {
	width := len("tool")
	for _, t := range found {
		width = max(width, len(t.a.ID()))
	}
	d.w.printf("%-*s  %-9s  %s\n", width, "tool", "installed", "paths")
	for _, t := range found {
		shown := make([]string, len(t.paths))
		for i, path := range t.paths {
			shown[i] = d.path(path)
		}
		paths := strings.Join(shown, ", ")
		if paths == "" {
			paths = "-"
		}
		d.w.printf("%-*s  %-9s  %s\n", width, t.a.ID(), yesNo(t.installed), paths)
	}
}

func installedTools(found []detected) []string {
	var tools []string
	for _, t := range found {
		if t.installed {
			tools = append(tools, t.a.ID())
		}
	}
	return tools
}

func (d *doctor) choosePrimary(installed []string, counts map[string]int) (string, error) {
	if d.opt.Primary != "" {
		if !slices.Contains(installed, d.opt.Primary) {
			return "", fmt.Errorf(errUnknownPrimary, d.opt.Primary)
		}
		return d.opt.Primary, nil
	}
	if len(installed) == 1 {
		return installed[0], nil
	}
	def := 0
	for i, tool := range installed {
		best := installed[def]
		if counts[tool] > counts[best] || (counts[tool] == counts[best] && preferenceRank(tool) < preferenceRank(best)) {
			def = i
		}
	}
	if d.opt.Yes {
		return installed[def], nil
	}
	labels := make([]string, len(installed))
	for i, tool := range installed {
		labels[i] = agentName(tool) + DetailSep + counted(counts[tool], "item")
	}
	at, err := d.p.Select(questionPrimary, labels, def)
	if err != nil {
		return "", err
	}
	return installed[at], nil
}

var primaryPreference = []string{adapter.ClaudeCode, adapter.Codex, adapter.GeminiCLI, adapter.OpenCode, adapter.Antigravity, adapter.Cursor}

func preferenceRank(tool string) int {
	if at := slices.Index(primaryPreference, tool); at >= 0 {
		return at
	}
	return len(primaryPreference)
}

func (d *doctor) ownAreas(found []detected) map[string][]string {
	own := map[string][]string{}
	for _, t := range found {
		for _, path := range t.paths {
			area := path
			if entry, err := fsx.Inspect(path); err == nil && entry.Exists && !entry.IsDir && !entry.IsLink && filepath.Dir(path) != d.e.Env.Home {
				area = filepath.Dir(path)
			}
			own[t.a.ID()] = append(own[t.a.ID()], area)
		}
	}
	return own
}

func (d *doctor) selectTools(installed []string, primary string) ([]string, error) {
	tools := installed
	if len(d.opt.Tools) > 0 {
		tools = nil
		for _, tool := range d.opt.Tools {
			if !slices.Contains(installed, tool) && tool != adapter.Cursor {
				return nil, fmt.Errorf(errUnknownTool, tool)
			}
			tools = append(tools, tool)
		}
	}
	tools = append(slices.Clone(tools), primary)
	slices.Sort(tools)
	return slices.Compact(tools), nil
}

func ranked(selected []string, primary string, counts map[string]int) []string {
	others := slices.DeleteFunc(slices.Clone(selected), func(tool string) bool { return tool == primary })
	slices.SortStableFunc(others, func(a, b string) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(preferenceRank(a), preferenceRank(b)))
	})
	return append([]string{primary}, others...)
}
