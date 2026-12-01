# Конфигурация

[English](../en/configuration.md) | [README](../../README.md)

Все настройки задаются переменными окружения. Файлов конфигурации и флагов, кроме выбора транспорта, нет.

## Выбор транспорта

По умолчанию используется stdio. HTTP включается любым из способов:

- аргумент `--http`, `http` или `--transport=http`
- `OPENAI_ADS_MCP_TRANSPORT=http`

`--version` печатает версию и завершает работу. HTTP-транспорт описан в [http.md](http.md).

## Переменные окружения

| Переменная | По умолчанию | Назначение |
| --- | --- | --- |
| `OPENAI_ADS_API_KEY` | нет | Bearer-ключ Advertiser API. Нужен для любого вызова инструмента (stdio) или передаётся в каждом запросе по HTTP. |
| `OPENAI_ADS_API_BASE_URL` | `https://api.ads.openai.com/v1` | Переопределение для тестов или прокси. Только `https`, с именем хоста, без учётных данных, query и fragment. |
| `OPENAI_ADS_MCP_READONLY` | выкл. | `1`, `true`, `yes` или `on` регистрирует только инструменты чтения. |
| `OPENAI_ADS_BUDGET_CEILING_USD` | `100` | Ограничение бюджета. Неверное или неположительное значение заменяется на `100`. |
| `OPENAI_ADS_MCP_UPSTREAM_TIMEOUT_MS` | нет | Таймаут запросов к API. Если не задано или неверно, таймаута нет. |
| `OPENAI_ADS_MCP_UPSTREAM_RESPONSE_MAX_BYTES` | нет | Максимальный размер тела ответа API. Если не задано или неверно, лимита нет. |
| `OPENAI_ADS_MCP_TRANSPORT` | `stdio` | `http` включает streamable HTTP. |

Переменные, влияющие только на HTTP, перечислены в [http.md](http.md).

## Модель безопасности

1. Инструменты создания по умолчанию создают объекты на паузе. `build_campaign` создаёт все объекты на паузе.
2. Инструменты, задающие бюджет (`create_campaign`, `update_campaign`, `manage_spend_limits`, `build_campaign`), проверяют `OPENAI_ADS_BUDGET_CEILING_USD`, если не передан `confirm_budget=true`.
3. В режиме readonly инструменты записи скрыты из `tools/list`. Остаются 27 из 45 инструментов. `manage_spend_limits` (`list`), `manage_conversions` (`get_event_settings`, `get_insights`, `list_pixels`, `list_events`) и `manage_audience` (`list_operations`, `get_operation`) остаются только с этими действиями чтения, а их аннотации становятся read-only.
4. Приём событий конверсий никогда не логирует пользовательские данные. `send_conversions` принимает `validate_only=true` для локальной проверки пачки без отправки.

Инструменты, которые могут изменить расходы или удалить данные (`manage_account`, `manage_spend_limits`, `create_campaign`, `update_campaign`, `set_campaign_state`, `set_ad_group_state`, `set_ad_state`, `manage_audience`, `manage_feeds`, `manage_lead_sync_subscriptions`, `build_campaign`), помечены `destructiveHint: true`. Инструменты чтения помечены `readOnlyHint` и `idempotentHint`.

Рекомендуемый порядок: `get_account`, затем кампании и insights, затем создание новых кампаний на паузе, проверка и явная активация каждого уровня.

## Внешние хосты

Запросы к Ads API идут на `OPENAI_ADS_API_BASE_URL` (по умолчанию `https://api.ads.openai.com/v1`). События конверсий отправляются на `https://bzr.openai.com/v1`. Редиректы не выполняются.

## Ресурс

`openai-ads://trakkr-visibility` (`text/markdown`): краткая справка о том, как сочетать платные размещения в ChatGPT с отслеживанием органической AI-видимости.

## Прокси

Исходящие запросы к `api.ads.openai.com` и `bzr.openai.com` (конверсии) идут через стандартные переменные прокси:

| Переменная | Пример |
| --- | --- |
| `HTTPS_PROXY` | `http://proxy:3128`, `http://user:pass@proxy:3128`, `socks5://user:pass@proxy:1080` |
| `HTTP_PROXY` | используется только для `http://`-адресов, на запросы к API не влияет |
| `NO_PROXY` | хосты через запятую, которые идут мимо прокси |

Имена в нижнем регистре (`https_proxy`, `no_proxy`) тоже работают. Поддерживаются схемы `http`, `https`, `socks5`, `socks5h`. При `socks5` имена хостов резолвит прокси. На собственный HTTP-сервер (`--http`) переменные не влияют.
