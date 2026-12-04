package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"avito-ai-host/internal/app"
	"avito-ai-host/internal/config"
	"avito-ai-host/internal/logger"
)

var configPath = flag.String(
	"config",
	"config.yaml",
	"Path to config file",
)

func main() {
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		panic(err)
	}

	logFile, err := logger.New(cfg)
	if err != nil {
		panic(err)
	}
	if logFile != nil {
		defer logFile.Close()
	}
	slog.Info("Logger inited", "config", *configPath)

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	application := &app.App{
		Config: cfg,
		Logger: slog.Default(),
	}

	if err := application.Run(ctx); err != nil {
		slog.Error("Application stopped with error", "error", err)
		os.Exit(1)
	}

	slog.Info("Bot closed")
}
