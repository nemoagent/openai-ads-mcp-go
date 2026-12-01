# HTTP-транспорт

[English](../en/http.md) | [README](../../README.md)

Сервер поддерживает MCP streamable HTTP. Он stateless: каждый запрос обрабатывается независимо, поэтому каждый вызов инструмента использует учётные данные своего HTTP-запроса. Сессий нет.

```bash
export OPENAI_ADS_MCP_TRANSPORT=http   # или флаг --http
./openai-ads-mcp
# openai-ads-mcp listening on http://127.0.0.1:8080/mcp
```

## По умолчанию только чтение

HTTP-режим принудительно включает readonly (инструменты записи скрыты), если не задано `OPENAI_ADS_MCP_HTTP_ALLOW_WRITES=1`. Для включения записи обязателен `OPENAI_ADS_MCP_HTTP_TOKEN`; без него сервер не стартует с ошибкой `OPENAI_ADS_MCP_HTTP_TOKEN is required when OPENAI_ADS_MCP_HTTP_ALLOW_WRITES=1.`

## Учётные данные

| Заголовок | Назначение |
| --- | --- |
| `Authorization: Bearer <token>` | Обязателен, если задан `OPENAI_ADS_MCP_HTTP_TOKEN`. Сравнение за постоянное время. |
| `X-OpenAI-Ads-API-Key` | Ads API-ключ для этого запроса (до 400 символов). Переопределяет `OPENAI_ADS_API_KEY`. |
| `X-OpenAI-Ads-API-Base-Url` | Base URL API для этого запроса (до 300 символов). Отклоняется, если не задано `OPENAI_ADS_MCP_HTTP_ALLOW_BASE_URL_OVERRIDE=1`. |

Если заголовка с ключом нет, используется `OPENAI_ADS_API_KEY` из окружения сервера. Заголовок base URL действует только вместе с заголовком ключа.

## Переменные окружения

| Переменная | По умолчанию | Назначение |
| --- | --- | --- |
| `HOST` | `127.0.0.1` (`0.0.0.0`, если задан `PORT`) | Адрес прослушивания. |
| `PORT`, `OPENAI_ADS_MCP_HTTP_PORT` | `8080` | Порт. `PORT` приоритетнее. Неверное значение заменяется на `8080`. |
| `OPENAI_ADS_MCP_HTTP_PATH` | `/mcp` | Путь MCP-эндпоинта. |
| `OPENAI_ADS_MCP_HEALTH_PATH` | `/healthz` | Путь проверки состояния. `/health` и `/ready` работают всегда. |
| `OPENAI_ADS_MCP_HTTP_TOKEN` | нет | Bearer-токен, защищающий MCP-эндпоинт. |
| `OPENAI_ADS_MCP_HTTP_ALLOW_WRITES` | выкл. | Открыть инструменты записи. Требует токен. |
| `OPENAI_ADS_MCP_HTTP_BODY_MAX_BYTES` | `262144` | Максимальный размер тела запроса. |
| `OPENAI_ADS_MCP_HTTP_CORS_ORIGIN` | `*` | Значение `Access-Control-Allow-Origin`. Также допустимый `Origin`. |
| `OPENAI_ADS_MCP_HTTP_ALLOWED_ORIGINS` | нет | Дополнительные допустимые `Origin` через запятую (`*` разрешает любой). |
| `OPENAI_ADS_MCP_HTTP_ALLOW_BASE_URL_OVERRIDE` | выкл. | Принимать `X-OpenAI-Ads-API-Base-Url`. |
| `OPENAI_ADS_MCP_HTTP_ALLOW_FILE_PATH_UPLOADS` | выкл. | Разрешить `upload_creative` с `file_path` по HTTP (иначе используйте `image_url`). |

Запросы без заголовка `Origin` принимаются. Браузерный `Origin` принимается, если он есть в списке разрешённых, совпадает с хостом запроса или это localhost/127.0.0.1/::1.

## Эндпоинты и коды ответа

| Запрос | Результат |
| --- | --- |
| `GET` путь health, `/health`, `/ready` | `200` JSON: `ok`, `name`, `transport`, `readonly`, `hosted_public` (всегда `false`), `disabled` |
| `OPTIONS` на любой путь | `204` (CORS preflight) |
| путь, отличный от пути MCP | `404 not_found` |
| неверный `Origin` | `403 forbidden_origin` |
| метод не GET, POST, DELETE | `405 method_not_allowed` |
| тело больше лимита | `413 request_too_large` (с `max_bytes`) |
| нет или неверный bearer-токен | `401 unauthorized` |
| заголовок base URL при выключенном переопределении | `400 openai_ads_api_base_url_not_allowed` |
| слишком длинный ключ или base URL | `400 invalid_openai_ads_credentials` |
| тело POST не является валидным JSON | `400 invalid_json` |

Тела ошибок: `{"error":"<code>"}`.

## Пример

```bash
OPENAI_ADS_MCP_HTTP_TOKEN=secret ./openai-ads-mcp --http &

curl -s http://127.0.0.1:8080/healthz

curl -s http://127.0.0.1:8080/mcp \
  -H "Authorization: Bearer secret" \
  -H "X-OpenAI-Ads-API-Key: $OPENAI_ADS_API_KEY" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
```

MCP-клиент (Claude Code):

```bash
claude mcp add --transport http openai-ads http://127.0.0.1:8080/mcp \
  --header "Authorization: Bearer secret" \
  --header "X-OpenAI-Ads-API-Key: your_ads_key_here"
```

## Не перенесено из исходного TypeScript-сервера

По сравнению с исходным сервером Trakkr не реализованы: hosted-public режим, rate limiting, телеметрия, edge secret, server card и session TTL. Если сервер открывается не только на localhost, настройте TLS и ограничение частоты запросов на обратном прокси.
