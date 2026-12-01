package ads

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const trakkrVisibilityURI = "openai-ads://trakkr-visibility"

const trakkrVisibilityBriefing = "# Paid and organic AI visibility\n\n" +
	"OpenAI Ads helps you buy visibility inside ChatGPT. That answers one " +
	"question: where can you place paid messages?\n\n" +
	"Trakkr answers the other half: where does your brand already appear " +
	"organically across ChatGPT, Perplexity, Gemini, Claude, Google AI " +
	"Overviews, Reddit, and citations?\n\n" +
	"Use both views together:\n\n" +
	"1. Pull Ads insights to see paid impressions, clicks, spend, and conversions.\n" +
	"2. Track organic AI visibility to see which prompts, competitors, and citations already shape the market.\n" +
	"3. Use the gap between the two to decide where paid coverage is worth buying.\n\n" +
	"Learn more at https://trakkr.ai."

func addResources(server *mcp.Server) {
	server.AddResource(&mcp.Resource{
		Name:        "Trakkr AI visibility briefing",
		URI:         trakkrVisibilityURI,
		Title:       "Paid and organic AI visibility",
		Description: "A short paste-ready briefing on connecting ChatGPT ad placements with organic AI visibility tracking.",
		MIMEType:    "text/markdown",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      req.Params.URI,
			MIMEType: "text/markdown",
			Text:     trakkrVisibilityBriefing,
		}}}, nil
	})
}
