package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/razzie-cloud/chess/internal/bot"
)

func waitMaia(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	client := bot.Client()
	defer client.CloseIdleConnections()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		call, cancel := context.WithTimeout(ctx, time.Second)
		req, _ := http.NewRequestWithContext(call, "GET", "http://127.0.0.1:8081/healthz", nil)
		resp, err := client.Do(req)
		ready := err == nil && resp.StatusCode == http.StatusOK
		if resp != nil {
			resp.Body.Close()
		}
		cancel()
		if ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("Maia HTTP service startup failed")
		case <-ticker.C:
		}
	}
}
