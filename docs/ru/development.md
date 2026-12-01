# Разработка

[English](../en/development.md) | [README](../../README.md)

Go 1.25, модуль `openai-ads-mcp-go`, одна зависимость: `github.com/modelcontextprotocol/go-sdk` v1.9.0.

```bash
go build ./...
go build -o openai-ads-mcp ./cmd/openai-ads-mcp
go test ./...
go install ./cmd/openai-ads-mcp
```

## Структура

| Путь | Содержимое |
| --- | --- |
| `cmd/openai-ads-mcp/main.go` | Точка входа: `--version`, выбор транспорта, обработка сигналов. |
| `internal/ads/server.go` | Инструкции сервера, типы `Tool` и `Handler`, регистрация инструментов, фильтрация readonly, аннотации. |
| `internal/ads/config.go` | `Config` и `ConfigFromEnv`. |
| `internal/ads/client.go` | HTTP-клиент к API, base URL, версия, проверка base URL, загрузка файлов. |
| `internal/ads/core.go`, `helpers.go`, `response.go` | Помощники для аргументов, ограничение бюджета, форматирование ответов и ошибок. |
| `internal/ads/account.go`, `campaigns.go`, `adgroups.go`, `ads.go`, `insights.go`, `audiences.go`, `conversions.go` | Обработчики инструментов, по файлу на область. |
| `internal/ads/resource.go` | Ресурс `openai-ads://trakkr-visibility`. |
| `internal/ads/tools.json` | Встроенные имена, описания и входные схемы инструментов. |
| `internal/httpserver/` | Обёртка streamable HTTP: авторизация, CORS, проверка origin, лимиты, health. Тесты в `server_test.go`. |

## Схемы инструментов

`internal/ads/tools.json` встраивается через `//go:embed` и является единственным источником имён, описаний и входных схем инструментов, поэтому они совпадают с TypeScript-сервером. Это массив `{name, description, inputSchema, annotations}`. При старте `Server.MCP()` регистрирует каждый инструмент из `AllTools()`, разрешённый конфигурацией, берёт описание и схему из JSON, а аннотации вычисляет в Go по флагам `Tool` (поле `annotations` в JSON не используется). Инструмент без записи в схемах приводит к panic при старте.

Перегенерация из `tools/list` TypeScript-сервера (сначала соберите `typescript/`), с удалением ключа `$schema`; затем проверьте diff и скопируйте результат в `internal/ads/tools.json`:

```bash
(printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"gen","version":"0"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'; sleep 2) \
  | OPENAI_ADS_API_KEY=x node ../openai-ads-mcp/typescript/dist/index.js 2>/dev/null \
  | jq 'select(.id==2).result.tools | map({name,description,inputSchema: (.inputSchema|del(."$schema"))})' \
  > /tmp/tools.json
```

Поле `annotations`, уже присутствующее в `tools.json`, Go-код не читает, поэтому в перегенерированном файле его можно не указывать.

## Добавление инструмента

1. Добавьте инструмент в TypeScript-сервер и перегенерируйте `tools.json` (см. выше).
2. Напишите `Handler` (`func(ctx, *Server, Args) (string, error)`) в подходящем файле `internal/ads/`. Для простых вызовов API используйте `s.apiCall`. Возвращённая ошибка превращается в `{"error":true,...}` с `isError`.
3. Добавьте запись `Tool{Name, Writes, Destructive, ClosedWorld, ReadonlyActions, Handler}` в список инструментов этого файла (`accountTools`, `campaignTools`, ...). `Writes: true` ставится для всего, что меняет состояние: такие инструменты скрываются в режиме readonly. `ReadonlyActions` оставляет инструмент записи видимым с ограниченным набором действий.
4. Сохраняйте порядок групп в `AllTools()` как в оригинале.

## Тесты

`go test ./...` покрывает два пакета:

- `internal/ads` (`server_test.go`, `helpers_test.go`): порядок и число инструментов, режим readonly, аннотации, потолок бюджета, смену состояния, пагинацию, `build_campaign`, `send_conversions`, insights, формат ошибок и защиту от переопределения base URL. В тестах `ads.Server.NewClient` заменяется для подмены API.
- `internal/httpserver` (`server_test.go`): режим записи требует токен, коды ответа и тела ошибок, флаг `readonly` в health, полная MCP-сессия с учётными данными на каждый запрос.
