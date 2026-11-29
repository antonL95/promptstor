package engine_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/policy"
)

func TestPartialDenyAwaitingAckDoesNotHoldBackTheGeminiPolicyFile(t *testing.T) {
	env := home(t)
	writeFile(t, filepath.Join(env.LibraryDir(), "permissions", "no-rm.yaml"), "promptstor:\n  id: ps_0000000000000000000000PF01\ndeny_commands:\n  - rm -rf\n")
	writeFile(t, filepath.Join(env.LibraryDir(), "permissions", "no-ssh.yaml"), "promptstor:\n  id: ps_0000000000000000000000PF02\ndeny_paths:\n  - ~/.ssh/**\n")
	e := newEngine(env, adapter.GeminiCLI)

	p := mustPlan(t, e, "")

	c, found := changeFor(p, at(env, ".gemini/policies/promptstor.toml"))
	if !found || c.Blocked != "" {
		t.Fatalf("the policy file is held back: found %v %+v\n%+v", found, c, p.Unsupported)
	}
	policy := string(c.After)
	if !strings.Contains(policy, `commandPrefix = "rm -rf"`) {
		t.Errorf("the enforceable deny is missing:\n%s", policy)
	}
	if strings.Contains(policy, "ssh") {
		t.Errorf("the deny awaiting an acknowledgement was written:\n%s", policy)
	}
	held := reportFor(p, "ps_0000000000000000000000PF02")
	if len(held) == 0 || !held[0].Blocking {
		t.Errorf("the partial deny is not reported as waiting: %+v", held)
	}
}

func TestEnforcedPartialDenyStaysInTheGeminiPolicyFileWhenItsAckLapses(t *testing.T) {
	env := home(t)
	writeFile(t, filepath.Join(env.LibraryDir(), "permissions", "no-rm.yaml"), "promptstor:\n  id: ps_0000000000000000000000PF01\ndeny_commands:\n  - rm -rf\n")
	noSSH := filepath.Join(env.LibraryDir(), "permissions", "no-ssh.yaml")
	writeFile(t, noSSH, "promptstor:\n  id: ps_0000000000000000000000PF02\ndeny_paths:\n  - ~/.ssh/**\n")
	e := newEngine(env, adapter.GeminiCLI)
	e.Acks.Add(policy.Ack{ItemID: "ps_0000000000000000000000PF02", Tool: adapter.GeminiCLI, Hash: library.ContentHash(itemByID(t, e, "ps_0000000000000000000000PF02"))})
	if _, _, err := e.Sync("", plan.Options{}); err != nil {
		t.Fatal(err)
	}
	path := at(env, ".gemini/policies/promptstor.toml")
	enforced, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(enforced), "ssh") {
		t.Fatalf("the acknowledged deny was not written: %v\n%s", err, enforced)
	}
	writeFile(t, noSSH, "promptstor:\n  id: ps_0000000000000000000000PF02\ndeny_paths:\n  - ~/.ssh/**\n  - ~/.gnupg/**\n")

	p := mustPlan(t, e, "")

	if c, found := changeFor(p, path); found && c.Op != plan.OpNoop && !strings.Contains(string(c.After), "ssh") {
		t.Errorf("the lapsed ack dropped an enforced deny from the policy file:\n%s", c.After)
	}
	held := reportFor(p, "ps_0000000000000000000000PF02")
	if len(held) == 0 || !held[0].Blocking {
		t.Errorf("the changed deny is not reported as waiting: %+v", held)
	}
}
