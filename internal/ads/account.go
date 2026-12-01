package ads

import (
	"context"
	"net/url"
)

var accountTools = []Tool{
	{Name: "get_account", Handler: getAccount},
}

func getAccount(ctx context.Context, s *Server, a Args) (string, error) {
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/ad_account", nil) })
}

// pathID escapes an id for use as a URL path segment.
func pathID(a Args, key string) string { return url.PathEscape(a.Str(key)) }

// listParams validates limit and returns the common cursor pagination params.
func listParams(a Args) (map[string]any, error) {
	limit := a.Num("limit", 20)
	if err := validateIntRange("limit", limit, 1, 500); err != nil {
		return nil, err
	}
	return optionalParams(map[string]any{
		"limit":  formatNumber(limit),
		"after":  a["after"],
		"before": a["before"],
		"order":  a.StrOr("order", "desc"),
	}), nil
}
