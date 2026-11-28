package preview

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
)

type writer struct {
	w   io.Writer
	err error
}

func (p *writer) printf(format string, args ...any) {
	if p.err == nil {
		_, p.err = fmt.Fprintf(p.w, format, args...)
	}
}

type Options struct{ Diffs, Verbose bool }

func Plan(out io.Writer, p engine.Plan, opt Options) (int, error) {
	w := &writer{w: out}
	changing := 0
	for _, c := range p.Changes {
		if c.Blocked == "" && c.Op != plan.OpNoop {
			changing++
			if c.EditedByHand {
				w.printf("deleting a file edited by hand: %s\n", c.Path)
			}
			for _, u := range c.HandEdits {
				w.printf("overwriting a hand edit: %s (%s)\n", c.Path, UnitName(u.Kind, u.Key, u.Secret))
			}
			if opt.Diffs {
				w.printf("%s", Change(c))
			}
		}
	}
	blocked := blockedList(w, p.Changes, p.Protective)
	skippedList(w, p.Changes, p.Protective, opt.Verbose)
	if len(p.Violations) > 0 {
		w.printf("locked:\n")
		for _, v := range p.Violations {
			w.printf("  %s (%s): the %s layer cannot change it, %s\n", v.Name, v.ItemID, v.Layer, v.Reason)
		}
	}
	provided, rest := splitProvided(p.Unsupported)
	conflicts := providedList(w, provided)
	withheld := unsupported(w, rest)
	w.printf("%d files to change, %d blocked, %d unsupported\n", changing, blocked+conflicts, len(rest))
	if w.err != nil {
		return 0, fmt.Errorf("print: %w", w.err)
	}
	return blocked + conflicts + len(p.Violations) + withheld, nil
}

func splitProvided(report []adapter.Unsupported) (provided, rest []adapter.Unsupported) {
	for _, u := range report {
		if adapter.Provided(u) || adapter.IsShadowConflict(u) {
			provided = append(provided, u)
			continue
		}
		rest = append(rest, u)
	}
	return provided, rest
}

func providedList(w *writer, report []adapter.Unsupported) int {
	sorted := slices.Clone(report)
	slices.SortStableFunc(sorted, func(a, b adapter.Unsupported) int {
		return cmp.Or(cmp.Compare(a.Tool, b.Tool), cmp.Compare(a.Name, b.Name))
	})
	conflicts := 0
	for _, u := range sorted {
		if adapter.Provided(u) {
			w.printf("%s: %s %s\n", u.Tool, cmp.Or(u.Name, string(u.ItemID)), u.Reason)
		}
	}
	for _, u := range sorted {
		if adapter.IsShadowConflict(u) {
			if conflicts == 0 {
				w.printf("conflicts:\n")
			}
			conflicts++
			w.printf("  %s: %s: %s\n", u.Tool, cmp.Or(u.Name, string(u.ItemID)), u.Reason)
		}
	}
	return conflicts
}

const noteUnenforced = " (holds a deny or an edit guard that would not be enforced)"

func skipped(c plan.FileChange, protective map[library.ID]bool) bool {
	if !c.Informational() {
		return false
	}
	for _, u := range c.Units {
		if slices.ContainsFunc(u.Items, func(id library.ID) bool { return protective[id] }) {
			return false
		}
	}
	return true
}

func blockedList(w *writer, changes []plan.FileChange, protective map[library.ID]bool) int {
	blocked := 0
	for _, c := range changes {
		if c.Blocked == "" || skipped(c, protective) {
			continue
		}
		if blocked == 0 {
			w.printf("blocked:\n")
		}
		blocked++
		suffix := ""
		if c.Informational() {
			suffix = noteUnenforced
		}
		w.printf("  %s: %s%s\n", c.Path, c.Blocked, suffix)
	}
	return blocked
}

func skippedList(w *writer, changes []plan.FileChange, protective map[library.ID]bool, verbose bool) {
	var symlinked, external []plan.FileChange
	for _, c := range changes {
		switch {
		case !skipped(c, protective):
		case strings.HasPrefix(c.Blocked, plan.ReasonExternal):
			external = append(external, c)
		default:
			symlinked = append(symlinked, c)
		}
	}
	if !verbose {
		if n := len(symlinked); n > 0 {
			w.printf("skipped %d symlinked %s (see --verbose)\n", n, plural(n, "file", "files"))
		}
		if n := len(external); n > 0 {
			w.printf("skipped %d %s managed externally (see --verbose)\n", n, plural(n, "file", "files"))
		}
		return
	}
	for i, c := range append(symlinked, external...) {
		if i == 0 {
			w.printf("skipped:\n")
		}
		w.printf("  %s: %s\n", c.Path, c.Blocked)
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func unsupported(w *writer, report []adapter.Unsupported) int {
	if len(report) == 0 {
		return 0
	}
	sorted := slices.Clone(report)
	slices.SortStableFunc(sorted, func(a, b adapter.Unsupported) int {
		return cmp.Or(cmp.Compare(a.Tool, b.Tool), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Reason, b.Reason))
	})
	w.printf("unsupported:\n")
	withheld := 0
	for i, u := range sorted {
		if i == 0 || u.Tool != sorted[i-1].Tool {
			w.printf("  %s\n", u.Tool)
		}
		suffix := ""
		if u.Blocking {
			withheld++
			suffix = " (withheld until acknowledged)"
		}
		w.printf("    %s: %s%s\n", cmp.Or(u.Name, string(u.ItemID)), u.Reason, suffix)
	}
	return withheld
}
