package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorJSONSendsSyncMessagesToStderr(t *testing.T) {
	d := firstRunHome(t)
	mustRun(t, d, "doctor", "--yes")
	writeFile(t, filepath.Join(d.Env.LibraryDir(), "rules", "short-commits.md"), "---\npromptstor:\n  id: ps_0000000000000000000000DR03\n---\nKeep commit subjects short.\n")
	var messages bytes.Buffer
	d.Stderr = &messages

	out, err := run(t, d, "doctor", "--json", "--yes")

	var code ExitCode
	if err != nil && !errors.As(err, &code) {
		t.Fatalf("doctor --json --yes: %v\n%s%s", err, out, messages.String())
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, out)
	}
	if !strings.Contains(messages.String(), "wrote ") {
		t.Errorf("stderr lacks the written files:\n%s", messages.String())
	}
}
