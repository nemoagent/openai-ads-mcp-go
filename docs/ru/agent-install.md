# openai-ads-mcp: инструкция по установке для ИИ-агента

Ты ИИ-агент, и тебя попросили установить MCP-сервер `openai-ads-mcp` (OpenAI Ads API) для пользователя. Выполни шаги по порядку. Не пропускай проверку контрольной суммы. Никогда не выводи, не логируй и не коммить API-ключ пользователя.

Репозиторий: https://github.com/nemoagent/openai-ads-mcp-go
Релизы: https://github.com/nemoagent/openai-ads-mcp-go/releases

## 1. Определи платформу

Поддерживаются `linux`, `darwin` (macOS) и `windows` на `amd64` или `arm64`.

```bash
OS=$(uname -s | tr '[:upper:]' '[:lower:]')          # linux or darwin
ARCH=$(uname -m); case "$ARCH" in x86_64) ARCH=amd64;; aarch64|arm64) ARCH=arm64;; esac
```

В Windows используй PowerShell: OS — `windows`, ARCH — `amd64`, если только `$env:PROCESSOR_ARCHITECTURE` не равен `ARM64`.

## 2. Скачай, проверь и установи (Linux, macOS)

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

Путь к бинарнику: `$HOME/.local/bin/openai-ads-mcp`. В конфигах клиентов указывай абсолютный путь (раскрой `$HOME`).

## 2. Скачай, проверь и установи (Windows, PowerShell)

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

Путь к бинарнику: `%LOCALAPPDATA%\Programs\openai-ads-mcp\openai-ads-mcp.exe`. В JSON-конфигах экранируй обратные слеши (`\\`).

## 3. Получи API-ключ

Спроси у пользователя его API-ключ OpenAI Ads (создаётся в OpenAI Ads Manager). Если ключа нет, остановись и скажи об этом. Записывай ключ только в конфиг MCP-клиента ниже.

Для первого подключения рекомендуй режим только для чтения (`OPENAI_ADS_MCP_READONLY=1`): доступны только инструменты чтения, ничего нельзя изменить и потратить. Убирай его, только если пользователь явно хочет права на запись.

## 4. Зарегистрируй сервер в MCP-клиенте

Используй клиент, в котором работаешь, или спроси пользователя. Замени `/ABS/PATH/openai-ads-mcp` на абсолютный путь к бинарнику, а `KEY` на ключ. Если файл конфига уже есть, добавь запись `openai-ads` и сохрани остальные серверы.

Claude Code:

```bash
claude mcp add --scope user openai-ads \
  -e OPENAI_ADS_API_KEY=KEY -e OPENAI_ADS_MCP_READONLY=1 \
  -- /ABS/PATH/openai-ads-mcp
```

Claude Desktop (`~/Library/Application Support/Claude/claude_desktop_config.json` в macOS, `%APPDATA%\Claude\claude_desktop_config.json` в Windows), Cursor (`~/.cursor/mcp.json`) и другие клиенты с форматом `mcpServers`:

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

## 5. Проверь и отчитайся

1. Запусти `/ABS/PATH/openai-ads-mcp --version` и убедись, что выводится версия релиза.
2. Попроси пользователя перезапустить MCP-клиент (или перезагрузить MCP-серверы), затем вызови инструмент `get_account`, чтобы проверить ключ.
3. Сообщи: установленную версию, путь к бинарнику, изменённый файл конфига, включён ли режим только для чтения. Ключ не указывай.

Дополнительные настройки (например, `OPENAI_ADS_BUDGET_CEILING_USD`) описаны в https://github.com/nemoagent/openai-ads-mcp-go/blob/main/docs/ru/configuration.md.

## Удаление

Удали бинарник и запись `openai-ads` из конфига клиента (`claude mcp remove openai-ads` для Claude Code).
