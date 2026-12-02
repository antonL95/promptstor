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
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/policy"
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

func adoptedFinding(tool string) drift.Finding {
	return drift.Finding{Kind: drift.KindInfo, Tool: tool, Item: "ps_1", Name: "tracker", Copy: "/copy", OverridesHash: "h", Detail: fmt.Sprintf(adapter.ReasonAdoptedCopy, "/copy")}
}

func TestOneCopyDecisionIsCountedAndAskedOnce(t *testing.T) {
	cases := map[string]struct {
		reply    string
		choice   string
		released []library.ID
	}{
		"no":  {reply: answerNo, choice: "left as it is"},
		"yes": {reply: answerYes, choice: "kept as yours", released: []library.ID{"ps_1"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := &replying{replies: []string{c.reply, c.reply}}
			d := &doctor{p: p, w: &writer{w: io.Discard}}
			first, second := adoptedFinding(adapter.ClaudeCode), adoptedFinding(adapter.Codex)
			st := &reviewState{report: drift.Report{Findings: []drift.Finding{first, second}}, choices: map[drift.Finding]string{}}
			if menu := st.menu(nil); len(menu) == 0 || menu[0].label != "Decide the 1 thing" {
				t.Fatalf("menu %+v", menu)
			}
			if v := driftView(st.report, st.source); v.Lead != "In sync, with 1 thing to decide." {
				t.Fatalf("lead %q", v.Lead)
			}

			if err := d.decideOpen(st); err != nil {
				t.Fatal(err)
			}

			if len(p.asked) != 1 || !strings.HasPrefix(p.asked[0], "1 of 1  ") {
				t.Errorf("asked %q", p.asked)
			}
			if st.choices[first] != c.choice || st.choices[second] != c.choice || len(st.undecided()) != 0 {
				t.Errorf("choices %q and %q, want %q", st.choices[first], st.choices[second], c.choice)
			}
			if !slices.Equal(st.staged.release, c.released) {
				t.Errorf("released %v, want %v", st.staged.release, c.released)
			}
		})
	}
}

func TestOneCopyDecisionIsAskedOnceWithoutTheMenu(t *testing.T) {
	p := &replying{replies: []string{answerYes, answerYes}}
	d := &doctor{p: p, w: &writer{w: io.Discard}, opt: Options{JSON: true}}
	r := drift.Report{Findings: []drift.Finding{adoptedFinding(adapter.ClaudeCode), adoptedFinding(adapter.Codex)}}
	s := &staged{}

	if err := d.resolveAll(r, s, map[drift.Finding]string{}); err != nil {
		t.Fatal(err)
	}

	if len(p.asked) != 1 || !slices.Equal(s.release, []library.ID{"ps_1"}) {
		t.Errorf("asked %q, released %v", p.asked, s.release)
	}
}

func TestEveryAnswerSaysWhatItDoes(t *testing.T) {
	grant := drift.Finding{Kind: drift.KindRuntimeGrant}
	ack := drift.Finding{Kind: drift.KindAckRequired}
	owned := drift.Finding{Kind: drift.KindSharedConflict, Copy: "/copy", Detail: "overrides"}
	cases := map[string]struct {
		f     drift.Finding
		after staged
		want  string
	}{
		"grant added":  {grant, staged{grants: []drift.Finding{grant}}, "added to the library"},
		"ack given":    {ack, staged{acks: policy.Acks{List: []policy.Ack{{Tool: "codex"}}}}, "OK given"},
		"copy removed": {owned, staged{release: []library.ID{"a"}}, "copy removed"},
		"copy kept":    {adoptedFinding("codex"), staged{release: []library.ID{"a"}}, "kept as yours"},
		"grant no":     {grant, staged{}, "left as it is"},
		"ack no":       {ack, staged{}, "left as it is"},
		"copy no":      {owned, staged{}, "left as it is"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := choiceMade(c.f, staged{}, c.after); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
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
		choices: map[drift.Finding]string{answered: choiceGrantAdded},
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
	if st.choices[answered] != choiceGrantAdded || st.choices[open] != choiceNo || len(st.undecided()) != 0 {
		t.Errorf("choices %+v", st.choices)
	}
}
