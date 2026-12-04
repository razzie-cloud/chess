package app

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/razzie-cloud/chess/internal/store"
)

func TestEmptySessionsRedirect(t *testing.T) {
	s := httpStore(t)
	f := newHTTPFixture(t, s)
	check := func(paths []string, status int) {
		t.Helper()
		for _, path := range paths {
			for _, hx := range []bool{false, true} {
				r := httptest.NewRequest("GET", f.cfg.Origin+path, nil)
				if hx {
					r.Header.Set("HX-Request", "true")
				}
				f.sign(r, f.owner, false)
				w := response(f.handler, r)
				if w.Code != status || status == http.StatusSeeOther && w.Header().Get("Location") != "/matches/new" {
					t.Fatalf("%s (HTMX=%t): status=%d headers=%v", path, hx, w.Code, w.Header())
				}
				if path == "/matches" && !strings.Contains(w.Body.String(), "No matches here yet.") {
					t.Fatalf("%s (HTMX=%t): missing empty sessions message", path, hx)
				}
			}
		}
	}
	paths := []string{"/"}
	check(paths, http.StatusSeeOther)
	check([]string{"/matches", "/matches/archive"}, http.StatusOK)
	for _, owner := range []string{f.owner, uuid.NewString()} {
		pgn := "1. e4 *"
		if owner == f.owner {
			pgn = "1. f3 e5 2. g4 Qh4# 0-1"
		}
		if _, err := s.Create(t.Context(), owner, uuid.NewString(), store.Setup{Name: "Opponent", Color: "w", Mode: "custom", PGN: pgn}); err != nil {
			t.Fatal(err)
		}
	}
	check(paths, http.StatusSeeOther)
	check([]string{"/matches", "/matches/archive"}, http.StatusOK)
	for _, pgn := range []string{"", "1. e4 *"} {
		if _, err := s.Create(t.Context(), f.owner, uuid.NewString(), store.Setup{Name: "Opponent", Color: "w", Mode: "standard", PGN: pgn}); err != nil {
			t.Fatal(err)
		}
		check(paths, http.StatusOK)
	}
	before := url.QueryEscape(time.Now().Add(-time.Hour).Format(time.RFC3339Nano) + "|" + uuid.NewString())
	check([]string{"/matches?q=missing", "/matches?status=completed", "/matches?before=" + before}, http.StatusOK)
}

func TestBrowserEmptySessionsRedirect(t *testing.T) {
	f := newHTTPFixture(t, httpStore(t))
	b := browserFixture(t, f)
	b.Call("Page.navigate", map[string]any{"url": f.cfg.Origin + "/"})
	waitDocument(t, b, `location.pathname==='/matches/new'&&document.readyState==='complete'&&document.querySelector('#setup')`)
	for _, theme := range []string{"light", "dark"} {
		b.Call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-color-scheme", "value": theme}}})
		for _, width := range []int{320, 390, 768, 1440} {
			b.Viewport(width, 1000)
			b.Navigate(f.cfg.Origin + "/matches/archive")
			b.Run(`window.header=el('.cloud-header');el('.app-nav a[href="/matches"]').click();await wait(()=>location.pathname==='/matches'&&document.querySelector('.match-list'));await frame();assert(el('.cloud-header')===header,'navigation replaced shell');assert(el('.app-nav a[href="/matches"]').getAttribute('aria-current')==='page','sessions marker missing');assert(el('.match-list').textContent.includes('No matches here yet.'),'empty sessions message missing');assert(document.documentElement.scrollWidth<=innerWidth,'sessions overflow');assert(cspErrors.length===0,'CSP violation');`)
		}
	}
	b.Eval("setTimeout(()=>history.back(),0)")
	waitDocument(t, b, `location.pathname==='/matches/archive'&&document.querySelector('.match-list')`)
	b.Eval("setTimeout(()=>history.forward(),0)")
	waitDocument(t, b, `location.pathname==='/matches'&&document.querySelector('.match-list')`)
	b.AssertNoErrors()
}
