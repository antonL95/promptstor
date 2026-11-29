package doctor_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/antonL95/promptstor/internal/doctor"
	"github.com/antonL95/promptstor/internal/testenv"
)

func TestFirstRunWithoutPresenterUnchanged(t *testing.T) {
	env := fixtureHome(t)
	var out bytes.Buffer
	p := doctor.LinePrompter(strings.NewReader("\n\n"), &out, true, false)

	if _, err := doctor.Run(newEngine(t, env), p, &out, doctor.Options{}); err != nil {
		t.Fatalf("doctor: %v\n%s", err, out.String())
	}

	printed := bytes.ReplaceAll(out.Bytes(), []byte(env.Home), []byte("$HOME"))
	printed = regexp.MustCompile(`\d{8}T\d{6}Z-[0-9a-f]+`).ReplaceAll(printed, []byte("SNAPSHOT"))
	testenv.Golden(t, "testdata/golden/firstrun-lines.txt", printed)
}
