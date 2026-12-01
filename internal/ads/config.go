package ads

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds process-wide settings read from the environment.
type Config struct {
	APIKey            string
	APIBaseURL        string
	Readonly          bool
	BudgetCeilingUSD  float64
	UpstreamTimeout   time.Duration
	UpstreamMaxBytes  int64
	AllowBaseOverride bool
	AllowFileUploads  bool
}

func ConfigFromEnv() Config {
	ceiling, err := strconv.ParseFloat(os.Getenv("OPENAI_ADS_BUDGET_CEILING_USD"), 64)
	if err != nil || ceiling <= 0 {
		ceiling = 100
	}
	cfg := Config{
		APIKey:            os.Getenv("OPENAI_ADS_API_KEY"),
		APIBaseURL:        os.Getenv("OPENAI_ADS_API_BASE_URL"),
		Readonly:          Truthy(os.Getenv("OPENAI_ADS_MCP_READONLY")),
		BudgetCeilingUSD:  ceiling,
		AllowBaseOverride: Truthy(os.Getenv("OPENAI_ADS_MCP_HTTP_ALLOW_BASE_URL_OVERRIDE")),
		AllowFileUploads:  Truthy(os.Getenv("OPENAI_ADS_MCP_HTTP_ALLOW_FILE_PATH_UPLOADS")),
	}
	if ms := PositiveInt(os.Getenv("OPENAI_ADS_MCP_UPSTREAM_TIMEOUT_MS"), 0); ms > 0 {
		cfg.UpstreamTimeout = time.Duration(ms) * time.Millisecond
	}
	cfg.UpstreamMaxBytes = int64(PositiveInt(os.Getenv("OPENAI_ADS_MCP_UPSTREAM_RESPONSE_MAX_BYTES"), 0))
	return cfg
}

func Truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func PositiveInt(v string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return def
	}
	return n
}
