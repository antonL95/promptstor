package doctor_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/config"
	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/drift"
)

func TestFirstRunAsksNoExternalQuestion(t *testing.T) {
	env := fixtureHome(t)

	_, s := firstRun(t, env)

	if s.wasAsked("another tool or script") {
		t.Errorf("first run asked about external files: %v", s.asked)
	}
	cfg, _, err := config.Load(env.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.External) != 0 {
		t.Errorf("config external %v, want none", cfg.External)
	}
}

func TestDoctorLeavesAListedExternalFileAlone(t *testing.T) {
	env := fixtureHome(t)
	firstRun(t, env)
	cfg, _, err := config.Load(env.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	cfg.External = []string{codexMD(env)}
	if err := cfg.Save(env.ConfigFile()); err != nil {
		t.Fatal(err)
	}
	write(t, codexMD(env), "## Local\n\nWritten by a dotfiles script.\n")
	codex := read(t, codexMD(env))

	later, _ := run(t, env, &script{answers: []answer{{syncNow, "yes"}}}, doctor.Options{})

	if !strings.Contains(later, string(drift.KindExternal)) || !strings.Contains(later, codexMD(env)) {
		t.Errorf("later run does not list the external file:\n%s", later)
	}
	if got := read(t, codexMD(env)); got != codex {
		t.Errorf("later run wrote the external file:\n%s", got)
	}
	external := findings(checkReport(t, env), drift.KindExternal)
	if !slices.ContainsFunc(external, func(f drift.Finding) bool { return f.Path == codexMD(env) }) {
		t.Errorf("drift report does not name the external file: %v", external)
	}
}
