package doctor

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/testenv"
)

type countingAdapter struct {
	adapter.Adapter
	exports *int
}

func (a countingAdapter) Export(t adapter.Target, items []library.Item) ([]plan.Unit, []adapter.Unsupported, error) {
	*a.exports++
	return a.Adapter.Export(t, items)
}

type countingPrompter struct {
	summaryPrompter
	exports *int
	seen    []int
}

func (p *countingPrompter) MultiSelect(q string, opts []string, defs []int) ([]int, error) {
	if !strings.HasPrefix(q, "Agents") {
		p.seen = append(p.seen, *p.exports)
	}
	return p.summaryPrompter.MultiSelect(q, opts, defs)
}

func TestChangeListsArePreviewedOnceBeforeTheFirstList(t *testing.T) {
	d, s := settled(t, summaryHome(t), &summaryPrompter{}, adapter.Codex)
	exports := 0
	counted := make([]adapter.Adapter, len(d.e.Adapters))
	for at, a := range d.e.Adapters {
		counted[at] = countingAdapter{Adapter: a, exports: &exports}
	}
	d.e.Adapters = counted
	p := &countingPrompter{exports: &exports}
	d.p = p

	if err := d.change(s); err != nil {
		t.Fatal(err)
	}

	if len(p.seen) < 3 {
		t.Fatalf("only %d lists were asked, the check proves nothing", len(p.seen))
	}
	for _, at := range p.seen {
		if at != p.seen[0] {
			t.Fatalf("exports ran between the lists: %v", p.seen)
		}
	}
}

func TestPreviewNeverChangesTheOutcome(t *testing.T) {
	d, s := settled(t, summaryHome(t), &summaryPrompter{}, adapter.Codex)
	type outcome struct {
		summary string
		targets []library.Targets
		groups  []Group
	}
	read := func() outcome {
		o := outcome{summary: renderSummary(s.choices)}
		for _, ch := range s.choices.items {
			o.targets = append(o.targets, ch.cand.it.Targets)
			o.groups = append(o.groups, ch.group)
		}
		return o
	}
	before := read()
	cands := slices.Clone(s.cands)
	if !slices.ContainsFunc(s.choices.items, func(ch *choice) bool { return !ch.shared() && changeable(ch) }) {
		t.Fatal("nothing to preview, the check proves nothing")
	}

	forms, err := d.asTicked(s, s.choices.items)
	if err != nil {
		t.Fatal(err)
	}

	if len(forms) == 0 || len(s.share) != 0 || !slices.Equal(s.cands, cands) {
		t.Errorf("forms %d, share %v, candidates replaced %v", len(forms), s.share, !slices.Equal(s.cands, cands))
	}
	if after := read(); !reflect.DeepEqual(after, before) {
		t.Errorf("the preview changed the choices\n%+v\n%+v", before, after)
	}
	if err := d.change(s); err != nil {
		t.Fatal(err)
	}
	if after := read(); !reflect.DeepEqual(after, before) {
		t.Errorf("accepting every list changed the choices\n%+v\n%+v", before, after)
	}
}

func TestChangeListsThroughTheLinePrompterGolden(t *testing.T) {
	var out strings.Builder
	d, s := settled(t, summaryHome(t), &summaryPrompter{}, adapter.Codex)
	d.p = LinePrompter(strings.NewReader(strings.Repeat("\n", 20)), &out, true, false)

	if err := d.change(s); err != nil {
		t.Fatal(err)
	}

	testenv.Golden(t, filepath.Join("testdata", "golden", "changelist-lines.txt"), []byte(out.String()))
}
