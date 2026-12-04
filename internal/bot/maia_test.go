package bot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/razzie-cloud/chess/internal/game"
)

func TestMaiaHistoryRatingsAndCanonicalCastling(t *testing.T) {
	g, err := game.ImportPGN("1. e4 e5 2. Nf3 Nc6 3. Bc4 Nf6 4. d3 Be7 *")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			FEN      string   `json:"fen"`
			History  []string `json:"history"`
			Self     int      `json:"elo_self"`
			Opponent int      `json:"elo_opponent"`
		}
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("invalid request")
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		if input.FEN != g.Board.Fen() || input.Self != 600 || input.Opponent != 600 || len(input.History) != 7 {
			t.Errorf("wrong input: %+v", input)
		}
		for i, fen := range input.History {
			if fen != g.History[i+1].Fen() {
				t.Error("history is not the latest seven previous positions")
			}
		}
		_, _ = w.Write([]byte(`{"moves":[{"uci":"e1g1","probability":1}],"white_expected_score":0.5}`))
	}))
	defer server.Close()
	move, err := Search(t.Context(), server.URL, "maia", g, 1)
	if err != nil || move != "e1h1" {
		t.Fatalf("castle: %q %v", move, err)
	}
}

func TestMaiaRejectsBadResponsesAndUnsupportedGames(t *testing.T) {
	g, _ := game.New(game.StartFEN, false)
	for _, body := range []string{
		`{"moves":[]}`, `{"moves":[{"uci":"e2e4","probability":0}]}`,
		`{"moves":[{"uci":"e2e5","probability":1}]}`,
		`{"moves":[{"uci":"e2e4","probability":-1}]}`,
		`{"moves":[{"uci":"e2e4","probability":2}]}`,
		`{"moves":[{"uci":"e2e4","probability":0.5},{"uci":"e2e4","probability":0.5}]}`,
		`{"moves":[{"uci":"e2e4","probability":1}]} {}`,
		strings.Repeat(" ", 65537),
	} {
		t.Run(body[:min(len(body), 65)], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
			defer server.Close()
			if _, err := Search(t.Context(), server.URL, "maia", g, 3); err == nil {
				t.Fatal("accepted invalid distribution")
			}
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer server.Close()
	if _, err := Search(t.Context(), server.URL, "maia", g, 3); err == nil {
		t.Fatal("accepted unavailable server")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Search(ctx, server.URL, "maia", g, 3); err == nil {
		t.Fatal("ignored cancellation")
	}
	g960, _ := game.New(game.StartFEN, true)
	if _, err := Search(t.Context(), server.URL, "maia", g960, 3); err == nil {
		t.Fatal("accepted Chess960")
	}
}

func TestMaiaQueueDeliversThroughExistingCallback(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"moves":[{"uci":"e7e5","probability":1}]}`))
	}))
	defer model.Close()
	results := make(chan Result, 1)
	callback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !Authorized(r, testToken) {
			t.Error("callback unauthenticated")
		}
		var result Result
		if err := json.NewDecoder(r.Body).Decode(&result); err != nil {
			t.Error(err)
		}
		results <- result
		w.WriteHeader(204)
	}))
	defer callback.Close()
	worker := NewWorker(testToken, callback.URL, map[string]string{"maia": model.URL}, 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	defer func() { cancel(); <-done }()
	request := Request{ID: "cf363068-965d-4c79-b83b-cf0d7b3b3647", PGN: "1. e4 *", Engine: "maia", Level: 1, Webhook: callback.URL}
	if got := enqueue(t, worker.Handler(), request, testToken); got.Code != 202 {
		t.Fatal(got.Code, got.Body)
	}
	select {
	case result := <-results:
		if result.ID != request.ID || result.UCI != "e7e5" {
			t.Fatal(result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing callback")
	}
}
