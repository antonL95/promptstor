package doctor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/library"
)

const (
	questionShareDenies = "Share the denies (%s) with %s?"
	permissionsFrom     = "Permissions from %s"
	patternCommand      = "command"
	patternPath         = "path"
	patternServer       = "allowed MCP server"
)

type pattern struct{ field, value string }

func (p pattern) String() string { return p.field + " " + p.value }

type denyGroup struct {
	tools    []string
	patterns []pattern
	source   string
	tool     string
}

func nativePermission(it library.Item, tool string) (library.Item, bool) {
	native, found := it.Native[tool]
	if !found || native == nil {
		return library.Item{}, false
	}
	it.Portable = nil
	it.Native = map[string]any{tool: native}
	it.Targets = library.Targets{Include: []string{tool}}
	return it, true
}

func portablePatterns(p *library.PortablePermission) []pattern {
	if p == nil {
		return nil
	}
	var out []pattern
	for _, command := range p.DenyCommands {
		out = append(out, pattern{patternCommand, command})
	}
	for _, path := range p.DenyPaths {
		out = append(out, pattern{patternPath, path})
	}
	for _, server := range p.AllowMCPServers {
		out = append(out, pattern{patternServer, server})
	}
	return out
}

func (d *doctor) pullPortable(s scopeImports, selected []string) ([]*candidate, error) {
	holders := map[pattern][]string{}
	sources := map[pattern][2]string{}
	var order []pattern
	for _, tool := range selected {
		for _, it := range s.byTool[tool].Items {
			if it.Kind != library.KindPermission {
				continue
			}
			for _, p := range portablePatterns(it.Portable) {
				if _, seen := holders[p]; !seen {
					order = append(order, p)
					sources[p] = [2]string{it.Source, tool}
				}
				if !slices.Contains(holders[p], tool) {
					holders[p] = append(holders[p], tool)
				}
			}
		}
	}
	var out []*candidate
	for _, g := range groupPatterns(order, holders, sources) {
		name := fmt.Sprintf(permissionsFrom, strings.Join(g.tools, ", "))
		sources := slices.Clone(g.tools)
		if err := d.shareDenies(g, selected); err != nil {
			return nil, err
		}
		it := library.Item{
			Kind:     library.KindPermission,
			Name:     name,
			Source:   g.source,
			Portable: g.portable(),
			Targets:  library.Targets{Include: g.tools},
		}
		c := newCandidate(it, g.tool, s.target)
		c.sources = sources
		out = append(out, c)
	}
	return out, nil
}

func groupPatterns(order []pattern, holders map[pattern][]string, sources map[pattern][2]string) []*denyGroup {
	var groups []*denyGroup
	for _, p := range order {
		tools := slices.Sorted(slices.Values(holders[p]))
		at := slices.IndexFunc(groups, func(g *denyGroup) bool { return slices.Equal(g.tools, tools) })
		if at < 0 {
			groups = append(groups, &denyGroup{tools: tools, source: sources[p][0], tool: sources[p][1]})
			at = len(groups) - 1
		}
		groups[at].patterns = append(groups[at].patterns, p)
	}
	return groups
}

func (d *doctor) shareDenies(g *denyGroup, selected []string) error {
	var others []string
	for _, tool := range selected {
		if !slices.Contains(g.tools, tool) && d.supports(tool, library.KindPermission) {
			others = append(others, tool)
		}
	}
	if len(others) == 0 {
		return nil
	}
	labels := make([]string, len(g.patterns))
	for i, p := range g.patterns {
		labels[i] = p.String()
	}
	ok, err := d.p.Confirm(fmt.Sprintf(questionShareDenies, strings.Join(labels, ", "), strings.Join(others, ", ")), true)
	if err != nil || !ok {
		return err
	}
	g.tools = slices.Sorted(slices.Values(append(g.tools, others...)))
	return nil
}

func (g *denyGroup) portable() *library.PortablePermission {
	p := &library.PortablePermission{}
	for _, pat := range g.patterns {
		switch pat.field {
		case patternCommand:
			p.DenyCommands = append(p.DenyCommands, pat.value)
		case patternPath:
			p.DenyPaths = append(p.DenyPaths, pat.value)
		case patternServer:
			p.AllowMCPServers = append(p.AllowMCPServers, pat.value)
		}
	}
	return p
}
