package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Raytar/helpbot/bot"
)

const (
	botName = "helpbot"
)

var log = slog.New(slog.NewTextHandler(os.Stderr, nil)).With("service", botName)

func main() {
	slog.SetDefault(log)
	if err := run(); err != nil {
		log.Error("Helpbot stopped", "error", err)
		os.Exit(1)
	}
}

func run() (err error) {
	var cfgFile string
	flag.StringVar(&cfgFile, "config", "config.json", "Path to configuration file")
	flag.Parse()
	config, err := loadConfig(cfgFile)
	if err != nil {
		return err
	}
	if config.QuickFeedAuthToken == "" {
		return errors.New("auth_token is missing from the JSON configuration")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	qf, err := helpbot.NewQuickFeed(config.QuickFeedAuthToken)
	if err != nil {
		return err
	}
	bot, err := helpbot.New(*config, log, qf)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, bot.Disconnect()) }()

	if err := bot.Connect(ctx); err != nil {
		return fmt.Errorf("connect to Discord: %w", err)
	}
	<-ctx.Done()
	log.Info("Shutting down bot")
	return nil
}

func loadConfig(cfgFile string) (config *helpbot.Config, err error) {
	file, err := os.Open(cfgFile)
	if err != nil {
		return nil, fmt.Errorf("failed to open config file %s: %w", cfgFile, err)
	}
	defer file.Close()

	config = &helpbot.Config{}
	if err := json.NewDecoder(file).Decode(config); err != nil {
		return nil, fmt.Errorf("failed to decode config file %s: %w", cfgFile, err)
	}
	return config, nil
}
