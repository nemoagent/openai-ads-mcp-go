# openai-ads-mcp: installation instructions for an AI agent

You are an AI agent asked to install the `openai-ads-mcp` MCP server (OpenAI Ads API) for the user. Follow these steps in order. Do not skip the checksum check. Never print, log or commit the user's API key.

Repository: https://github.com/nemoagent/openai-ads-mcp-go
Releases: https://github.com/nemoagent/openai-ads-mcp-go/releases

## 1. Detect the platform

Supported: `linux`, `darwin` (macOS), `windows` on `amd64` or `arm64`.

```bash
OS=$(uname -s | tr '[:upper:]' '[:lower:]')          # linux or darwin
ARCH=$(uname -m); case "$ARCH" in x86_64) ARCH=amd64;; aarch64|arm64) ARCH=arm64;; esac
```

On Windows use PowerShell: OS is `windows`, ARCH is `amd64` unless `$env:PROCESSOR_ARCHITECTURE` is `ARM64`.

## 2. Download, verify and install (Linux, macOS)

```bash
set -e
REPO=nemoagent/openai-ads-mcp-go
TAG=$(curl -fsSL https://api.github.com/repos/$REPO/releases/latest | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
VER=${TAG#v}
NAME=openai-ads-mcp_${VER}_${OS}_${ARCH}
TMP=$(mktemp -d)
cd "$TMP"
curl -fsSLO https://github.com/$REPO/releases/download/$TAG/$NAME.tar.gz
curl -fsSLO https://github.com/$REPO/releases/download/$TAG/checksums.txt
grep " $NAME.tar.gz\$" checksums.txt | (sha256sum -c - 2>/dev/null || shasum -a 256 -c -)
tar -xzf $NAME.tar.gz
mkdir -p "$HOME/.local/bin"
install -m 0755 $NAME/openai-ads-mcp "$HOME/.local/bin/openai-ads-mcp"
"$HOME/.local/bin/openai-ads-mcp" --version
```

The binary path is `$HOME/.local/bin/openai-ads-mcp`. Use the absolute path (expand `$HOME`) in client configs.

## 2. Download, verify and install (Windows, PowerShell)

```powershell
$ErrorActionPreference = "Stop"
$Repo = "nemoagent/openai-ads-mcp-go"
$Arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$Tag = (Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest").tag_name
$Name = "openai-ads-mcp_$($Tag.TrimStart('v'))_windows_$Arch"
$Tmp = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid()))
Invoke-WebRequest "https://github.com/$Repo/releases/download/$Tag/$Name.zip" -OutFile "$Tmp\$Name.zip"
Invoke-WebRequest "https://github.com/$Repo/releases/download/$Tag/checksums.txt" -OutFile "$Tmp\checksums.txt"
$Expected = ((Get-Content "$Tmp\checksums.txt") -match " $Name.zip$").Split(" ")[0]
if ((Get-FileHash "$Tmp\$Name.zip" -Algorithm SHA256).Hash.ToLower() -ne $Expected) { throw "checksum mismatch" }
Expand-Archive "$Tmp\$Name.zip" -DestinationPath $Tmp
$Dir = "$env:LOCALAPPDATA\Programs\openai-ads-mcp"
New-Item -ItemType Directory -Force -Path $Dir | Out-Null
Copy-Item "$Tmp\$Name\openai-ads-mcp.exe" "$Dir\openai-ads-mcp.exe" -Force
& "$Dir\openai-ads-mcp.exe" --version
```

The binary path is `%LOCALAPPDATA%\Programs\openai-ads-mcp\openai-ads-mcp.exe`. In JSON configs escape backslashes (`\\`).

## 3. Get the API key

Ask the user for their OpenAI Ads API key (created in OpenAI Ads Manager). If they do not have one, stop and tell them. Write it only into the MCP client config below.

Recommend read-only mode (`OPENAI_ADS_MCP_READONLY=1`) for the first connection: only read tools are exposed and nothing can be changed or spent. Remove it only if the user explicitly wants write access.

## 4. Register the server in the MCP client

Use the client you are running in, or ask the user which one. Replace `/ABS/PATH/openai-ads-mcp` with the absolute binary path and `KEY` with the key. If the config file already exists, add the `openai-ads` entry and keep the other servers.

Claude Code:

```bash
claude mcp add --scope user openai-ads \
  -e OPENAI_ADS_API_KEY=KEY -e OPENAI_ADS_MCP_READONLY=1 \
  -- /ABS/PATH/openai-ads-mcp
```

Claude Desktop (`~/Library/Application Support/Claude/claude_desktop_config.json` on macOS, `%APPDATA%\Claude\claude_desktop_config.json` on Windows), Cursor (`~/.cursor/mcp.json`) and other clients with the `mcpServers` format:

```json
{
  "mcpServers": {
    "openai-ads": {
      "command": "/ABS/PATH/openai-ads-mcp",
      "env": { "OPENAI_ADS_API_KEY": "KEY", "OPENAI_ADS_MCP_READONLY": "1" }
    }
  }
}
```

Codex (`~/.codex/config.toml`):

```toml
[mcp_servers.openai-ads]
command = "/ABS/PATH/openai-ads-mcp"
env = { OPENAI_ADS_API_KEY = "KEY", OPENAI_ADS_MCP_READONLY = "1" }
```

## 5. Check and report

1. Run `/ABS/PATH/openai-ads-mcp --version` and confirm it prints the release version.
2. Tell the user to restart the MCP client (or reload MCP servers), then call the `get_account` tool to confirm the key works.
3. Report: installed version, binary path, config file changed, whether read-only mode is on. Do not include the key.

Optional settings (for example `OPENAI_ADS_BUDGET_CEILING_USD`) are described in https://github.com/nemoagent/openai-ads-mcp-go/blob/main/docs/en/configuration.md.

## Uninstall

Delete the binary and remove the `openai-ads` entry from the client config (`claude mcp remove openai-ads` for Claude Code).
