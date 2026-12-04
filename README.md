# Avito AI Host (Go + Docker + AmneziaVPN)

Бот на Go для обработки заявок на посуточную аренду на Авито через официальный Messenger API, Gemini API (`google.golang.org/genai`) и согласования с владельцем в Telegram. Написан в архитектуре и стиле `expenseBot`.

## Особенности
- **Без БД:** активные сессии, дедупликация и связка чатов хранятся в `data/state.json` (атомарная запись).
- **Вся конфигурация в YAML:** правила квартиры, шаблоны сообщений, прокси и логи настраиваются в `config.yaml` (секреты и `BOT_PROXY` можно переопределить через переменные окружения).
- **Подключение к существующему VPN-каналу:** `docker-compose.yml` не поднимает свой VPN, а подключает контейнер бота к уже существующей внешней сети `${VPN_NETWORK}` (`BOT_PROXY: socks5://vpn:1080`). Avito API идёт напрямую (`Proxy: nil`), а Telegram и Gemini API — через `BOT_PROXY`.
- **Безопасный старт:** по умолчанию включён `avito.dry_run: true`.

## Быстрый старт
1. Скачайте зависимости и прогоните тесты:
   ```bash
   go mod tidy
   go vet ./...
   go test ./...
   ```
2. Создайте `config.yaml` на основе `config.example.yaml` и заполните ключи, `owner_chat_id`, адрес и реквизиты.
3. Создайте `.env` на основе `.env.example` и укажите имя существующей Docker-сети `VPN_NETWORK`.
4. Запустите в Docker:
   ```bash
   docker compose up -d --build
   ```

Полное ТЗ и промпт для дальнейшего развития в ChatGPT Codex лежат в `docs/TZ_Codex_Prompt.pdf`.
