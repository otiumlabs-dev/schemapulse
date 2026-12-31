package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type Severity string

const (
	SeverityBreaking    Severity = "breaking"
	SeverityNonBreaking Severity = "non_breaking"
)

type ChangeKind string

const (
	ChangeFieldRemoved  ChangeKind = "field_removed"
	ChangeTypeChanged   ChangeKind = "type_changed"
	ChangeBecameNull    ChangeKind = "became_nullable"
	ChangeArrayChanged  ChangeKind = "array_item_changed"
	ChangeFieldAdded    ChangeKind = "field_added"
	ChangeNoLongerNull  ChangeKind = "no_longer_nullable"
)

type Change struct {
	Path     string     `json:"path"`
	Kind     ChangeKind `json:"kind"`
	Severity Severity   `json:"severity"`
	OldType  string     `json:"old_type,omitempty"`
	NewType  string     `json:"new_type,omitempty"`
	Message  string     `json:"message"`
}

type DiffReport struct {
	BreakingCount    int      `json:"breaking_count"`
	NonBreakingCount int      `json:"non_breaking_count"`
	HasBreaking      bool     `json:"has_breaking"`
	Changes          []Change `json:"changes"`
}

// ParseJSON decodes JSON bytes into generic values while preserving number types accurately.
func ParseJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("schema: invalid json: %w", err)
	}
	return v, nil
}

// Compare computes structural diffs between baseline and current JSON values.
func Compare(baseline, current any) DiffReport {
	var changes []Change
	compareNode("$", baseline, current, &changes)

	sort.Slice(changes, func(i, j int) bool {
		if changes[i].Severity != changes[j].Severity {
			return changes[i].Severity == SeverityBreaking
		}
		if changes[i].Path != changes[j].Path {
			return changes[i].Path < changes[j].Path
		}
		return changes[i].Kind < changes[j].Kind
	})

	rep := DiffReport{Changes: changes}
	for _, c := range changes {
		if c.Severity == SeverityBreaking {
			rep.BreakingCount++
		} else {
			rep.NonBreakingCount++
		}
	}
	rep.HasBreaking = rep.BreakingCount > 0
	return rep
}

func compareNode(path string, oldVal, newVal any, out *[]Change) {
	ot := jsonType(oldVal)
	nt := jsonType(newVal)

	if ot != nt {
		if nt == "null" && ot != "null" {
			*out = append(*out, Change{
				Path:     path,
				Kind:     ChangeBecameNull,
				Severity: SeverityBreaking,
				OldType:  ot,
				NewType:  nt,
				Message:  fmt.Sprintf("%s changed from %s to null", path, ot),
			})
			return
		}
		if ot == "null" && nt != "null" {
			*out = append(*out, Change{
				Path:     path,
				Kind:     ChangeNoLongerNull,
				Severity: SeverityNonBreaking,
				OldType:  ot,
				NewType:  nt,
				Message:  fmt.Sprintf("%s changed from null to %s", path, nt),
			})
			return
		}
		*out = append(*out, Change{
			Path:     path,
			Kind:     ChangeTypeChanged,
			Severity: SeverityBreaking,
			OldType:  ot,
			NewType:  nt,
			Message:  fmt.Sprintf("%s type changed from %s to %s", path, ot, nt),
		})
		return
	}

	switch ot {
	case "object":
		oldObj := oldVal.(map[string]any)
		newObj := newVal.(map[string]any)
		keys := make(map[string]struct{}, len(oldObj)+len(newObj))
		for k := range oldObj {
			keys[k] = struct{}{}
		}
		for k := range newObj {
			keys[k] = struct{}{}
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			childPath := path + "." + k
			ov, hasOld := oldObj[k]
			nv, hasNew := newObj[k]
			if hasOld && !hasNew {
				*out = append(*out, Change{
					Path:     childPath,
					Kind:     ChangeFieldRemoved,
					Severity: SeverityBreaking,
					OldType:  jsonType(ov),
					Message:  fmt.Sprintf("Field removed: %s (was %s)", childPath, jsonType(ov)),
				})
				continue
			}
			if !hasOld && hasNew {
				*out = append(*out, Change{
					Path:     childPath,
					Kind:     ChangeFieldAdded,
					Severity: SeverityNonBreaking,
					NewType:  jsonType(nv),
					Message:  fmt.Sprintf("Field added: %s (%s)", childPath, jsonType(nv)),
				})
				continue
			}
			compareNode(childPath, ov, nv, out)
		}
	case "array":
		oldArr := oldVal.([]any)
		newArr := newVal.([]any)
		if len(oldArr) == 0 || len(newArr) == 0 {
			return
		}
		oldItemType := arraySignature(oldArr)
		newItemType := arraySignature(newArr)
		if oldItemType == "object" && newItemType == "object" {
			compareNode(path+"[]", mergeObjects(oldArr), mergeObjects(newArr), out)
			return
		}
		if oldItemType != newItemType {
			*out = append(*out, Change{
				Path:     path + "[]",
				Kind:     ChangeArrayChanged,
				Severity: SeverityBreaking,
				OldType:  oldItemType,
				NewType:  newItemType,
				Message:  fmt.Sprintf("%s item type changed from %s to %s", path, oldItemType, newItemType),
			})
		}
	}
}

func mergeObjects(arr []any) map[string]any {
	merged := map[string]any{}
	for _, el := range arr {
		m, ok := el.(map[string]any)
		if !ok {
			continue
		}
		for k, v := range m {
			if _, exists := merged[k]; !exists || merged[k] == nil {
				merged[k] = v
			}
		}
	}
	return merged
}

func arraySignature(arr []any) string {
	seen := map[string]bool{}
	for _, el := range arr {
		seen[jsonType(el)] = true
	}
	types := make([]string, 0, len(seen))
	for k := range seen {
		types = append(types, k)
	}
	sort.Strings(types)
	return strings.Join(types, "|")
}

func jsonType(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		if x == float64(int64(x)) {
			return "integer"
		}
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return "unknown"
	}
}

// InferJSONSchema generates a Draft 2020-12 JSON Schema for a sample JSON value.
func InferJSONSchema(v any) map[string]any {
	doc := inferNode(v)
	doc["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	return doc
}

func inferNode(v any) map[string]any {
	t := jsonType(v)
	switch t {
	case "object":
		m := v.(map[string]any)
		props := make(map[string]any, len(m))
		req := make([]string, 0, len(m))
		for k, val := range m {
			props[k] = inferNode(val)
			req = append(req, k)
		}
		sort.Strings(req)
		return map[string]any{
			"type":       "object",
			"properties": props,
			"required":   req,
		}
	case "array":
		arr := v.([]any)
		if len(arr) == 0 {
			return map[string]any{"type": "array"}
		}
		if jsonType(arr[0]) == "object" {
			return map[string]any{
				"type":  "array",
				"items": inferNode(mergeObjects(arr)),
			}
		}
		return map[string]any{
			"type":  "array",
			"items": inferNode(arr[0]),
		}
	default:
		return map[string]any{"type": t}
	}
}
