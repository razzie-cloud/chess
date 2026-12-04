package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/razzie-cloud/chess/internal/bot"
	"github.com/razzie-cloud/chess/internal/gatewayidentity"
	"github.com/razzie-cloud/chess/internal/health"
	"github.com/razzie-cloud/chess/internal/store"
)

func enableBot(t *testing.T, f *httpFixture, storage *store.Store) {
	t.Helper()
	f.cfg.BotURL = "http://chess-bot:8080/jobs"
	v, err := gatewayidentity.New(t.Context(), f.cfg.AccessGatewayURL, f.cfg.Origin)
	if err != nil {
		t.Fatal(err)
	}
	f.handler, err = New(f.cfg, storage, v, health.New())
	if err != nil {
		t.Fatal(err)
	}
}

func TestBotSetupAndDisabledService(t *testing.T) {
	f := newHTTPFixture(t, nil)
	r := formRequest("POST", f.cfg.Origin+"/matches", f.cfg.Origin, url.Values{"opponent": {"bot"}, "bot_level": {"3"}, "mode": {"standard"}, "color": {"b"}, "request_id": {uuid.NewString()}})
	f.sign(r, f.owner, false)
	w := response(f.handler, r)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "Bot play is currently unavailable") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	for _, path := range []string{"/bot/moves", "/jobs"} {
		for _, origin := range []string{f.cfg.Origin, f.cfg.ShareOrigin} {
			r := formRequest("POST", origin+path, origin, nil)
			f.sign(r, f.owner, true)
			if w := response(f.handler, r); w.Code != 404 {
				t.Fatalf("private bot route exposed: %s%s %d", origin, path, w.Code)
			}
		}
	}
	enableBot(t, f, nil)
	for _, path := range []string{"/matches/new", "/matches/new?mode=chess960", "/create"} {
		r := httptest.NewRequest("GET", f.cfg.Origin+path, nil)
		f.sign(r, f.owner, false)
		w := response(f.handler, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "5 · Hardest") || !strings.Contains(w.Body.String(), `type="range"`) {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		if !strings.Contains(w.Body.String(), `value="bot:patricia"`) || !strings.Contains(w.Body.String(), `value="bot:stockfish"`) || strings.Contains(w.Body.String(), `name="bot_engine"`) {
			t.Fatal("opponent engine choices missing or separate engine control remains")
		}
	}
}

func TestSetupFormBotChoices(t *testing.T) {
	for _, tc := range []struct {
		opponent, engine, level, wantOpponent, wantEngine string
		wantLevel                                         int
	}{
		{"bot:stockfish", "patricia", "1", "bot", "stockfish", 1},
		{"bot:patricia", "stockfish", "5", "bot", "patricia", 5},
		{"bot:maia", "stockfish", "2", "bot", "maia", 2},
		{"bot", "patricia", "3", "bot", "patricia", 3},
		{"guest", "patricia", "5", "guest", "", 0},
		{"bot:patricia", "", "bad", "bot", "patricia", -1},
		{"bot:unknown", "", "6", "bot", "unknown", 6},
	} {
		r := formRequest("POST", "http://chess.example/matches", "http://chess.example", url.Values{
			"opponent": {tc.opponent}, "bot_engine": {tc.engine}, "bot_level": {tc.level},
		})
		got := setupForm(r)
		if got.Opponent != tc.wantOpponent || got.BotEngine != tc.wantEngine || got.BotLevel != tc.wantLevel {
			t.Fatalf("%s/%s/%s: %+v", tc.opponent, tc.engine, tc.level, got)
		}
	}
}

