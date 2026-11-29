package doctor

import (
	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/policy"
)

func (d *doctor) acknowledgeImported(s *firstRunState) error {
	acks, err := policy.LoadAcks(d.e.Env.AcksPath())
	if err != nil {
		return err
	}
	added := false
	for _, c := range s.cands {
		if !c.kept() || !c.stored || c.it.Kind != library.KindPermission {
			continue
		}
		hash := library.ContentHash(c.it)
		for _, tool := range c.sources {
			acks.Add(policy.Ack{ItemID: c.it.ID, Tool: tool, Hash: hash, At: d.now().UTC()})
			added = true
		}
	}
	_, named := summaryNotes(s.choices)
	for _, ch := range s.choices.items {
		if d.opt.JSON || !sharedDeny(ch) || !ch.cand.kept() || !ch.cand.stored {
			continue
		}
		hash := library.ContentHash(ch.cand.it)
		for _, tool := range union(ch.partly, ch.unsupported) {
			if !named[tool] {
				continue
			}
			acks.Add(policy.Ack{ItemID: ch.cand.it.ID, Tool: tool, Hash: hash, At: d.now().UTC()})
			added = true
		}
	}
	if added {
		s.importAcks = &acks
	}
	return nil
}

func (d *doctor) saveImportAcks(s *firstRunState) error {
	if s.importAcks == nil || d.opt.DryRun {
		return nil
	}
	return s.importAcks.Save(d.e.Env.AcksPath())
}
