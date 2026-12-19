package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/razzie-cloud/chess/internal/bot"
	"github.com/razzie-cloud/chess/internal/game"
	"github.com/razzie-cloud/chess/internal/puzzle"
	"github.com/razzie-cloud/chess/internal/store"
	"github.com/razzie-cloud/chess/internal/web"
)

func TestBotNamesUseEngineAndRelativeDifficulty(t *testing.T) {
	p := Page{Language: web.Hungarian}
	for _, engine := range bot.Engines {
		for level, want := range []string{"Legkönnyebb", "Könnyű", "Közepes", "Nehéz", "Legnehezebb"} {
			if got := p.OpponentName(store.Match{BotEngine: engine.ID, BotLevel: level + 1}); got != engine.Name+" · "+want {
				t.Fatalf("bot name %q", got)
			}
		}
	}
}

func TestChessLanguageNegotiation(t *testing.T) {
	f := newHTTPFixture(t, nil)
	for _, tc := range []struct {
		name, accept, wantLanguage, wantTitle string
	}{
		{"default", "", "en", "Create Fischer random game"},
		{"unsupported", "ja-JP, es;q=0.8", "en", "Create Fischer random game"},
		{"regional Hungarian", "hu-HU,en;q=0.8", "hu", "Fischer-véletlensakk indítása"},
		{"quality", "hu;q=0.1,en;q=0.9", "en", "Create Fischer random game"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Old links and cookies do not override the browser language.
			r := httptest.NewRequest("GET", f.cfg.Origin+"/matches/new?mode=chess960&lang=hu", nil)
			r.Header.Set("Accept-Language", tc.accept)
			r.AddCookie(&http.Cookie{Name: "chess_language", Value: "hu"})
			f.sign(r, f.owner, true)
			w := response(f.handler, r)
			requireLocalized(t, w, 200, tc.wantLanguage, `<html lang="`+tc.wantLanguage+`">`, "<h1>"+tc.wantTitle+"</h1>", "data-messages=")
			if strings.Contains(w.Body.String(), "data-language-switch") || len(w.Result().Cookies()) != 0 {
				t.Fatal("page rendered a language switch or set a language cookie")
			}
			if !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Accept-Language") {
				t.Fatal("language negotiation missing from Vary")
			}
		})
	}

	r := httptest.NewRequest("GET", f.cfg.Origin+"/matches/new/chess960", nil)
	r.Header.Set("HX-Request", "true")
	r.Header.Set("Accept-Language", "hu")
	f.sign(r, f.owner, false)
	w := response(f.handler, r)
	requireLocalized(t, w, 200, "hu", `id="chess960-position"`)
	if strings.Contains(w.Body.String(), "<html") {
		t.Fatal("Chess960 refresh rendered a document")
	}
}

func TestChessLocalizedImportErrorKeepsDraft(t *testing.T) {
	f := newHTTPFixture(t, nil)
	const pgn = "1. <svg> *"
	r := formRequest("POST", f.cfg.Origin+"/create/validate", f.cfg.Origin, url.Values{
		"source": {"pgn"}, "pgn": {pgn}, "fen": {game.StartFEN},
	})
	r.Header.Set("HX-Request", "true")
	r.Header.Set("Accept-Language", "hu")
	f.sign(r, f.owner, false)
	w := response(f.handler, r)
	requireLocalized(t, w, 422, "hu", "Érvénytelen jelölés a(z) 1. lépésnél: &lt;svg&gt;", "1. &lt;svg&gt; *", "data-error-summary")
	if strings.Contains(w.Body.String(), "<svg>") {
		t.Fatal("validation response exposed unescaped input")
	}

	_, err := game.ImportPGN("[FEN \"invalid\"]\n[SetUp \"1\"]\n*")
	if got := validationText(web.Hungarian, err); got != "A PGN kezdőállása: A FEN mind a hat mezőjét meg kell adni" {
		t.Fatalf("nested validation message = %q", got)
	}
	const private = "unexpected backend detail"
	err = fmt.Errorf("%w %w", store.ErrInvalid, errors.New(private))
	if got := invalidRequestText(web.Hungarian, err); got != "Érvénytelen kérés." {
		t.Fatalf("unclassified validation message = %q", got)
	}
}

