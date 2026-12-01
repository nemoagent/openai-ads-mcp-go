package ads

import (
	"reflect"
	"strings"
	"testing"
)

func TestCoerceList(t *testing.T) {
	tests := []struct {
		name    string
		in      any
		want    []any
		wantErr string
	}{
		{"nil", nil, nil, ""},
		{"empty string", "  ", []any{}, ""},
		{"comma string", " a, b ,,c ", []any{"a", "b", "c"}, ""},
		{"json array", `["a", {"k": 1}]`, []any{"a", map[string]any{"k": float64(1)}}, ""},
		{"list", []any{"x"}, []any{"x"}, ""},
		{"bad json", `[a`, nil, "ids must be valid JSON when passed as a string: "},
		{"number", 5.0, nil, "ids must be a list or a comma-separated string."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := coerceList(tc.in, "ids")
			switch {
			case tc.wantErr != "":
				if err == nil || !strings.HasPrefix(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want prefix %q", err, tc.wantErr)
				}
			case err != nil || !reflect.DeepEqual(got, tc.want):
				t.Fatalf("got %#v, %v; want %#v", got, err, tc.want)
			}
		})
	}
}

func TestCoerceStringListRejectsBlank(t *testing.T) {
	if _, err := coerceStringList([]any{"a", " "}, "ids"); err == nil || err.Error() != "ids must contain only non-empty strings." {
		t.Fatalf("err = %v", err)
	}
	got, err := coerceStringList("a, b", "ids")
	if err != nil || !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestChildIdempotencyKey(t *testing.T) {
	if got := childIdempotencyKey("", "campaign"); got != "" {
		t.Errorf("empty parent: %q", got)
	}
	if got := childIdempotencyKey("tree-1", "ad_0"); got != "tree-1:ad_0" {
		t.Errorf("got %q", got)
	}
	if got := childIdempotencyKey("tree-1", "a b/c"); got != "tree-1:a_b_c" {
		t.Errorf("unsafe chars: %q", got)
	}
	long := strings.Repeat("p", 260)
	a, b := childIdempotencyKey(long, "ad_0"), childIdempotencyKey(long, "ad_1")
	if len(a) > 255 || !strings.HasPrefix(a, "openai-ads-mcp:ad_0:") || a == b {
		t.Errorf("long parent: %q vs %q", a, b)
	}
	if a != childIdempotencyKey(long, "ad_0") {
		t.Error("hashed key must be deterministic")
	}
}

func TestOkSizedTrimsWithNotes(t *testing.T) {
	big := make([]any, 40)
	for i := range big {
		big[i] = map[string]any{"i": i, "pad": strings.Repeat("x", 2000)}
	}
	small := okSized(map[string]any{"data": []any{map[string]any{"a": 1}}}, "full", "more")
	if strings.Contains(small, "_response") {
		t.Errorf("small payload must be untouched: %s", small)
	}

	out := okSized(map[string]any{"data": big}, "full", "Use cursors.")
	if len(out) > responseCharBudget+500 {
		t.Errorf("response is %d chars, budget %d", len(out), responseCharBudget)
	}
	parsed := mustJSON(t, out)
	note := sub(t, parsed, "_response", "note").(string)
	if !strings.HasPrefix(note, "Trimmed to fit the context budget: dropped ") || !strings.Contains(note, "from 'data'") {
		t.Errorf("note = %q", note)
	}
	if sub(t, parsed, "_response", "more") != "Use cursors." {
		t.Errorf("_response = %v", parsed["_response"])
	}
	if n := len(parsed["data"].([]any)); n < 1 || n >= 40 {
		t.Errorf("kept %d items", n)
	}
}

func TestOkSizedConcise(t *testing.T) {
	items := make([]any, 60)
	for i := range items {
		items[i] = map[string]any{"i": i, "raw": "heavy"}
	}
	out := mustJSON(t, okSized(map[string]any{"data": items}, "concise", ""))
	if n := len(out["data"].([]any)); n != conciseListHead {
		t.Errorf("kept %d, want %d", n, conciseListHead)
	}
	if strings.Contains(mustMarshal(out["data"]), "raw") {
		t.Error("heavy fields must be dropped")
	}
	note := sub(t, out, "_response", "note").(string)
	if !strings.Contains(note, "capped long lists to the first 50 (10 items held back)") {
		t.Errorf("note = %q", note)
	}
	if _, has := sub(t, out, "_response").(map[string]any)["more"]; has {
		t.Error("no follow-up expected")
	}
}

func TestSerialiseDropsNullsKeepsHTML(t *testing.T) {
	got := ok(map[string]any{"a": nil, "b": "<&>", "c": []any{map[string]any{"d": nil}}})
	if got != `{"b":"<&>","c":[{}]}` {
		t.Errorf("got %s", got)
	}
}

func TestValidators(t *testing.T) {
	if err := validateIntRange("limit", 0, 1, 500); err == nil || err.Error() != "limit must be between 1 and 500." {
		t.Errorf("err = %v", err)
	}
	if err := validateOption("state", "x", "pause", "activate"); err == nil || err.Error() != "Invalid state: x. Allowed values: activate, pause." {
		t.Errorf("err = %v", err)
	}
	if err := validateNonEmpty("name", "ab", 3, 10); err == nil || err.Error() != "name must be 3-10 characters." {
		t.Errorf("err = %v", err)
	}
	if err := validateNonEmpty("name", nil, 3, 10); err == nil || err.Error() != "name is required." {
		t.Errorf("err = %v", err)
	}
	if got := usdToMicros(1.005); got != 1_005_000 {
		t.Errorf("usdToMicros = %d", got)
	}
}

func TestJSONQueryList(t *testing.T) {
	got, err := jsonQueryList([]any{map[string]any{"field": "spend"}, ` {"a": 1} `, "plain"}, "filters")
	want := []string{`{"field":"spend"}`, `{"a":1}`, "plain"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
}
