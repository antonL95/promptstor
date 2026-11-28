package adapter

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

const (
	ReasonProvidedBy  = "provided by "
	ReasonDefinedIn   = "conflict: defined in "
	ReasonOwnedCopy   = "; PromptStor's copy in %s currently overrides it"
	ReasonAdoptedCopy = "; your copy in %s, which PromptStor adopted, overrides it"
	reasonShadow      = ReasonDefinedIn + "%s with different content, which %s loads; not written. Change one of them or exclude the item for this tool"
	reasonStaleCopy   = ReasonDefinedIn + "%s with different content, which %s loads; it overrides %s, which matches the library"
)

func SameServer(a, b []byte) bool {
	left, okLeft := significantFields(a)
	right, okRight := significantFields(b)
	return okLeft && okRight && reflect.DeepEqual(left, right)
}

func significantFields(data []byte) (map[string]any, bool) {
	var fields map[string]any
	if json.Unmarshal(data, &fields) != nil || fields == nil {
		return nil, false
	}
	for key, value := range fields {
		if emptyValue(value) || value == false && key == "disabled" {
			delete(fields, key)
		}
	}
	return fields, true
}

func AdoptedCopy(reason string) bool {
	prefix, _, _ := strings.Cut(ReasonAdoptedCopy, "%s")
	return strings.Contains(reason, prefix)
}

func Provided(it Unsupported) bool { return strings.HasPrefix(it.Reason, ReasonProvidedBy) }

func IsShadowConflict(it Unsupported) bool { return strings.HasPrefix(it.Reason, ReasonDefinedIn) }

func ProvidedBy(path string) string { return ReasonProvidedBy + path }

func ProvidedOver(path, overrides string) string {
	return ProvidedBy(path) + " (overrides " + overrides + ")"
}

func ShadowConflict(path string, tool ToolID) string { return fmt.Sprintf(reasonShadow, path, tool) }

func StaleCopy(copyPath string, tool ToolID, overrides string) string {
	return fmt.Sprintf(reasonStaleCopy, copyPath, tool, overrides)
}
