package policy

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/antonL95/promptstor/internal/fsx"
	"github.com/antonL95/promptstor/internal/library"
)

type KeptCopy struct {
	ItemID    library.ID `json:"item_id"`
	Copy      string     `json:"copy"`
	Overrides string     `json:"overrides_hash"`
}

type KeptCopies struct {
	List []KeptCopy `json:"kept"`
}

func LoadKeptCopies(path string) (KeptCopies, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return KeptCopies{}, nil
	}
	if err != nil {
		return KeptCopies{}, fmt.Errorf("load kept copies %s: %w", path, err)
	}
	var kept KeptCopies
	if err := json.Unmarshal(data, &kept); err != nil {
		return KeptCopies{}, fmt.Errorf("load kept copies %s: %w", path, err)
	}
	return kept, nil
}

func (k KeptCopies) Has(x KeptCopy) bool {
	return x.Overrides != "" && slices.Contains(k.List, x)
}

func (k *KeptCopies) Add(x KeptCopy) {
	k.List = slices.DeleteFunc(k.List, func(old KeptCopy) bool { return old.ItemID == x.ItemID && old.Copy == x.Copy })
	k.List = append(k.List, x)
}

func (k KeptCopies) Save(path string) error {
	sorted := slices.Clone(k.List)
	slices.SortFunc(sorted, func(x, y KeptCopy) int {
		return cmp.Or(cmp.Compare(x.ItemID, y.ItemID), cmp.Compare(x.Copy, y.Copy))
	})
	data, err := json.MarshalIndent(KeptCopies{List: sorted}, "", "  ")
	if err != nil {
		return fmt.Errorf("save kept copies %s: %w", path, err)
	}
	if err := fsx.WriteAtomic(filepath.Dir(path), path, append(data, '\n'), acksMode); err != nil {
		return fmt.Errorf("save kept copies %s: %w", path, err)
	}
	return nil
}