func TestBotSetupLocalizedValidation(t *testing.T) {
	f := newHTTPFixture(t, nil)
	enableBot(t, f, nil)
	for _, engine := range []string{"stockfish", "patricia", "maia"} {
		r := formRequest("POST", f.cfg.Origin+"/create/validate", f.cfg.Origin, url.Values{
			"opponent": {"bot:" + engine}, "bot_level": {"4"}, "source": {"fen"}, "fen": {"bad FEN"},
		})
		r.Header.Set("Accept-Language", "hu")
		f.sign(r, f.owner, false)
		w := response(f.handler, r)
		requireLocalized(t, w, 422, "hu", `value="bot:`+engine+`" selected`, `value="4"`, `aria-valuetext="4 · Nehéz"`, `>4 · Nehéz</output>`)
	}
}

func TestBotCallbackAuthentication(t *testing.T) {
	h := BotHandler(nil, strings.Repeat("x", 32))
	for _, tc := range []struct {
		auth, body string
		status     int
	}{
		{"", `{}`, 401},
		{"Bearer " + strings.Repeat("x", 32), `{"id":"bad","uci":"e2e4","extra":true}`, 400},
		{"Bearer " + strings.Repeat("x", 32), `{} {}`, 400},
	} {
		r := httptest.NewRequest("POST", "http://chess:8082/bot/moves", strings.NewReader(tc.body))
		r.Header.Set("Authorization", tc.auth)
		if w := response(h, r); w.Code != tc.status {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
}

func TestBotEndToEndWithEngines(t *testing.T) {
	for _, engineName := range []string{"stockfish", "patricia", "maia"} {
		t.Run(engineName, func(t *testing.T) {
			binary := os.Getenv(strings.ToUpper(engineName) + "_TEST_PATH")
			if engineName == "maia" {
				binary = os.Getenv("MAIA_TEST_URL")
			}
			if binary == "" {
				t.Skip("set engine _TEST_PATH or MAIA_TEST_URL for real engine flow")
			}
			storage := httpStore(t)
			owner := uuid.NewString()
			created, err := storage.Create(t.Context(), owner, uuid.NewString(), store.Setup{Opponent: "bot", BotLevel: 2, BotEngine: engineName, Color: "b", Mode: "standard"})
			if err != nil {
				t.Fatal(err)
			}
			token := strings.Repeat("x", 32)
			callback := httptest.NewServer(BotHandler(storage, token))
			defer callback.Close()
			w := bot.NewWorker(token, callback.URL+"/bot/moves", map[string]string{engineName: binary}, 2)
			engine := httptest.NewServer(w.Handler())
			defer engine.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			workerDone, dispatchDone := make(chan struct{}), make(chan struct{})
			go func() { defer close(workerDone); w.Run(ctx) }()
			go func() {
				defer close(dispatchDone)
				DispatchBots(ctx, storage, engine.URL+"/jobs", callback.URL+"/bot/moves", token)
			}()
			defer func() { cancel(); <-workerDone; <-dispatchDone }()
			deadline := time.Now().Add(10 * time.Second)
			for time.Now().Before(deadline) {
				m, err := storage.Snapshot(t.Context(), created.ID, store.Auth{Owner: owner})
				if err != nil {
					t.Fatal(err)
				}
				if len(m.Moves) == 1 {
					if m.Moves[0].Actor != "bot" || m.Revision != 1 {
						t.Fatal(m)
					}
					if _, err = storage.ClaimBotJob(t.Context()); err != sql.ErrNoRows {
						t.Fatalf("job not acknowledged: %v", err)
					}
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Fatal("real engine move never reached Chess")
		})
	}
}

func TestBotResultDoesNotRedirect(t *testing.T) {
	// A redirect must never forward the shared credential to another service.
	var leaked bool
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = true }))
	defer destination.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, 307) }))
	defer redirect.Close()
	payload, _ := json.Marshal(bot.Result{ID: uuid.NewString(), UCI: "e2e4"})
	r, _ := http.NewRequest("POST", redirect.URL, bytes.NewReader(payload))
	r.Header.Set("Authorization", "Bearer secret")
	client := bot.Client()
	defer client.CloseIdleConnections()
	resp, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 307 || leaked {
		t.Fatal("followed webhook redirect")
	}
}
