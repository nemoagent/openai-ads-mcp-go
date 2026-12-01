package ads

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// UserError is a validation failure reported back to the model as
// {"error":true,"message":...}.
type UserError string

func (e UserError) Error() string { return string(e) }

func errorf(format string, a ...any) error { return UserError(fmt.Sprintf(format, a...)) }

// ErrorText renders any error the way the TypeScript server does.
func ErrorText(err error) string {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return badRequest(apiErr.Detail)
	}
	return badRequest(err.Error())
}

func badRequest(message string) string {
	raw, _ := json.Marshal(map[string]any{"error": true, "message": message})
	return string(raw)
}

// Args is the raw tool argument object.
type Args map[string]any

// Has reports whether key is present and not null.
func (a Args) Has(key string) bool { return a[key] != nil }

// Str returns the argument as a string ("" when absent).
func (a Args) Str(key string) string {
	if !a.Has(key) {
		return ""
	}
	return stringify(a[key])
}

// StrOr returns the argument or def when absent.
func (a Args) StrOr(key, def string) string {
	if !a.Has(key) {
		return def
	}
	return stringify(a[key])
}

// True mirrors `args[key] === true`.
func (a Args) True(key string) bool {
	b, ok := a[key].(bool)
	return ok && b
}

// Num mirrors JavaScript Number(args[key] ?? def); NaN when unparsable.
func (a Args) Num(key string, def float64) float64 {
	if !a.Has(key) {
		return def
	}
	return toNumber(a[key])
}

// Truthy mirrors JavaScript Boolean(args[key]).
func (a Args) Truthy(key string) bool {
	switch v := a[key].(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case float64:
		return v != 0 && !math.IsNaN(v)
	}
	return true
}

func toNumber(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return math.NaN()
		}
		return f
	case bool:
		if n {
			return 1
		}
		return 0
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return math.NaN()
		}
		return f
	}
	return math.NaN()
}

func stringify(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case float64:
		return formatNumber(val)
	case int:
		return strconv.Itoa(val)
	case bool:
		return strconv.FormatBool(val)
	case nil:
		return ""
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

func formatNumber(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func isRecord(v any) bool {
	_, ok := v.(map[string]any)
	return ok
}

func validateIntRange(name string, value, minimum, maximum float64) error {
	if math.IsNaN(value) || value < minimum || value > maximum {
		return errorf("%s must be between %s and %s.", name, formatNumber(minimum), formatNumber(maximum))
	}
	return nil
}

func validateNonEmpty(name string, value any, minimum, maximum int) error {
	s, ok := value.(string)
	if !ok {
		return errorf("%s is required.", name)
	}
	n := len([]rune(strings.TrimSpace(s)))
	if n < minimum || n > maximum {
		return errorf("%s must be %d-%d characters.", name, minimum, maximum)
	}
	return nil
}

func requireID(a Args, name string) error { return validateNonEmpty(name, a[name], 1, 500) }

func validateOption(name, value string, allowed ...string) error {
	for _, item := range allowed {
		if item == value {
			return nil
		}
	}
	sorted := append([]string(nil), allowed...)
	sort.Strings(sorted)
	return errorf("Invalid %s: %s. Allowed values: %s.", name, value, strings.Join(sorted, ", "))
}

func coerceJSON(value any, name string) (any, error) {
	s, ok := value.(string)
	if !ok {
		return value, nil
	}
	var out any
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, errorf("%s must be valid JSON when passed as a string: %s.", name, err.Error())
	}
	return out, nil
}

func coerceMapping(value any, name string) (map[string]any, error) {
	parsed, err := coerceJSON(value, name)
	if err != nil {
		return nil, err
	}
	m, ok := parsed.(map[string]any)
	if !ok {
		return nil, errorf("%s must be an object.", name)
	}
	return m, nil
}

// coerceList accepts a list, a JSON array string or a comma-separated string.
// It returns nil, nil when value is absent.
func coerceList(value any, name string) ([]any, error) {
	if value == nil {
		return nil, nil
	}
	if s, ok := value.(string); ok {
		s = strings.TrimSpace(s)
		if s == "" {
			return []any{}, nil
		}
		if !strings.HasPrefix(s, "[") {
			out := []any{}
			for _, part := range strings.Split(s, ",") {
				if part = strings.TrimSpace(part); part != "" {
					out = append(out, part)
				}
			}
			return out, nil
		}
		parsed, err := coerceJSON(s, name)
		if err != nil {
			return nil, err
		}
		value = parsed
	}
	list, ok := value.([]any)
	if !ok {
		return nil, errorf("%s must be a list or a comma-separated string.", name)
	}
	return list, nil
}

func coerceStringList(value any, name string) ([]string, error) {
	items, err := coerceList(value, name)
	if err != nil || items == nil {
		return nil, err
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return nil, errorf("%s must contain only non-empty strings.", name)
		}
		out = append(out, strings.TrimSpace(s))
	}
	return out, nil
}

