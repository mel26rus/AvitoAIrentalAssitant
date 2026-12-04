# Контекст avito-ai-host

## Назначение и стек

Сервис на Go 1.25 для автоматизации переписки по посуточной аренде квартиры на Авито с контуром согласования в Telegram.
Архитектура и стиль кода повторяют `expenseBot`:
- YAML-конфиг (`gopkg.in/yaml.v3`), логирование (`log/slog` в консоль и файл), Telegram (`go-telegram-bot-api/v5`), планировщик (`internal/scheduler`), сценарии (`internal/flow` + `internal/userstate`).
- Вместо БД используется атомарный JSON-файл `data/state.json` (`internal/storage/jsonstore`) для активных сессий, дедупликации и маппинга сообщений Telegram <-> Авито.
- Сеть разделена на два `*http.Client`: прямой (`Proxy: nil`) для Avito API с белого РФ IP и проксированный (`BOT_PROXY=socks5://vpn:1080` через существующую внешнюю сеть `vpn-network`) для Telegram и Gemini API (`google.golang.org/genai`).

## Первый запуск и проверки

```bash
go mod tidy
go vet ./...
go test ./...
cp config.example.yaml config.yaml
cp .env.example .env
# Указать VPN_NETWORK в .env и заполнить config.yaml
docker compose up -d --build
```
