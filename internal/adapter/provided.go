package adapter

import (
	"fmt"
	"strings"
)

const (
	ReasonProvidedBy = "provided by "
	ReasonDefinedIn  = "conflict: defined in "
	reasonShadow     = ReasonDefinedIn + "%s with different content, which %s loads; not written. Change one of them or exclude the item for this tool"
)

func Provided(it Unsupported) bool { return strings.HasPrefix(it.Reason, ReasonProvidedBy) }

func IsShadowConflict(it Unsupported) bool { return strings.HasPrefix(it.Reason, ReasonDefinedIn) }

func ProvidedBy(path string) string { return ReasonProvidedBy + path }

func ShadowConflict(path string, tool ToolID) string { return fmt.Sprintf(reasonShadow, path, tool) }
