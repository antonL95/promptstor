package engine_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/adapter"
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
