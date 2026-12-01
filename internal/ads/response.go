package ads

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const (
	responseCharBudget = 60_000
	conciseListHead    = 50
)

var heavyFields = map[string]bool{"raw": true, "raw_response": true, "raw_results": true, "html": true, "request": true, "response": true}

// compact removes null values recursively.
func compact(v any) any {
	switch val := v.(type) {
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = compact(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			if item != nil {
				out[k] = compact(item)
			}
		}
		return out
	}
	return v
}

func serialise(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(compact(v)); err != nil {
		return badRequest("Could not encode response: " + err.Error())
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func ok(v any) string { return serialise(v) }

// okSized trims large responses to the context budget and optionally applies
// the concise view.
func okSized(v map[string]any, responseFormat, followUp string) string {
	data := v
	var notes []string
	if responseFormat == "concise" {
		var note string
		data, note = toConcise(data)
		if note != "" {
			notes = append(notes, note)
		}
	}
	data, note := enforceBudget(data)
	if note != "" {
		notes = append(notes, note)
	}
	if len(notes) > 0 {
		out := make(map[string]any, len(data)+1)
		for k, item := range data {
			out[k] = item
		}
		resp := map[string]any{"note": strings.Join(notes, " ")}
		if followUp != "" {
			resp["more"] = followUp
		}
		out["_response"] = resp
		data = out
	}
	return ok(data)
}

func toConcise(data map[string]any) (map[string]any, string) {
	fields, items := 0, 0
	var walk func(any) any
	walk = func(v any) any {
		switch val := v.(type) {
		case []any:
			if len(val) > conciseListHead {
				items += len(val) - conciseListHead
				val = val[:conciseListHead]
			}
			out := make([]any, len(val))
			for i, item := range val {
				out[i] = walk(item)
			}
			return out
		case map[string]any:
			out := map[string]any{}
			for k, item := range val {
				if heavyFields[k] {
					fields++
					continue
				}
				out[k] = walk(item)
			}
			return out
		}
		return v
	}
	slim := walk(data).(map[string]any)
	if fields == 0 && items == 0 {
		return slim, ""
	}
	var bits []string
	if items > 0 {
		bits = append(bits, fmt.Sprintf("capped long lists to the first %d (%d items held back)", conciseListHead, items))
	}
	if fields > 0 {
		bits = append(bits, fmt.Sprintf("dropped %d verbose field(s)", fields))
	}
	return slim, "Concise view: " + strings.Join(bits, " and ") + ". Pass response_format='detailed' for the full payload."
}

type listField struct {
	container map[string]any
	key       string
	list      []any
}

func collectListFields(v any, out *[]listField) {
	switch val := v.(type) {
	case []any:
		for _, item := range val {
			collectListFields(item, out)
		}
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			switch item := val[k].(type) {
			case []any:
				*out = append(*out, listField{val, k, item})
				collectListFields(item, out)
			case map[string]any:
				collectListFields(item, out)
			}
		}
	}
}

func enforceBudget(data map[string]any) (map[string]any, string) {
	if len(serialise(data)) <= responseCharBudget {
		return data, ""
	}
	working := deepCopy(data).(map[string]any)
	dropped := map[string]int{}
	var order []string
	for i := 0; i < 80; i++ {
		var fields []listField
		collectListFields(working, &fields)
		if len(fields) == 0 {
			break
		}
		best := fields[0]
		bestSize := len(serialise(best.list))
		for _, f := range fields[1:] {
			if size := len(serialise(f.list)); size > bestSize {
				best, bestSize = f, size
			}
		}
		if len(best.list) <= 1 {
			break
		}
		keep := max(1, len(best.list)/2)
		if _, seen := dropped[best.key]; !seen {
			order = append(order, best.key)
		}
		dropped[best.key] += len(best.list) - keep
		best.container[best.key] = best.list[:keep]
		if len(serialise(working)) <= responseCharBudget {
			break
		}
	}
	if len(dropped) == 0 {
		return working, ""
	}
	parts := make([]string, len(order))
	for i, key := range order {
		parts[i] = fmt.Sprintf("%d from '%s'", dropped[key], key)
	}
	return working, "Trimmed to fit the context budget: dropped " + strings.Join(parts, ", ") + ". Narrow the query or page with cursors."
}

func deepCopy(v any) any {
	switch val := v.(type) {
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = deepCopy(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[k] = deepCopy(item)
		}
		return out
	}
	return v
}
