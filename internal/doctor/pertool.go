package doctor

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/library"
)

const (
	questionShare        = "Share %s %q with %s?"
	questionShareVersion = "Which version of %s %q should %s get?"
	versionLabel         = "the %s version"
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

func (d *doctor) pullPerTool(s scopeImports, selected []string) ([]*candidate, error) {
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
		if err := d.share(n, selected); err != nil {
			return nil, err
		}
		all = append(all, n.versions...)
	}
	return all, nil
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

func (d *doctor) share(n *sharedName, selected []string) error {
	var others []string
	for _, tool := range selected {
		held := slices.ContainsFunc(n.versions, func(c *candidate) bool { return slices.Contains(c.it.Targets.Include, tool) })
		if !held && d.supports(tool, n.kind) {
			others = append(others, tool)
		}
	}
	if len(others) == 0 {
		return nil
	}
	list := strings.Join(others, ", ")
	ok, err := d.p.Confirm(fmt.Sprintf(questionShare, kindLabel(n.kind), n.name, list), false)
	if err != nil || !ok {
		return err
	}
	chosen := n.versions[0]
	if len(n.versions) > 1 {
		labels := make([]string, len(n.versions))
		for i, c := range n.versions {
			labels[i] = fmt.Sprintf(versionLabel, strings.Join(c.it.Targets.Include, ", "))
		}
		at, err := d.p.Select(fmt.Sprintf(questionShareVersion, kindLabel(n.kind), n.name, list), labels, 0)
		if err != nil {
			return err
		}
		chosen = n.versions[at]
	}
	chosen.it.Targets.Include = append(chosen.it.Targets.Include, others...)
	slices.Sort(chosen.it.Targets.Include)
	return nil
}

func (d *doctor) supports(tool string, kind library.Kind) bool {
	a, found := d.adapter(tool)
	return found && a.Capabilities().Kinds[kind]
}
