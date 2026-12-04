package app

import (
	"context"
	"log/slog"

	"avito-ai-host/internal/bot"
	"avito-ai-host/internal/config"
	"avito-ai-host/internal/scheduler"
	"avito-ai-host/internal/storage/jsonstore"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type App struct {
	Config    *config.AppConfig
	Logger    *slog.Logger
	Scheduler *scheduler.Scheduler
	store     *jsonstore.Store
	botAPI    *tgbotapi.BotAPI
	handler   *bot.Handler
}

func (a *App) Run(ctx context.Context) error {
	a.Logger.Info("+App.Run")
	if err := a.Boot(ctx); err != nil {
		return err
	}
	defer func() {
		if a.store != nil {
			if err := a.store.Save(); err != nil {
				a.Logger.Error("Final state save failed", "error", err)
			}
		}
	}()

	go a.Scheduler.Run(ctx)
	a.Logger.Info("+handler.Start(ctx)")
	a.handler.Start(ctx)
	a.Logger.Info("-handler.Start(ctx)")
	a.Logger.Info("-App.Run")
	return nil
}
