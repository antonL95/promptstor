package doctor

import (
	"fmt"
	"slices"

	"github.com/antonL95/promptstor/internal/drift"
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/plan"
	"github.com/antonL95/promptstor/internal/secrets"
)

const (
	questionHandEdit = "%s was changed outside PromptStor (%s). What should happen?"
	handLeave        = "Leave it blocked"
	handPull         = "Keep the hand edit (pull it into the library)"
	handOverwrite    = "Overwrite with the library"
	handRelease      = "Keep the hand edit (stop managing it)"
	handRemove       = "Remove it anyway"

	warnSecretEdit     = "The hand edit in %s looks like it holds a secret. Keeping it stores that text in the library.\n"
	questionKeepSecret = "Keep it anyway?"
)

var (
	handEditOptions = []string{handLeave, handPull, handOverwrite}
	removalOptions  = []string{handLeave, handRelease, handRemove}
)

func (d *doctor) resolveHandEdit(f drift.Finding, s *staged) error {
	options := handEditOptions
	if f.Removal {
		options = removalOptions
	}
	at, err := d.p.Select(fmt.Sprintf(questionHandEdit, f.Path, f.Detail), options, 0)
	if err != nil {
		return err
	}
	unit := plan.UnitRef{Path: f.Path, Key: f.Key}
	switch options[at] {
	case handLeave:
		s.unresolved++
	case handPull:
		return d.keepHandEdit(f, s)
	case handRelease:
		s.releaseUnits = append(s.releaseUnits, unit)
	case handOverwrite, handRemove:
		s.overwrite = append(s.overwrite, unit)
	}
	return nil
}

func (d *doctor) keepHandEdit(f drift.Finding, s *staged) error {
	items, err := d.pullUnit(f)
	if err != nil {
		d.w.printf("cannot pull %s into the library: %v\n", f.Path, err)
		s.unresolved++
		return nil
	}
	if slices.ContainsFunc(items, func(si stagedItem) bool { return holdsSecret(si.it) }) {
		d.w.printf(warnSecretEdit, f.Path)
		ok, err := d.p.Confirm(questionKeepSecret, false)
		if err != nil {
			return err
		}
		if !ok {
			s.unresolved++
			return nil
		}
	}
	s.items = append(s.items, items...)
	return nil
}

func holdsSecret(it library.Item) bool {
	return secrets.TextHoldsLiteral(it.Body) || secrets.HoldsLiteral(it.Native)
}
