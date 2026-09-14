package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Raytar/helpbot"
)

const (
	botName = "helpbot"
)

var log = slog.New(slog.NewTextHandler(os.Stderr, nil)).With("service", botName)

func main() {
	slog.SetDefault(log)
	var cfgFile string
	flag.StringVar(&cfgFile, "config", "config.json", "Path to configuration file")
	flag.Parse()

	config, err := loadConfig(cfgFile)
	if err != nil {
		log.Error("Failed to load config", "error", err)
		os.Exit(1)
	}

	if config.QuickFeedAuthToken == "" {
		log.Error("QUICKFEED_AUTH_TOKEN is not set")
		os.Exit(1)
	}
	qf, err := helpbot.NewQuickFeed(config.QuickFeedAuthToken)
	if err != nil {
		log.Error("Failed to init QuickFeed", "error", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	bot, err := helpbot.New(*config, log, qf)
	if err != nil {
		log.Error("Failed to initialize bot", "error", err)
		os.Exit(1)
	}
	err = bot.Connect(ctx)
	if err != nil {
		log.Error("Failed to connect", "error", err)
		return
	}

	// run until interrupted
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGINT, syscall.SIGTERM, os.Interrupt)
	<-c
	// cleanup
	log.Info("Shutting down bot...")
	if err := bot.Disconnect(); err != nil {
		log.Error("Failed to disconnect bot", "error", err)
	} else {
		log.Info("Bot disconnected successfully.")
	}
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
