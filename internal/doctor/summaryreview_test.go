package doctor

import (
	"slices"
	"testing"

	"github.com/antonL95/promptstor/internal/preview"
)

func TestChangedLinesSkipsOnlyTheFileHeaders(t *testing.T) {
	diff := preview.UnifiedDiff("/x/file", []byte("---\n--flag\nsame\n"), []byte("same\n++x\n"))

	got := changedLines(diff)

	if want := []string{"----", "---flag", "+++x"}; !slices.Equal(got, want) {
		t.Errorf("changed lines %q, want %q from:\n%s", got, want, diff)
	}
}
