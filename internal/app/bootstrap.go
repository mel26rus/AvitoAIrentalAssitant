package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"avito-ai-host/internal/bot"
	"avito-ai-host/internal/clients/avito"
	"avito-ai-host/internal/clients/gemini"
	"avito-ai-host/internal/clients/httpclient"
	"avito-ai-host/internal/clients/tuya"
	"avito-ai-host/internal/flow"
	"avito-ai-host/internal/scheduler"
	"avito-ai-host/internal/service"
	"avito-ai-host/internal/storage/jsonstore"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func (a *App) Boot(ctx context.Context) error {
	slog.Info("Booting application")

	// 1. Два независимых HTTP-клиента: прямой для Авито и проксированный для Telegram + Gemini
	directHTTP := httpclient.NewDirectClient(20 * time.Second)
	proxyHTTP, err := httpclient.NewProxyClient(a.Config.BotProxy, 30*time.Second)
	if err != nil {
		return fmt.Errorf("init proxy http client: %w", err)
	}

	// 2. Telegram Bot API (через AmneziaVPN SOCKS5 proxy)
	botAPI, err := tgbotapi.NewBotAPIWithClient(a.Config.BotKey, tgbotapi.APIEndpoint, proxyHTTP)
	if err != nil {
		return fmt.Errorf("init telegram bot api: %w", err)
	}
	a.botAPI = botAPI
	slog.Info("Telegram Bot authorized", "username", a.botAPI.Self.UserName)

	// 3. Атомарное JSON-хранилище активных сессий
	store, err := jsonstore.New(a.Config.Storage.StateFile, a.Config.Storage.DedupDuration())
	if err != nil {
		return fmt.Errorf("init jsonstore: %w", err)
	}
	a.store = store

	// 4. Клиенты Avito (напрямую) и Gemini (через прокси)
	avitoClient := avito.NewClient(
		a.Config.Avito.BaseURL,
		a.Config.Avito.ClientID,
		a.Config.Avito.ClientSecret,
		a.Config.Avito.UserID,
		directHTTP,
	)
	geminiClient, err := gemini.NewClient(ctx, a.Config.Gemini, a.Config.Apartment, proxyHTTP)
	if err != nil {
		return fmt.Errorf("init gemini client: %w", err)
	}

	// 4.1. Клиент умного замка Tuya Cloud (прямой или через прокси по настройке)
	tuyaHTTP := directHTTP
	if a.Config.Tuya.UseProxy {
		tuyaHTTP = proxyHTTP
	}
	tuyaClient := tuya.NewClient(
		a.Config.Tuya.BaseURL,
		a.Config.Tuya.ClientID,
		a.Config.Tuya.ClientSecret,
		a.Config.Tuya.DeviceID,
		a.Config.Tuya.PasswordMode,
		tuyaHTTP,
	)

	// 5. Связывание handler -> service -> flow
	a.handler = bot.NewHandler(a.botAPI, a.Config.OwnerChatID, nil)
	bookingSvc := service.NewBookingService(a.Config, store, avitoClient, geminiClient, tuyaClient, a.handler)
	mainFlow := flow.NewMainFlow(bookingSvc)
	a.handler.SetFlow(mainFlow)

	// 6. Планировщик: опрос Авито и ежечасный heartbeat
	sch := scheduler.New()
	sch.Add(scheduler.NewHourlyLogJob())
	sch.Add(scheduler.NewPollAvitoJob(bookingSvc, a.Config.Avito.PollDuration()))
	a.Scheduler = sch

	slog.Info("Boot application completed", "dry_run", a.Config.Avito.DryRun)
	return nil
}
