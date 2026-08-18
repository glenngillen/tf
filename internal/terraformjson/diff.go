// SPDX-License-Identifier: GPL-3.0-only

package terraformjson

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
)

type DiffLine struct {
	Kind   string
	Path   string
	Before string
	After  string
}

type missingValue struct{}

var missing = missingValue{}

func Diff(change ResourceChange) []DiffLine {
	var lines []DiffLine
	walkDiff(&lines, "", change.Change.Before, change.Change.After, change.Change.AfterUnknown, change.Change.BeforeSensitive, change.Change.AfterSensitive)
	return lines
}

func walkDiff(lines *[]DiffLine, path string, before, after, unknown, beforeSensitive, afterSensitive any) {
	if maskTrue(beforeSensitive) || maskTrue(afterSensitive) {
		appendSensitive(lines, path, before, after)
		return
	}
	if maskTrue(unknown) {
		appendLeaf(lines, path, before, "(known after apply)", false)
		return
	}

	beforeMap, beforeIsMap := before.(map[string]any)
	afterMap, afterIsMap := after.(map[string]any)
	if beforeIsMap || afterIsMap {
		keys := make(map[string]struct{})
		for key := range beforeMap {
			keys[key] = struct{}{}
		}
		for key := range afterMap {
			keys[key] = struct{}{}
		}
		ordered := make([]string, 0, len(keys))
		for key := range keys {
			ordered = append(ordered, key)
		}
		sort.Strings(ordered)
		for _, key := range ordered {
			walkDiff(lines, joinPath(path, key), mapValue(beforeMap, key), mapValue(afterMap, key), maskValue(unknown, key), maskValue(beforeSensitive, key), maskValue(afterSensitive, key))
		}
		return
	}

	beforeList, beforeIsList := before.([]any)
	afterList, afterIsList := after.([]any)
	if beforeIsList || afterIsList {
		length := max(len(beforeList), len(afterList))
		for index := 0; index < length; index++ {
			walkDiff(lines, fmt.Sprintf("%s[%d]", path, index), listValue(beforeList, index), listValue(afterList, index), listMaskValue(unknown, index), listMaskValue(beforeSensitive, index), listMaskValue(afterSensitive, index))
		}
		return
	}

	appendLeaf(lines, path, before, after, unknown)
}

func appendSensitive(lines *[]DiffLine, path string, before, after any) {
	_, beforeMissing := before.(missingValue)
	_, afterMissing := after.(missingValue)
	switch {
	case beforeMissing && afterMissing:
		return
	case beforeMissing:
		*lines = append(*lines, DiffLine{Kind: "create", Path: displayPath(path), After: "(sensitive value)"})
	case afterMissing:
		*lines = append(*lines, DiffLine{Kind: "delete", Path: displayPath(path), Before: "(sensitive value)"})
	case !reflect.DeepEqual(before, after):
		*lines = append(*lines, DiffLine{Kind: "update", Path: displayPath(path), Before: "(sensitive value)", After: "(sensitive value)"})
	}
}

func appendLeaf(lines *[]DiffLine, path string, before, after, unknown any) {
	if _, ok := before.(missingValue); ok {
		if _, afterMissing := after.(missingValue); afterMissing {
			return
		}
		*lines = append(*lines, DiffLine{Kind: "create", Path: displayPath(path), After: formatValue(after)})
		return
	}
	if _, ok := after.(missingValue); ok {
		*lines = append(*lines, DiffLine{Kind: "delete", Path: displayPath(path), Before: formatValue(before)})
		return
	}
	if maskTrue(unknown) {
		after = "(known after apply)"
	}
	if reflect.DeepEqual(before, after) {
		return
	}
	*lines = append(*lines, DiffLine{Kind: "update", Path: displayPath(path), Before: formatValue(before), After: formatValue(after)})
}

func mapValue(values map[string]any, key string) any {
	if values == nil {
		return missing
	}
	value, ok := values[key]
	if !ok {
		return missing
	}
	return value
}

func listValue(values []any, index int) any {
	if index >= len(values) {
		return missing
	}
	return values[index]
}

func maskValue(mask any, key string) any {
	values, ok := mask.(map[string]any)
	if !ok {
		return nil
	}
	return values[key]
}

func listMaskValue(mask any, index int) any {
	values, ok := mask.([]any)
	if !ok || index >= len(values) {
		return nil
	}
	return values[index]
}

func maskTrue(mask any) bool {
	value, ok := mask.(bool)
	return ok && value
}

func joinPath(parent, child string) string {
	if parent == "" {
		return child
	}
	return parent + "." + child
}

func displayPath(path string) string {
	if path == "" {
		return "(value)"
	}
	return path
}

func formatValue(value any) string {
	if text, ok := value.(string); ok {
		if text == "(known after apply)" || text == "(sensitive value)" {
			return text
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	return string(encoded)
}
