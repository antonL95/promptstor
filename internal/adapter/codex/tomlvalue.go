package codex

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

func tomlValue(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		return tomlString(typed), nil
	case bool:
		return strconv.FormatBool(typed), nil
	case int:
		return strconv.Itoa(typed), nil
	case int64:
		return strconv.FormatInt(typed, 10), nil
	case uint64:
		return strconv.FormatUint(typed, 10), nil
	case float64:
		if math.IsInf(typed, 0) || math.IsNaN(typed) {
			return "", fmt.Errorf("the number %v has no TOML form PromptStor writes", typed)
		}
		if typed == math.Trunc(typed) && math.Abs(typed) < 1e15 {
			return strconv.FormatFloat(typed, 'f', 1, 64), nil
		}
		return strconv.FormatFloat(typed, 'g', -1, 64), nil
	case []any:
		parts := make([]string, len(typed))
		for i, element := range typed {
			part, err := tomlValue(element)
			if err != nil {
				return "", err
			}
			parts[i] = part
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	case map[string]any:
		var pairs []string
		for _, key := range slices.Sorted(maps.Keys(typed)) {
			part, err := tomlValue(typed[key])
			if err != nil {
				return "", err
			}
			pairs = append(pairs, tomlKey(key)+" = "+part)
		}
		if len(pairs) == 0 {
			return "{}", nil
		}
		return "{ " + strings.Join(pairs, ", ") + " }", nil
	default:
		return "", fmt.Errorf("a %T value has no TOML form PromptStor writes", value)
	}
}
