package app

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/razzie-cloud/chess/internal/game"
	"github.com/razzie-cloud/chess/internal/store"
	"github.com/razzie-cloud/chess/internal/web"
)

func TestUndoNoticeVisibility(t *testing.T) {
	for _, tc := range []struct {
		name, status, role string
		age                time.Duration
		botLevel           int
		visible, expires   bool
	}{
		{"recent approval", "approved", "owner", 29 * time.Second, 0, true, true},
		{"expired approval", "approved", "owner", 31 * time.Second, 0, false, false},
		{"rejection", "rejected", "owner", time.Hour, 0, true, false},
		{"pending", "pending", "owner", time.Hour, 0, true, false},
		{"bot approval", "approved", "owner", time.Second, 3, false, false},
		{"bot pending", "pending", "owner", time.Second, 3, false, false},
		{"viewer", "approved", "viewer", time.Second, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			approved := time.Now().Add(-tc.age)
			m := store.Snapshot{Match: store.Match{ID: "test", InitialFEN: game.StartFEN, CurrentFEN: game.StartFEN, Status: "active", UndoStatus: tc.status, UndoColor: "w", UndoApprovedAt: &approved, BotLevel: tc.botLevel}, Role: tc.role, Color: "w"}
			p := (&Server{}).matchData(httptest.NewRequest("GET", "https://chess.example/matches/test", nil), m)
			var body bytes.Buffer
			if err := web.Render(&body, "state", p); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(body.String(), `class="sidebar-section undo-controls"`) != tc.visible || strings.Contains(body.String(), "data-undo-expires=") != tc.expires {
				t.Fatal(body.String())
			}
		})
	}
}
