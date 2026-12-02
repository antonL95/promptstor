package doctor

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/library"
)

func perTool(kind library.Kind) bool {
	return kind == library.KindMCP || kind == library.KindHook
}

func kindLabel(kind library.Kind) string {
	if kind == library.KindMCP {
		return "MCP server"
	}
	return string(kind)
}

type sharedName struct {
	kind     library.Kind
	name     string
	versions []*candidate
}

func pullPerTool(s scopeImports, selected []string) []*candidate {
	var names []*sharedName
	for _, tool := range selected {
		for _, it := range s.byTool[tool].Items {
			if !perTool(it.Kind) {
				continue
			}
			at := slices.IndexFunc(names, func(n *sharedName) bool { return n.kind == it.Kind && normalName(n.name) == normalName(it.Name) })
			if at < 0 {
				names = append(names, &sharedName{kind: it.Kind, name: it.Name})
				at = len(names) - 1
			}
			names[at].add(it, tool, s)
		}
	}
	var all []*candidate
	for _, n := range names {
		n.nameFiles()
		all = append(all, n.versions...)
	}
	return all
}

func (n *sharedName) add(it library.Item, tool string, s scopeImports) {
	for _, c := range n.versions {
		if sameVersion(c.it, it, tool) {
			c.it.Targets.Include = append(c.it.Targets.Include, tool)
			if native, found := it.Native[tool]; found {
				c.it.Native[tool] = native
			}
			return
		}
	}
	c := newCandidate(it, tool, s.target)
	c.it.Targets = library.Targets{Include: []string{tool}}
	c.it.Native = maps.Clone(it.Native)
	if c.it.Native == nil {
		c.it.Native = map[string]any{}
	}
	n.versions = append(n.versions, c)
}

func (n *sharedName) nameFiles() {
	for _, c := range n.versions {
		if len(c.it.Native) == 0 {
			c.it.Native = nil
		}
		if len(n.versions) > 1 {
			c.it = c.it.WithFileName(library.Slug(c.it.Name) + "." + strings.Join(c.it.Targets.Include, "."))
		}
	}
}

func sameVersion(stored library.Item, it library.Item, tool string) bool {
	if !reflect.DeepEqual(stored.MCP, it.MCP) {
		return false
	}
	var storedNative any
	if len(stored.Targets.Include) > 0 {
		storedNative = stored.Native[stored.Targets.Include[0]]
	}
	return reflect.DeepEqual(storedNative, it.Native[tool])
}

func (d *doctor) supports(tool string, kind library.Kind) bool {
	a, found := d.adapter(tool)
	return found && a.Capabilities().Kinds[kind]
}
