package store

import (
	"database/sql"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/razzie-cloud/chess/internal/game"
)

func undoMutation(t *testing.T, s *Store, id string, a Auth, action, value string) Snapshot {
	t.Helper()
	m := requireSnapshot(t, s, id, a)
	m, _, err := s.Mutate(t.Context(), id, a, Mutation{uuid.NewString(), m.Revision, action, value})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestUndoApprovalRejectionAndReceipts(t *testing.T) {
	s := isolatedStore(t, 1)
	owner := Auth{Owner: uuid.NewString()}
	created := createMatch(t, s, owner.Owner, "w")
	_, session, err := s.Exchange(t.Context(), created.PlayingToken)
	if err != nil {
		t.Fatal(err)
	}
	guest := Auth{Session: session}
	m := requireSnapshot(t, s, created.ID, owner)
	if _, _, err = s.Mutate(t.Context(), m.ID, owner, Mutation{uuid.NewString(), m.Revision, "undo", ""}); !errors.Is(err, ErrConflict) {
		t.Fatalf("undo before first move: %v", err)
	}
	m = undoMutation(t, s, m.ID, owner, "move", "e2e4")
	m = undoMutation(t, s, m.ID, guest, "move", "e7e5")
	before := m.CurrentFEN
	m = undoMutation(t, s, m.ID, owner, "undo", "")
	if m.UndoStatus != "pending" || m.UndoPly != 0 || m.CurrentFEN != before {
		t.Fatal(m)
	}
	for _, action := range []string{"undo-approve", "undo-reject"} {
		_, _, err = s.Mutate(t.Context(), m.ID, owner, Mutation{uuid.NewString(), m.Revision, action, ""})
		requireDenied(t, err)
	}
	_, _, err = s.Mutate(t.Context(), m.ID, Auth{View: created.ViewToken}, Mutation{uuid.NewString(), m.Revision, "undo-approve", ""})
	requireDenied(t, err)
	for _, action := range []string{"undo", "move"} {
		_, _, err = s.Mutate(t.Context(), m.ID, guest, Mutation{uuid.NewString(), m.Revision, action, "g1f3"})
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("pending %s: %v", action, err)
		}
	}
	m = requireSnapshot(t, New(s.DB), m.ID, guest)
	m = undoMutation(t, s, m.ID, guest, "undo-reject", "")
	if m.UndoStatus != "rejected" || m.CurrentFEN != before || len(m.Moves) != 2 {
		t.Fatal(m)
	}
	m = undoMutation(t, s, m.ID, owner, "undo", "")
	request := Mutation{uuid.NewString(), m.Revision, "undo-approve", ""}
	m, _, err = s.Mutate(t.Context(), m.ID, guest, request)
	if err != nil {
		t.Fatal(err)
	}
	if m.UndoStatus != "approved" || m.UndoApprovedAt == nil || m.CurrentFEN != game.StartFEN || len(m.Moves) != 0 || m.Status != "active" {
		t.Fatal(m)
	}
	revision := m.Revision
	approvedAt := *m.UndoApprovedAt
	m, _, err = s.Mutate(t.Context(), m.ID, guest, request)
	if err != nil || m.Revision != revision || !m.UndoApprovedAt.Equal(approvedAt) {
		t.Fatalf("approval replay: %+v %v", m, err)
	}
	m = undoMutation(t, s, m.ID, owner, "move", "d2d4")
	m = undoMutation(t, s, m.ID, guest, "move", "d7d5")
	m = undoMutation(t, s, m.ID, guest, "undo", "")
	if m.UndoPly != 1 {
		t.Fatalf("guest target: %+v", m)
	}
	m = undoMutation(t, s, m.ID, owner, "undo-approve", "")
	if len(m.Moves) != 1 || m.Moves[0].UCI != "d2d4" {
		t.Fatal(m)
	}
	m = undoMutation(t, s, m.ID, owner, "undo", "")
	m = undoMutation(t, s, m.ID, owner, "guest-replace", "")
	if m.UndoStatus != "rejected" {
		t.Fatal(m)
	}
}

func TestUndoBotApprovalCancelsOldCallbacks(t *testing.T) {
	s := isolatedStore(t, 1)
	for _, engine := range []string{"stockfish", "patricia"} {
		for _, replied := range []bool{false, true} {
			owner := Auth{Owner: uuid.NewString()}
			c, err := s.Create(t.Context(), owner.Owner, uuid.NewString(), Setup{Opponent: "bot", BotEngine: engine, BotLevel: 3, Color: "w", Mode: "standard"})
			if err != nil {
				t.Fatal(err)
			}
			m := undoMutation(t, s, c.ID, owner, "move", "e2e4")
			job, err := s.ClaimBotJob(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if replied {
				if err = s.ApplyBotMove(t.Context(), job.ID, "e7e5"); err != nil {
					t.Fatal(err)
				}
			}
			m = undoMutation(t, s, m.ID, owner, "undo", "")
			if m.UndoStatus != "approved" || m.UndoApprovedAt == nil || m.CurrentFEN != game.StartFEN || len(m.Moves) != 0 {
				t.Fatal(m)
			}
			if err = s.ApplyBotMove(t.Context(), job.ID, "e7e5"); err != nil {
				t.Fatal(err)
			}
			next := requireSnapshot(t, s, m.ID, owner)
			if next.Revision != m.Revision || len(next.Moves) != 0 {
				t.Fatal("old callback changed restored position")
			}
			if _, err = s.ClaimBotJob(t.Context()); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("bot still queued: %v", err)
			}
		}
	}
}

func TestUndoCompletedMatchAndConcurrentDecisions(t *testing.T) {
	s := isolatedStore(t, 3)
	owner := Auth{Owner: uuid.NewString()}
	c, err := s.Create(t.Context(), owner.Owner, uuid.NewString(), Setup{Name: "Guest", Color: "b", Mode: "custom", PGN: "1. f3 e5 2. g4 Qh4# 0-1"})
	if err != nil {
		t.Fatal(err)
	}
	_, session, err := s.Exchange(t.Context(), c.PlayingToken)
	if err != nil {
		t.Fatal(err)
	}
	guest := Auth{Session: session}
	m := undoMutation(t, s, c.ID, owner, "undo", "")
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			_, _, err := s.Mutate(t.Context(), m.ID, guest, Mutation{uuid.NewString(), m.Revision, "undo-approve", ""})
			results <- err
		})
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("%d approvals committed", successes)
	}
	m = requireSnapshot(t, s, m.ID, owner)
	if m.Status != "active" || m.Result != "*" || m.Reason != "" || m.CompletedAt != nil || len(m.Moves) != 3 {
		t.Fatal(m)
	}
	g, err := replayMatch(m)
	if err != nil || g.Board.Fen() != m.CurrentFEN {
		t.Fatalf("replay after undo: %v", err)
	}
}
