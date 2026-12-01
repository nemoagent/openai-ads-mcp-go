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
| `internal/ads/account.go`, `campaigns.go`, `adgroups.go`, `ads.go`, `insights.go`, `audiences.go`, `conversions.go`, `feeds.go`, `leads.go`, `partner.go`, `helpers.go` | Обработчики инструментов, по файлу на область. |
| `internal/ads/resource.go` | Ресурс `openai-ads://trakkr-visibility`. |
| `internal/ads/schemas/*.json` | Встроенные имена, описания и входные схемы инструментов, по файлу на область. |
| `internal/httpserver/` | Обёртка streamable HTTP: авторизация, CORS, проверка origin, лимиты, health. Тесты в `server_test.go`. |

## Схемы инструментов

Имена, описания и входные схемы инструментов лежат в `internal/ads/schemas/<group>.json`, по одному файлу на каждый Go-файл в `internal/ads` (`account.json`, `campaigns.json`, `adgroups.json`, `ads.json`, `insights.json`, `audiences.json`, `conversions.json`, `feeds.json`, `leads.json`, `partner.json`, `helpers.json`). Они встраиваются через `//go:embed schemas/*.json`; каждый файл — массив `{name, description, inputSchema}`. Схемы поддерживаются вручную по официальному OpenAI Ads API (OpenAPI v2.3.0); перегенерации из TypeScript-сервера больше нет, файла `tools.json` тоже нет.

`AllTools()` регистрирует группы в порядке: account, campaigns, ad groups, ads, insights, audiences, conversions, feeds, leads, partner, helpers. При старте `Server.MCP()` загружает все файлы схем, регистрирует каждый инструмент, разрешённый конфигурацией (инструменты записи в режиме readonly пропускаются, если у них нет `ReadonlyActions`), а аннотации вычисляет в Go по флагам `Tool`. Инструмент без записи в схемах приводит к panic при старте. `TestSchemasMatchTools` (`internal/ads/server_test.go`) падает, если у инструмента нет схемы, у схемы нет инструмента, имена дублируются, описание пустое или входная схема не объект.

## Добавление инструмента

1. Добавьте запись `{name, description, inputSchema}` в подходящий `internal/ads/schemas/<group>.json` (у inputSchema должен быть `"type": "object"`).
2. Напишите `Handler` (`func(ctx, *Server, Args) (string, error)`) в подходящем файле `internal/ads/`. Для простых вызовов API используйте `s.apiCall`. Возвращённая ошибка превращается в `{"error":true,...}` с `isError`.
3. Добавьте запись `Tool{Name, Writes, Destructive, ClosedWorld, ReadonlyActions, Handler}` в список инструментов этого файла (`accountTools`, `campaignTools`, ...). `Writes: true` ставится для всего, что меняет состояние: такие инструменты скрываются в режиме readonly. `ReadonlyActions` оставляет инструмент записи видимым с ограниченным набором действий; обработчик должен отклонять остальные действия в режиме readonly.
4. Для новой группы добавьте её список в `AllTools()` в `server.go` и новый `schemas/<group>.json`.
5. Обновите числа инструментов в тестах (`server_test.go`) и в документации.

## Проверка покрытия по спецификации

Скачайте спецификацию, выведите список операций и сравните с endpoint'ами, которые используются в `internal/ads`:

```bash
curl -s https://developers.openai.com/ads/openapi.json -o /tmp/ads_openapi.json
jq -r '.paths | to_entries[] | .key as $p | .value | keys[] | select(. != "parameters") | "\(ascii_upcase) \($p)"' /tmp/ads_openapi.json | sort
```

Намеренно не реализованы endpoint'ы только для AdsOAuth: `GET /me`, `POST /ad_account_creation_sessions` и `/sandbox/ad_eligibility_jobs*` (сервер аутентифицируется API-ключом). Всё остальное, чего нет в коде, — пробел покрытия.

## Тесты

`go test ./...` покрывает два пакета:

- `internal/ads` (`server_test.go`, `helpers_test.go`): порядок и число инструментов, согласованность схем (`TestSchemasMatchTools`), режим readonly, аннотации, потолок бюджета, смену состояния, пагинацию, `build_campaign`, `send_conversions`, insights, формат ошибок и защиту от переопределения base URL. В тестах `ads.Server.NewClient` заменяется для подмены API.
- `internal/httpserver` (`server_test.go`): режим записи требует токен, коды ответа и тела ошибок, флаг `readonly` в health, полная MCP-сессия с учётными данными на каждый запрос.

## Версионирование

Проект использует [семантическое версионирование](https://semver.org/lang/ru/). Пока мажорная версия равна `0`, минорный бамп может ломать имена или аргументы инструментов.

Версия задана в `internal/ads/version.go` и видна в `--version`, в ответе MCP `initialize` и в заголовке `User-Agent`. Чтобы выпустить версию:

1. Обновить `Version` в `internal/ads/version.go`.
2. Добавить запись в `docs/en/changelog.md` и `docs/ru/changelog.md`.
3. Закоммитить как `Bump version to X.Y.Z` и поставить тег: `git tag -a vX.Y.Z -m "vX.Y.Z"`.
4. Запушить тег: `git push origin main vX.Y.Z`. Workflow `Release` на GitHub проверит, что тег совпадает с `Version`, прогонит тесты, соберёт архивы для linux, darwin и windows (amd64, arm64) через `make dist` и опубликует релиз с записью из журнала изменений и `checksums.txt`.

`make build` собирает локальный бинарник, `make test` запускает vet и тесты с `-race`, `make dist` собирает архивы релиза в `dist/`.
