package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/razzie-cloud/chess/internal/bot"
	"github.com/razzie-cloud/chess/internal/game"
	"github.com/razzie-cloud/chess/internal/healthcheck"
	"github.com/razzie-cloud/chess/internal/logging"
)

func run() error {
	level := os.Getenv("LOG_LEVEL")
	if level == "" {
		level = "INFO"
	}
	if err := logging.SetupLevel("chess-bot-server", level); err != nil {
		return errors.New("invalid LOG_LEVEL")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	token := os.Getenv("BOT_TOKEN")
	if file := os.Getenv("BOT_TOKEN_FILE"); file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return errors.New("cannot read BOT_TOKEN_FILE")
		}
		token = strings.TrimSpace(string(data))
	}
	webhook := os.Getenv("BOT_WEBHOOK_URL")
	if len(token) < 32 || strings.ContainsAny(token, "\r\n") || !bot.ValidURL(webhook) {
		return errors.New("BOT_TOKEN (32+ characters) and BOT_WEBHOOK_URL are required")
	}
	capacity := 8
	if raw := os.Getenv("BOT_QUEUE_SIZE"); raw != "" {
		var err error
		capacity, err = strconv.Atoi(raw)
		if err != nil || capacity < 1 || capacity > 32 {
			return errors.New("BOT_QUEUE_SIZE must be 1..32")
		}
	}
	targets := map[string]string{
		"stockfish": "/usr/games/stockfish",
		"patricia":  "/usr/games/patricia",
	}
	for engine := range targets {
		if path := os.Getenv(strings.ToUpper(engine) + "_PATH"); path != "" {
			targets[engine] = path
		}
	}
	port := os.Getenv("SERVICE_PORT")
	if port == "" {
		port = "8080"
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return errors.New("invalid SERVICE_PORT")
	}
	if n, _ := strconv.Atoi(port); n == 8081 {
		return errors.New("SERVICE_PORT 8081 is reserved for Maia loopback HTTP")
	}
	maiaPath, maiaModel := os.Getenv("MAIA_PATH"), os.Getenv("MAIA_MODEL")
	if maiaPath == "" {
		maiaPath = "/usr/local/bin/maia3"
	}
	if maiaModel == "" {
		maiaModel = "/usr/share/maia3/maia3-5m.pt"
	}
	// Start the independent HTTP service on loopback. Its model stays loaded;
	// the worker's single FIFO is the only caller that initiates inference.
	maia := exec.CommandContext(ctx, maiaPath, "serve", "-addr", "127.0.0.1:8081", "-model", maiaModel)
	maia.Env = []string{"GOMAXPROCS=1", "GOMEMLIMIT=128MiB"}
	maia.Stdout, maia.Stderr = os.Stdout, os.Stderr
	if err := maia.Start(); err != nil {
		return errors.New("cannot start Maia HTTP service")
	}
	maiaDone := make(chan struct{})
	var maiaFailed atomic.Bool
	go func() {
		_ = maia.Wait()
		if ctx.Err() == nil {
			maiaFailed.Store(true)
			stop()
		}
		close(maiaDone)
	}()
	defer func() { stop(); <-maiaDone }()
	if err := waitMaia(ctx); err != nil {
		return err
	}
	targets["maia"] = bot.MaiaURL
	// Do a real bounded search before advertising readiness.
	g, _ := game.New(game.StartFEN, false)
	for _, engine := range bot.Engines {
		if _, err := bot.Search(ctx, targets[engine.ID], engine.ID, g, 1); err != nil {
			return errors.New(engine.Name + " startup search failed")
		}
	}
	worker := bot.NewWorker(token, webhook, targets, capacity)
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	server := &http.Server{Addr: ":" + port, Handler: worker.Handler(), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192, ErrorLog: logging.ServerLogger()}
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	slog.Info("Chess bot worker ready", "event", "server.listening", "queue_capacity", capacity)
	err := server.ListenAndServe()
	stop()
	<-shutdownDone
	<-done
	if maiaFailed.Load() {
		return errors.New("Maia HTTP service stopped unexpectedly")
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return errors.New("Chess bot listener failed")
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck.Run())
	}
	_ = logging.Setup("chess-bot-server")
	if err := run(); err != nil {
		slog.Error(err.Error(), "event", "server.failed")
		os.Exit(1)
	}
}
