package ads

import (
	"context"
	"regexp"
	"strings"
)

var leadTools = []Tool{
	{Name: "list_lead_sync_subscriptions", Handler: listLeadSyncSubscriptions},
	{Name: "manage_lead_sync_subscriptions", Writes: true, Destructive: true, Handler: manageLeadSyncSubscriptions},
}

var signingSecretRE = regexp.MustCompile(`^whsec_[A-Za-z0-9+/]{42}[AEIMQUYcgkosw048]=$`)

// listLeadSyncSubscriptions lists an ad account's subscriptions, or gets one by id.
func listLeadSyncSubscriptions(ctx context.Context, s *Server, a Args) (string, error) {
	if a.Has("subscription_id") == a.Has("ad_account_id") {
		return "", UserError("Provide exactly one of ad_account_id (list) or subscription_id (get).")
	}
	key, path := "ad_account_id", "/lead_sync_subscriptions"
	if a.Has("subscription_id") {
		key = "subscription_id"
	}
	if err := validateNonEmpty(key, a[key], 1, 256); err != nil {
		return "", err
	}
	var params map[string]any
	if key == "subscription_id" {
		path += "/" + pathID(a, key)
	} else {
		params = map[string]any{key: a[key]}
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, path, params) })
}

func manageLeadSyncSubscriptions(ctx context.Context, s *Server, a Args) (string, error) {
	action := a.StrOr("action", "undefined")
	switch action {
	case "create":
		return createLeadSyncSubscription(ctx, s, a)
	case "delete":
		if err := validateNonEmpty("subscription_id", a["subscription_id"], 1, 256); err != nil {
			return "", err
		}
		return s.apiCall(ctx, func(c API) (map[string]any, error) {
			return c.Delete(ctx, "/lead_sync_subscriptions/"+pathID(a, "subscription_id"))
		})
	}
	return "", errorf("Unknown action: %s", action)
}

func createLeadSyncSubscription(ctx context.Context, s *Server, a Args) (string, error) {
	if err := validateNonEmpty("ad_account_id", a["ad_account_id"], 1, 256); err != nil {
		return "", err
	}
	url, _ := a["destination_url"].(string)
	if len(url) <= len("https://") || len(url) > 2048 || !strings.HasPrefix(url, "https://") {
		return "", UserError("destination_url must be an https:// URL up to 2048 characters.")
	}
	body := map[string]any{"ad_account_id": a["ad_account_id"], "destination_url": url}
	if a.Has("signing_secret") {
		if secret, _ := a["signing_secret"].(string); !signingSecretRE.MatchString(secret) {
			return "", UserError("signing_secret must be a 50-character whsec_ Standard Webhooks secret; omit it to have one generated.")
		}
		body["signing_secret"] = a["signing_secret"]
	}
	key, generated, err := mutationKey(a)
	if err != nil {
		return "", err
	}
	return s.apiCallKeyed(ctx, key, generated, func(c API) (map[string]any, error) { return c.Post(ctx, "/lead_sync_subscriptions", body, key) })
}
