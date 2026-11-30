package doctor

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/drift"
)

type refusing struct {
	Prompter
	asked []string
}

func (p *refusing) Select(q string, _ []string, def int) (int, error) {
	p.asked = append(p.asked, q)
	return def, nil
}

func TestDecideAsksOnlyWhatIsStillOpen(t *testing.T) {
	grant := func(name string) drift.Finding {
		return drift.Finding{Kind: drift.KindRuntimeGrant, Tool: adapter.ClaudeCode, Name: name}
	}
	answered, open := grant("Bash(ls)"), grant("Bash(pwd)")
	p := &refusing{}
	d := &doctor{p: p, w: &writer{w: io.Discard}}
	st := &reviewState{
		report:  drift.Report{Findings: []drift.Finding{answered, open}},
		choices: map[drift.Finding]string{answered: choiceYes},
	}

	if left := st.undecided(); !slices.Equal(left, []drift.Finding{open}) {
		t.Fatalf("undecided %+v", left)
	}
	if err := d.decideOpen(st); err != nil {
		t.Fatal(err)
	}

	if len(p.asked) != 1 || !strings.Contains(p.asked[0], "Bash(pwd)") {
		t.Errorf("asked %q", p.asked)
	}
	if st.choices[answered] != choiceYes || st.choices[open] != choiceNo || len(st.undecided()) != 0 {
		t.Errorf("choices %+v", st.choices)
	}
}
