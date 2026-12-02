package backup_test

import (
	"testing"

	"github.com/antonL95/promptstor/internal/backup"
	"github.com/antonL95/promptstor/internal/plan"
)

func TestExtendAddsWhatTheSnapshotLacksAndKeepsWhatItHas(t *testing.T) {
	env := home(t)
	s := store(env)
	rules, settings, added := at(env, ".claude/CLAUDE.md"), at(env, ".claude.json"), at(env, ".claude/skills/new/SKILL.md")
	original := read(t, rules)
	snap := take(t, s, backup.ReasonChange,
		entry(env, claudeTool, ".claude/CLAUDE.md"),
		plan.SnapshotEntry{Tool: claudeTool, Path: settings, Keys: []string{"/mcpServers/demo/command"}},
	)
	write(t, rules, "first pass\n")
	write(t, settings, "{\n  \"numStartups\": 3,\n  \"mcpServers\": {\"demo\": {\"command\": \"first-pass\"}}\n}\n")

	err := s.Extend(snap.ID, []plan.SnapshotEntry{
		entry(env, claudeTool, ".claude/CLAUDE.md"),
		{Tool: claudeTool, Path: settings, Keys: []string{"/mcpServers/demo/command", "/numStartups"}},
		entry(env, claudeTool, ".claude/skills/new/SKILL.md"),
	})
	if err != nil {
		t.Fatal(err)
	}
	write(t, rules, "second pass\n")
	write(t, settings, "{\n  \"numStartups\": 9,\n  \"mcpServers\": {\"demo\": {\"command\": \"first-pass\"}}\n}\n")
	write(t, added, "second pass\n")

	restore(t, s, snap.ID, "", false)

	if got := read(t, rules); got != original {
		t.Errorf("CLAUDE.md restored to %q, want the content before the first pass", got)
	}
	if got, _ := jsonValue(t, settings, "/mcpServers/demo/command"); got != `"demo-server"` {
		t.Errorf("command %s, want the value before the first pass", got)
	}
	if got, _ := jsonValue(t, settings, "/numStartups"); got != "3" {
		t.Errorf("numStartups %s, want the value before the second pass", got)
	}
	if exists(t, added) {
		t.Error("the file the second pass created survives the restore")
	}
}
