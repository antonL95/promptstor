package doctor

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/engine"
	"github.com/antonL95/promptstor/internal/paths"
)

type refusing struct {
	Prompter
	asked []string
}

func (p *refusing) Select(q string, _ []string, def int) (int, error) {
	p.asked = append(p.asked, q)
	return def, nil
}

type replying struct {
	Prompter
	replies []string
	asked   []string
}

func (p *replying) Select(q string, opts []string, _ int) (int, error) {
	p.asked = append(p.asked, q)
	reply := p.replies[0]
	p.replies = p.replies[1:]
	return slices.Index(opts, reply), nil
}

func TestTheCounterNeverCountsAQuestionThatWillNotCome(t *testing.T) {
	adopted := func(tool string) drift.Finding {
		return drift.Finding{Kind: drift.KindInfo, Tool: tool, Item: "ps_1", Name: "tracker", Copy: "/copy", OverridesHash: "h", Detail: fmt.Sprintf(adapter.ReasonAdoptedCopy, "/copy")}
	}
	cases := map[string]struct {
		replies []string
		want    []string
	}{
		"no is remembered":    {replies: []string{answerNo}, want: []string{"1 of 1  "}},
		"yes asks the second": {replies: []string{answerYes, answerYes}, want: []string{"1 of 1  ", "2 of 2  "}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := &replying{replies: c.replies}
			d := &doctor{p: p, w: &writer{w: io.Discard}}
			st := &reviewState{
				report:  drift.Report{Findings: []drift.Finding{adopted(adapter.ClaudeCode), adopted(adapter.Codex)}},
				choices: map[drift.Finding]string{},
			}

			if err := d.decideOpen(st); err != nil {
				t.Fatal(err)
			}

			if len(p.asked) != len(c.want) {
				t.Fatalf("asked %q", p.asked)
			}
			for at, want := range c.want {
				if !strings.HasPrefix(p.asked[at], want) {
					t.Errorf("question %d is %q, want it to start with %q", at, p.asked[at], want)
				}
			}
		})
	}
}

func TestAnAckWithoutDetailStartsWithWhatYesDoes(t *testing.T) {
	v := asking{}.ack(drift.Finding{Kind: drift.KindAckRequired, Tool: adapter.Codex, Name: "guard"})

	if v.Detail != "Yes accepts that, and Codex gets only what it can express." {
		t.Errorf("detail %q", v.Detail)
	}
}

func TestAHandEditThatCannotBeReadStillAsks(t *testing.T) {
	p := &replying{replies: []string{handLeave}}
	env := paths.Env{Home: t.TempDir()}
	d := &doctor{p: p, w: &writer{w: io.Discard}, e: engine.Engine{Env: env}}
	s := &staged{}
	f := drift.Finding{Kind: drift.KindHandEdit, Tool: adapter.Codex, Name: "guard", Path: env.Home + "/gone", Detail: drift.DetailHandEdit}

	if err := d.resolve(f, s, asking{source: driftSource{home: env.Home}, position: "1 of 1"}); err != nil {
		t.Fatal(err)
	}

	if s.unresolved != 1 || len(p.asked) != 1 || p.asked[0] != "1 of 1  guard was edited by hand\n  in ~/gone, Codex" {
		t.Errorf("unresolved %d, asked %q", s.unresolved, p.asked)
	}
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
