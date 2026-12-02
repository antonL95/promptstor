package adapter

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/antonL95/promptstor/internal/library"
	"github.com/antonL95/promptstor/internal/secrets"
)

const (
	NoteServerSecret     = "server %s: field %s holds a literal secret; not imported"
	reasonForeignNative  = "holds %s settings (%s) that %s cannot carry; set the server up by hand"
	reasonNativeNotTable = "native %s settings must be a map of fields"
)

var optionalServerFields = []string{"startup_timeout_sec", "tool_timeout_sec", "timeout", "enabled", "disabled"}

func NativeServerFields(fields map[string]any, known []string) (map[string]any, []string) {
	native := map[string]any{}
	var secret []string
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		if slices.Contains(known, field) {
			continue
		}
		if secrets.HoldsLiteral(map[string]any{field: fields[field]}) {
			secret = append(secret, field)
			continue
		}
		native[field] = plainValue(fields[field])
	}
	if len(native) == 0 {
		native = nil
	}
	return native, secret
}

func WithEmptyFields(native, fields map[string]any, names []string) map[string]any {
	for _, name := range names {
		value, present := fields[name]
		if !present || !emptyValue(value) {
			continue
		}
		if native == nil {
			native = map[string]any{}
		}
		native[name] = plainValue(value)
	}
	return native
}

func KeepTransportEmptyFields(native map[string]any, transport string, stdio, remote []string) map[string]any {
	valid := remote
	if transport == "stdio" {
		valid = stdio
	}
	return KeepEmptyFieldsFor(native, slices.Concat(stdio, remote), valid)
}

func KeepEmptyFieldsFor(native map[string]any, carried, valid []string) map[string]any {
	kept := maps.Clone(native)
	for key, value := range native {
		if emptyValue(value) && slices.Contains(carried, key) && !slices.Contains(valid, key) {
			delete(kept, key)
		}
	}
	return kept
}

func WithEmptyRawFields(native map[string]any, fields map[string]json.RawMessage, names []string) map[string]any {
	decoded := map[string]any{}
	for _, name := range names {
		var value any
		if raw, present := fields[name]; present && json.Unmarshal(raw, &value) == nil {
			decoded[name] = value
		}
	}
	return WithEmptyFields(native, decoded, names)
}

func emptyValue(value any) bool {
	switch typed := value.(type) {
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

func plainValue(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if whole, err := typed.Int64(); err == nil {
			return whole
		}
		if real, err := typed.Float64(); err == nil {
			return real
		}
		return typed.String()
	case []any:
		out := make([]any, len(typed))
		for i, element := range typed {
			out[i] = plainValue(element)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, element := range typed {
			out[key] = plainValue(element)
		}
		return out
	default:
		return value
	}
}

func WithNative(it library.Item, tool string, native map[string]any) library.Item {
	if len(native) > 0 {
		it.Native = map[string]any{tool: native}
	}
	return it
}

func WithNativeFields(rendered any, native map[string]any) (any, error) {
	if len(native) == 0 {
		return rendered, nil
	}
	encoded, err := json.Marshal(rendered)
	if err != nil {
		return nil, fmt.Errorf("encode server: %w", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return nil, fmt.Errorf("decode server: %w", err)
	}
	for field, value := range native {
		if _, set := fields[field]; !set {
			fields[field] = value
		}
	}
	return fields, nil
}

func ExistingExtras(existing map[string]any, known []string, native map[string]any) []string {
	var extra []string
	for _, field := range slices.Sorted(maps.Keys(existing)) {
		if _, carried := native[field]; !carried && !slices.Contains(known, field) {
			extra = append(extra, field)
		}
	}
	return extra
}

func ServerNative(it library.Item, tool string) (map[string]any, string) {
	var own map[string]any
	if value, found := it.Native[tool]; found {
		fields, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Sprintf(reasonNativeNotTable, tool)
		}
		own = fields
	}
	for _, other := range slices.Sorted(maps.Keys(it.Native)) {
		if other == tool {
			continue
		}
		fields, _ := it.Native[other].(map[string]any)
		var needed []string
		for _, field := range slices.Sorted(maps.Keys(fields)) {
			if _, carried := own[field]; !carried && !slices.Contains(optionalServerFields, field) && !emptyValue(fields[field]) {
				needed = append(needed, field)
			}
		}
		if len(needed) > 0 {
			return nil, fmt.Sprintf(reasonForeignNative, other, strings.Join(needed, ", "), tool)
		}
	}
	return own, ""
}