func TestChessLocalizedPublicMatchAndPuzzles(t *testing.T) {
	storage := httpStore(t)
	f := newHTTPFixture(t, storage)
	created, err := storage.Create(t.Context(), f.owner, uuid.NewString(), store.Setup{
		CreatorName: "Alice", Name: "Stockfish · Easy", Color: "w", Mode: "standard",
	})
	if err != nil {
		t.Fatal(err)
	}
	publicRequest := func(path string) *http.Request {
		r := httptest.NewRequest("GET", f.cfg.ShareOrigin+path, nil)
		r.Header.Set("Accept-Language", "hu-HU")
		return r
	}
	w := response(f.handler, publicRequest("/g"))
	requireLocalized(t, w, 200, "hu", "Belépés ellenfélként")

	exchange := formRequest("POST", f.cfg.ShareOrigin+"/guest-sessions", f.cfg.ShareOrigin, url.Values{"token": {created.PlayingToken}})
	exchange.Header.Set("Accept", "application/json")
	exchange.Header.Set("Accept-Language", "hu")
	w = response(f.handler, exchange)
	var exchanged struct{ URL string }
	if w.Code != 200 || w.Header().Get("Content-Language") != "" ||
		json.Unmarshal(w.Body.Bytes(), &exchanged) != nil || exchanged.URL != "/play/"+created.ID ||
		len(w.Result().Cookies()) != 1 {
		t.Fatalf("guest exchange changed its JSON or cookie contract: %d", w.Code)
	}
	r := publicRequest(exchanged.URL)
	r.AddCookie(w.Result().Cookies()[0])
	requireLocalized(t, response(f.handler, r), 200, "hu", "Stockfish · Easy", "Vendégjátékos", "Világos lép")
	r = publicRequest("/watch/" + created.ViewToken + "/state")
	requireLocalized(t, response(f.handler, r), 200, "hu", "Világos lép", "/static/pieces/wN.png", "&#34;turn&#34;:&#34;White&#34;")

	if err := storage.Seed(t.Context()); err != nil {
		t.Fatal(err)
	}
	ownerRequest := func(path string) *http.Request {
		r := httptest.NewRequest("GET", f.cfg.Origin+path, nil)
		r.Header.Set("Accept-Language", "hu")
		f.sign(r, f.owner, false)
		return r
	}
	requireLocalized(t, response(f.handler, ownerRequest("/puzzles")), 200, "hu", "RazChess mattfeladványok", "51. mattfeladvány · Megoldásra vár")
	const puzzlePath = "/puzzles/razchess-mates-v1/50"
	w = response(f.handler, ownerRequest(puzzlePath))
	requireLocalized(t, w, 200, "hu", "<h1>RazChess mattfeladványok 51.</h1>", "Matt 2 lépésben", "Sötéttel játszol")
	def, err := storage.Definition(t.Context(), razchessCollection, 50)
	if err != nil {
		t.Fatal(err)
	}
	state := puzzleResponseState(t, w.Body.String())
	data, err := json.Marshal(store.PuzzleMove{
		ContentDigest: def.Digest, State: state, Decision: puzzle.Decision{Branch: "root", UCI: def.Root.Move},
	})
	if err != nil {
		t.Fatal(err)
	}
	r = httptest.NewRequest("POST", f.cfg.Origin+puzzlePath+"/moves", strings.NewReader(string(data)))
	r.Header.Set("Origin", f.cfg.Origin)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("HX-Request", "true")
	r.Header.Set("Accept-Language", "hu")
	f.sign(r, f.owner, false)
	w = response(f.handler, r)
	requireLocalized(t, w, 200, "hu", `id="puzzle-state"`, "Még 1 lépés", "Sötéttel játszol")
	if strings.Contains(w.Body.String(), "<html") {
		t.Fatal("puzzle move rendered a full document")
	}
}

func TestChessBrowserLanguage(t *testing.T) {
	f := newHTTPFixture(t, nil)
	b := browserFixture(t, f)
	b.Call("Network.enable", nil)
	b.Call("Network.setExtraHTTPHeaders", map[string]any{"headers": map[string]string{"Accept-Language": "en-US"}})
	setup := f.cfg.Origin + "/matches/new?mode=chess960"
	b.Navigate(setup)
	b.Run(`assert(document.documentElement.lang==='en','English page language');`)

	b.Call("Network.setExtraHTTPHeaders", map[string]any{"headers": map[string]string{"Accept-Language": "hu-HU"}})
	b.Call("Page.navigate", map[string]any{"url": f.cfg.ShareOrigin + "/g#invalid"})
	waitDocument(t, b, `location.pathname==='/g' && document.querySelector('#guest-continue')?.disabled`)
	b.Run(`assert(el('#guest-message').textContent==='A folytatáshoz nyisd meg újra az eredeti játéklinket.','Hungarian guest fallback');
assert(location.hash===''&&cspErrors.length===0,'guest bootstrap boundary');`)

	b.Navigate(setup)
	b.Run(`await wait(()=>document.querySelectorAll('#setup-board img').length===32);
assert(document.documentElement.lang==='hu','Hungarian page language');`)
	for _, theme := range []string{"light", "dark"} {
		b.Call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-color-scheme", "value": theme}}})
		for _, width := range []int{320, 390, 1440} {
			b.Viewport(width, 1000)
			b.Run(`await frame();assert(document.documentElement.scrollWidth<=innerWidth,'localized layout overflow');`)
		}
	}
	b.Run(`el('#refresh-chess960').click();await wait(()=>el('#chess960-feedback').textContent==='Az új kezdőállás elkészült.');
assert(el('.app-nav').textContent.includes('Játszmák')&&cspErrors.length===0,'fragment changed shell language or CSP');`)
	b.AssertNoErrors()
}

func requireLocalized(t *testing.T, w *httptest.ResponseRecorder, status int, locale string, fragments ...string) {
	t.Helper()
	if w.Code != status || w.Header().Get("Content-Language") != locale || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d, language %q, cache %q", w.Code, w.Header().Get("Content-Language"), w.Header().Get("Cache-Control"))
	}
	for _, fragment := range fragments {
		if !strings.Contains(w.Body.String(), fragment) {
			t.Fatalf("localized response missing %q", fragment)
		}
	}
}