// jsonQueryList encodes objects as JSON strings for repeated query params.
func jsonQueryList(value any, name string) ([]string, error) {
	items, err := coerceList(value, name)
	if err != nil || items == nil {
		return nil, err
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		switch v := item.(type) {
		case string:
			s := strings.TrimSpace(v)
			if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") {
				parsed, err := coerceJSON(s, name)
				if err != nil {
					return nil, err
				}
				raw, _ := json.Marshal(parsed)
				s = string(raw)
			}
			out = append(out, s)
		case map[string]any:
			raw, _ := json.Marshal(v)
			out = append(out, string(raw))
		default:
			return nil, errorf("%s must contain strings or objects.", name)
		}
	}
	return out, nil
}

// optionalParams drops nil values.
func optionalParams(in map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range in {
		if v != nil {
			out[k] = v
		}
	}
	return out
}

func usdToMicros(v float64) int64 { return int64(math.Floor(v*1_000_000 + 0.5)) }

func budgetGuard(budgetUSD, ceiling float64, confirm bool) error {
	if math.IsNaN(budgetUSD) || budgetUSD < 1 {
		return UserError("budget_usd must be at least 1.00 USD.")
	}
	if budgetUSD > ceiling && !confirm {
		return errorf("budget_usd is %s, above the configured ceiling of %s USD. Pass confirm_budget=True to confirm this spend limit.",
			formatNumber(budgetUSD), formatNumber(ceiling))
	}
	return nil
}

func validateIdempotencyKey(value any) (string, error) {
	if value == nil {
		return "", nil
	}
	s, ok := value.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return "", UserError("idempotency_key must contain at least one non-whitespace character.")
	}
	key := strings.TrimSpace(s)
	if len([]rune(key)) > 255 {
		return "", UserError("idempotency_key must be at most 255 characters.")
	}
	return key, nil
}

var unsafeSuffix = regexp.MustCompile(`[^a-zA-Z0-9_.:-]`)

func childIdempotencyKey(parent, suffix string) string {
	if parent == "" {
		return ""
	}
	safe := unsafeSuffix.ReplaceAllString(suffix, "_")
	if len(safe) > 80 {
		safe = safe[:80]
	}
	if safe == "" {
		safe = "child"
	}
	if candidate := parent + ":" + safe; len(candidate) <= 255 {
		return candidate
	}
	sum := sha256.Sum256([]byte(parent + ":" + safe))
	return "openai-ads-mcp:" + safe + ":" + hex.EncodeToString(sum[:])[:32]
}

func rejectActivationStatus(status, context string) error {
	if status == "active" {
		return errorf("%s does not accept status='active'. Use the matching set_*_state tool to activate explicitly after review.", context)
	}
	return nil
}

func validateUnixTime(name string, value any) error {
	if value == nil {
		return nil
	}
	return validateIntRange(name, toNumber(value), 946684800, 4102444800)
}

func extractID(value map[string]any, keys ...string) string {
	for _, key := range keys {
		if s, ok := value[key].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

var now = time.Now

func conversionTimeBoundsMs() (int64, int64) {
	n := now().UnixMilli()
	return n - 7*24*60*60*1000, n + 10*60*1000
}
