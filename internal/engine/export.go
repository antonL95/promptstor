package engine

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/manifest"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/policy"
	"github.com/antonL95/promptstor/internal/secrets"
)

const (
	ReasonNeedsSetup = "needs manual setup: "
	reasonUnresolved = "secret not resolved: "
)

type exported struct {
	units       []plan.Unit
	unsupported []adapter.Unsupported
	keep        []manifest.Entry
}

type toolExport struct {
	tool        string
	originals   map[library.ID]library.Item
	unsupported []adapter.Unsupported
	held        map[library.ID]bool
	secret      map[library.ID]bool
}

func (e Engine) export(t adapter.Target, a adapter.Adapter, items []library.Item, m manifest.Manifest) (exported, error) {
	caps := a.Capabilities()
	x := toolExport{
		tool:      a.ID(),
		originals: map[library.ID]library.Item{},
		held:      map[library.ID]bool{},
		secret:    map[library.ID]bool{},
	}
	for _, it := range items {
		x.originals[it.ID] = it
	}
	if caps.Kinds[library.KindPermission] {
		passed, gated := policy.Gate(items, x.tool, caps.Portable, e.Acks)
		for _, u := range gated {
			x.report(u)
		}
		items = passed
	}
	if caps.Kinds[library.KindMCP] {
		items = e.prepareServers(&x, items, caps.EnvRef)
	}
	units, unsupported, err := a.Export(t, items)
	if err != nil {
		return exported{}, fmt.Errorf("export %s for %s scope: %w", x.tool, t.Scope, err)
	}
	units = x.withholdSideFiles(t, units, m)
	for _, u := range unsupported {
		x.report(e.acknowledge(u, x))
	}
	for _, u := range x.unsupported {
		if !adapter.Provided(u) && !slices.ContainsFunc(units, func(unit plan.Unit) bool { return slices.Contains(unit.Items, u.ItemID) }) {
			x.held[u.ItemID] = true
		}
	}
	e.releaseShadowCopies(&x, m)
	if units, err = x.exportAround(a, t, items, units, m); err != nil {
		return exported{}, err
	}
	units = slices.DeleteFunc(units, x.withholds)
	for i := range units {
		if slices.ContainsFunc(units[i].Items, func(id library.ID) bool { return x.secret[id] }) {
			units[i].Secret = true
		}
	}
	return exported{units: units, unsupported: x.unsupported, keep: x.kept(m)}, nil
}

func (e Engine) releaseShadowCopies(x *toolExport, m manifest.Manifest) {
	entries := m.ForTool(x.tool)
	for i, u := range x.unsupported {
		shadowing := adapter.Provided(u) && u.Overrides != ""
		if !shadowing && (!adapter.IsShadowConflict(u) || !x.held[u.ItemID]) {
			continue
		}
		at := slices.IndexFunc(entries, func(entry manifest.Entry) bool { return slices.Contains(entry.Items, u.ItemID) })
		if at < 0 {
			continue
		}
		owned := entries[at]
		switch {
		case u.Overrides == "" || shadowing && owned.Adopted:
		case u.OverridesMatch:
			u.Reason = adapter.StaleCopy(owned.Path, x.tool, u.Overrides)
		default:
			u.Reason = adapter.ShadowConflict(u.Overrides, x.tool)
		}
		released := slices.Contains(e.Release, u.ItemID)
		switch {
		case released:
			delete(x.held, u.ItemID)
		case owned.Adopted:
			u.Reason += fmt.Sprintf(adapter.ReasonAdoptedCopy, owned.Path)
			x.held[u.ItemID] = true
		default:
			u.Reason += fmt.Sprintf(adapter.ReasonOwnedCopy, owned.Path)
			x.held[u.ItemID] = true
		}
		if !released {
			u.Copy = owned.Path
		}
		x.unsupported[i] = u
	}
}

func (x *toolExport) report(u adapter.Unsupported) {
	if u.Blocking {
		x.held[u.ItemID] = true
	}
	x.unsupported = append(x.unsupported, u)
}

func (x toolExport) exportAround(a adapter.Adapter, t adapter.Target, items []library.Item, units []plan.Unit, m manifest.Manifest) ([]plan.Unit, error) {
	split := func(u plan.Unit) bool {
		return x.withholds(u) && slices.ContainsFunc(u.Items, func(id library.ID) bool { return !x.held[id] }) && !x.enforcedBefore(u, m)
	}
	if !slices.ContainsFunc(units, split) {
		return units, nil
	}
	rest := slices.DeleteFunc(slices.Clone(items), func(it library.Item) bool { return x.held[it.ID] })
	again, _, err := a.Export(t, rest)
	if err != nil {
		return nil, fmt.Errorf("export %s for %s scope: %w", x.tool, t.Scope, err)
	}
	out := slices.Clone(units)
	for i, u := range out {
		if !split(u) {
			continue
		}
		if at := slices.IndexFunc(again, func(v plan.Unit) bool { return v.Path == u.Path && v.Kind == u.Kind && v.Key == u.Key }); at >= 0 {
			out[i] = again[at]
		}
	}
	return out, nil
}

func (x toolExport) enforcedBefore(u plan.Unit, m manifest.Manifest) bool {
	return slices.ContainsFunc(m.ForTool(x.tool), func(e manifest.Entry) bool {
		return e.Path == u.Path && e.Unit == u.Kind && e.Key == u.Key && slices.ContainsFunc(e.Items, func(id library.ID) bool { return x.held[id] })
	})
}

func (x toolExport) withholds(u plan.Unit) bool {
	return slices.ContainsFunc(u.Items, func(id library.ID) bool { return x.held[id] })
}

func (x toolExport) kept(m manifest.Manifest) []manifest.Entry {
	var keep []manifest.Entry
	for _, entry := range m.ForTool(x.tool) {
		if slices.ContainsFunc(entry.Items, func(id library.ID) bool { return x.held[id] }) {
			keep = append(keep, entry)
		}
	}
	return keep
}

func (e Engine) acknowledge(u adapter.Unsupported, x toolExport) adapter.Unsupported {
	item, found := x.originals[u.ItemID]
	if !found {
		return u
	}
	return e.Acks.Acknowledge(u, item, cmp.Or(u.Tool, x.tool))
}

func (e Engine) prepareServers(x *toolExport, items []library.Item, envRef func(string) string) []library.Item {
	prepared := make([]library.Item, 0, len(items))
	for _, it := range items {
		if it.Kind != library.KindMCP || it.MCP == nil {
			prepared = append(prepared, it)
			continue
		}
		server := *it.MCP
		if slices.Contains(e.Config.ResolveSecrets, it.Name) {
			server.Resolve = true
		}
		out, secretKeys, needsSetup, err := secrets.Prepare(server, envRef, e.resolver())
		unsupported := adapter.Unsupported{ItemID: it.ID, Name: it.Name, Tool: x.tool}
		switch {
		case err != nil:
			unsupported.Reason = reasonUnresolved + err.Error()
		case len(needsSetup) > 0:
			unsupported.Reason = ReasonNeedsSetup + strings.Join(needsSetup, ", ")
		default:
			it.MCP = &out
			if len(secretKeys) > 0 {
				x.secret[it.ID] = true
			}
			prepared = append(prepared, it)
			continue
		}
		x.held[it.ID] = true
		x.unsupported = append(x.unsupported, unsupported)
	}
	return prepared
}

type noResolver struct{}

func (noResolver) Resolve(string) (string, error) {
	return "", errors.New("no secret resolver configured")
}

func (e Engine) resolver() secrets.Resolver {
	if e.Resolver == nil {
		return noResolver{}
	}
	return e.Resolver
}
