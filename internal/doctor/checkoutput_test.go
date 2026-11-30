package doctor_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/paths"
	"github.com/antonL95/promptstor/internal/testenv"
)

func driftedHome(t *testing.T) paths.Env {
	t.Helper()
	env := fixtureHome(t)
	firstRun(t, env)
	write(t, claudeMD(env), strings.Replace(read(t, claudeMD(env)), "before every commit", "twice", 1))
	write(t, filepath.Join(env.LibraryDir(), "rules", "plain-language.md"), "---\npromptstor:\n  id: ps_0000000000000000000000DR02\n---\nWrite in plain language.\n")
	write(t, filepath.Join(env.LibraryDir(), "permissions", "secrets.yaml"), "promptstor:\n  id: ps_0000000000000000000000DR01\ndeny_paths:\n  - ~/.ssh/**\n")
	return env
}

func withoutHome(env paths.Env, out string) []byte {
	return []byte(strings.ReplaceAll(out, env.Home+string(os.PathSeparator), "HOME/"))
}

func TestCheckOutputUnchanged(t *testing.T) {
	clean := fixtureHome(t)
	firstRun(t, clean)
	inSync, code := run(t, clean, &script{}, doctor.Options{Check: true, DryRun: true})
	if code != 0 {
		t.Errorf("clean check exit %d", code)
	}
	drifted := driftedHome(t)
	out, code := run(t, drifted, &script{}, doctor.Options{Check: true, DryRun: true})
	if code != 1 {
		t.Errorf("drift check exit %d", code)
	}

	got := append(withoutHome(clean, inSync), []byte("=====\n")...)
	testenv.Golden(t, filepath.Join("testdata", "golden", "check.txt"), append(got, withoutHome(drifted, out)...))
}
