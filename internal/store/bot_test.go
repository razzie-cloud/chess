package store

import (
	"database/sql"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func TestBotTurnsPersistAndCallbacksAreIdempotent(t *testing.T) {
	s := isolatedStore(t, 2)
	owner := uuid.NewString()
	for _, engine := range []string{"stockfish", "patricia", "maia"} {
		for _, color := range []string{"w", "b"} {
			created, err := s.Create(t.Context(), owner, uuid.NewString(), Setup{Opponent: "bot", BotLevel: 3, BotEngine: engine, Color: color, Mode: "standard"})
			if err != nil || created.PlayingToken != "" {
				t.Fatalf("create: %+v %v", created, err)
			}
			a := Auth{Owner: owner}
			m := requireSnapshot(t, s, created.ID, a)
			if m.Status != "active" || m.BotLevel != 3 || m.BotEngine != engine {
				t.Fatal(m)
			}
			if _, _, err = s.Mutate(t.Context(), m.ID, a, Mutation{uuid.NewString(), m.Revision, "guest-replace", ""}); !errors.Is(err, ErrDenied) {
				t.Fatalf("bot guest grant allowed: %v", err)
			}
			var grants int
			if err = s.DB.QueryRow(`SELECT count(*) FROM match_guest_links WHERE match_id=$1`, m.ID).Scan(&grants); err != nil || grants != 0 {
				t.Fatalf("bot has guest grant: %d %v", grants, err)
			}
			if color == "w" {
				if _, err = s.ClaimBotJob(t.Context()); !errors.Is(err, sql.ErrNoRows) {
					t.Fatalf("queued before human turn: %v", err)
				}
				if _, _, err = s.Mutate(t.Context(), m.ID, a, Mutation{uuid.NewString(), m.Revision, "move", "e2e4"}); err != nil {
					t.Fatal(err)
				}
			}
			job, err := s.ClaimBotJob(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.ClaimBotJob(t.Context()); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("lease ignored: %v", err)
			}
			// A management revision invalidates the old job and queues the same turn again.
			m = requireSnapshot(t, s, m.ID, a)
			if _, _, err = s.Mutate(t.Context(), m.ID, a, Mutation{uuid.NewString(), m.Revision, "view-replace", ""}); err != nil {
				t.Fatal(err)
			}
			if err = s.ApplyBotMove(t.Context(), job.ID, "e2e4"); err != nil {
				t.Fatal(err)
			}
			next, err := s.ClaimBotJob(t.Context())
			if err != nil || next.ID == job.ID || next.Engine != engine || next.Level != 3 {
				t.Fatalf("new revision did not refresh job: %+v %v", next, err)
			}
			move := "e2e4"
			if color == "w" {
				move = "e7e5"
			}
			if err = s.ApplyBotMove(t.Context(), next.ID, "a1a8"); !errors.Is(err, ErrInvalid) {
				t.Fatalf("illegal bot move accepted: %v", err)
			}
			// Independent replicas receive a duplicated callback concurrently.
			other := New(s.DB)
			var wg sync.WaitGroup
			for _, storage := range []*Store{s, other} {
				wg.Go(func() {
					if err := storage.ApplyBotMove(t.Context(), next.ID, move); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			m = requireSnapshot(t, s, m.ID, a)
			plies := 1
			if color == "w" {
				plies = 2
			}
			if len(m.Moves) != plies || m.Moves[plies-1].Actor != "bot" {
				t.Fatalf("callback applied twice or wrong actor: %+v", m.Moves)
			}
			if _, err = s.ClaimBotJob(t.Context()); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("bot queued on owner turn: %v", err)
			}
			if _, _, err = s.Mutate(t.Context(), m.ID, a, Mutation{uuid.NewString(), m.Revision, "delete", "confirmed"}); err != nil {
				t.Fatal(err)
			}
			if err = s.ApplyBotMove(t.Context(), next.ID, move); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestBotResignationAndDeletionCancelPendingJobs(t *testing.T) {
	s := isolatedStore(t, 2)
	owner := uuid.NewString()
	for _, action := range []string{"resign", "delete"} {
		created, err := s.Create(t.Context(), owner, uuid.NewString(), Setup{Opponent: "bot", BotLevel: 5, Color: "b", Mode: "standard"})
		if err != nil {
			t.Fatal(err)
		}
		job, err := s.ClaimBotJob(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = s.Mutate(t.Context(), created.ID, Auth{Owner: owner}, Mutation{uuid.NewString(), 0, action, "confirmed"}); err != nil {
			t.Fatal(err)
		}
		if err = s.ApplyBotMove(t.Context(), job.ID, "e2e4"); err != nil {
			t.Fatal(err)
		}
		if _, err = s.ClaimBotJob(t.Context()); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("job survived %s: %v", action, err)
		}
	}
}

func TestBotEngineValidationAndCreationReceipts(t *testing.T) {
	s := isolatedStore(t, 2)
	owner, request := uuid.NewString(), uuid.NewString()
	setup := Setup{Opponent: "bot", BotLevel: 1, Color: "b", Mode: "standard"}
	invalid := setup
	invalid.BotEngine = "unknown"
	if _, err := s.Create(t.Context(), owner, request, invalid); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown engine accepted: %v", err)
	}
	created, err := s.Create(t.Context(), owner, request, setup)
	if err != nil {
		t.Fatal(err)
	}
	m := requireSnapshot(t, s, created.ID, Auth{Owner: owner})
	if m.BotEngine != "stockfish" {
		t.Fatalf("legacy selection changed engine: %+v", m)
	}
	// Simulate a receipt from the original client with its former display name.
	legacy := setup
	legacy.Name = "Stockfish · Beginner"
	if _, err := s.DB.Exec(`UPDATE mutation_receipts SET digest=$1 WHERE actor=$2 AND request_id=$3`, canonical(legacy), owner, request); err != nil {
		t.Fatal(err)
	}
	replayed, err := s.Create(t.Context(), owner, request, setup)
	if err != nil || !replayed.Replay || replayed.ID != created.ID {
		t.Fatalf("legacy receipt lost: %+v %v", replayed, err)
	}
	setup.BotEngine = "patricia"
	if _, err := s.Create(t.Context(), owner, request, setup); !errors.Is(err, ErrPayload) {
		t.Fatalf("engine not bound to receipt: %v", err)
	}
}

func TestMaiaRejectsChess960BeforeCreatingMatch(t *testing.T) {
	s := isolatedStore(t, 2)
	owner := uuid.NewString()
	for _, setup := range []Setup{
		{Opponent: "bot", BotEngine: "maia", BotLevel: 1, Color: "w", Mode: "chess960", Chess960Index: "0"},
		{Opponent: "bot", BotEngine: "maia", BotLevel: 1, Color: "w", Mode: "custom", FEN: "4k3/8/8/8/8/8/8/RK5R w HA - 0 1"},
	} {
		if _, err := s.Create(t.Context(), owner, uuid.NewString(), setup); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted incompatible Maia game: %v", err)
		}
	}
	var count int
	if err := s.DB.QueryRow(`SELECT count(*) FROM matches WHERE creator_id=$1`, owner).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rejected game persisted: %d %v", count, err)
	}
}
