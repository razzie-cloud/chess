package app

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"image/gif"
	"testing"

	"github.com/malbrecht/chess"
	"github.com/razzie-cloud/chess/internal/game"
	"github.com/razzie/chessimage"
)

func TestGIFPositionsIncludeCaptureCastleAndPromotion(t *testing.T) {
	for _, tc := range []struct {
		name, fen string
		moves     []string
	}{
		{"capture", game.StartFEN, []string{"e2e4", "d7d5", "e4d5"}},
		{"en passant", "7k/8/8/3pP3/8/8/8/7K w - d6 0 1", []string{"e5d6"}},
		{"castle", "r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1", []string{"e1h1"}},
		{"checkmate", game.StartFEN, []string{"f2f3", "e7e5", "g2g4", "d8h4"}},
		{"initial check", "7k/8/8/8/8/8/8/K6r w - - 0 1", nil},
		{"Chess960 castle", "r3k1r1/8/8/8/8/8/8/R3K1R1 w GAga - 0 1", []string{"e1a1"}},
		{"promotion", "7k/P7/8/8/8/8/8/7K w - - 0 1", []string{"a7a8n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, err := game.Replay(tc.fen, tc.moves, false)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := RenderGIF(t.Context(), g)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := gif.DecodeAll(bytes.NewReader(encoded))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(encoded, []byte("Cburnett")) || !bytes.Contains(encoded, []byte("creativecommons.org/licenses/by-sa/3.0")) {
				t.Fatal("downloaded artwork lost attribution")
			}
			if len(decoded.Image) != len(tc.moves)+1 || decoded.Config.Width != gifSize || decoded.Config.Height != gifSize {
				t.Fatal("GIF omitted initial or played positions")
			}
			if decoded.LoopCount != -1 {
				t.Fatal("legacy GIF should play once")
			}
			for i, frame := range decoded.Image {
				if decoded.Delay[i] != 100 {
					t.Fatalf("frame %d lost legacy one-second timing", i)
				}
				board := g.History[i]
				renderer, err := chessimage.NewRendererFromFEN(board.Fen())
				if err != nil {
					t.Fatal(err)
				}
				if i > 0 {
					move := g.Moves[i-1].UCI
					from, _ := chessimage.TileFromAN(move[:2])
					to, _ := chessimage.TileFromAN(move[2:4])
					renderer.SetLastMove(chessimage.LastMove{From: from, To: to})
				}
				if check, _ := board.IsCheckOrMate(); check {
					for sq, piece := range board.Piece {
						if piece == chess.Piece(board.SideToMove|chess.King) {
							tile, _ := chessimage.TileFromAN(chess.Sq(sq).String())
							renderer.SetCheckTile(tile)
						}
					}
				}
				reference, err := renderer.Render(chessimage.Options{BoardSize: 512, PieceRatio: 1})
				if err != nil {
					t.Fatal(err)
				}
				// Compare every decoded pixel with the original library's rendering,
				// including piece shapes, coordinates, move highlights and check tiles.
				for y := range 512 {
					for x := range 512 {
						want := color.RGBAModel.Convert(gifPalette.Convert(reference.At(x, y)))
						got := color.RGBAModel.Convert(frame.At(x, y))
						if got != want {
							t.Fatalf("frame %d pixel (%d,%d): got %v, want %v", i, x, y, got, want)
						}
					}
				}
			}
		})
	}
}

func TestGIFCancellationAndBudgets(t *testing.T) {
	g, err := game.New(game.StartFEN, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := RenderGIF(ctx, g); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled render: %v", err)
	}
	tooLong := *g
	tooLong.Moves = make([]game.Move, maxGIFMoves+1)
	if _, err := RenderGIF(t.Context(), &tooLong); !errors.Is(err, errGIFLimit) {
		t.Fatalf("oversized game not rejected: %v", err)
	}
	for range cap(gifSlots) {
		gifSlots <- struct{}{}
	}
	_, err = RenderGIF(t.Context(), g)
	for range cap(gifSlots) {
		<-gifSlots
	}
	if !errors.Is(err, errGIFBusy) {
		t.Fatalf("concurrency bound not enforced: %v", err)
	}
	writer := &gifWriter{ctx: t.Context()}
	writer.buf.Grow(maxGIFBytes)
	_, _ = writer.buf.Write(make([]byte, maxGIFBytes))
	if _, err := writer.Write([]byte{0}); !errors.Is(err, errGIFLimit) {
		t.Fatalf("output bound not enforced: %v", err)
	}
}

func TestGIFMaximumFrameBudgetKeepsEveryPosition(t *testing.T) {
	g, err := game.New(game.StartFEN, false)
	if err != nil {
		t.Fatal(err)
	}
	// Repeat a snapshot to exercise the renderer's largest permitted frame set
	// independently of game adjudication ending a long repetition sequence.
	g.Moves = make([]game.Move, maxGIFMoves)
	g.History = make([]*chess.Board, maxGIFMoves+1)
	for i := range g.History {
		g.History[i] = g.Board
	}
	encoded, err := RenderGIF(t.Context(), g)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := gif.DecodeAll(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.Image) != maxGIFMoves+1 || len(encoded) > maxGIFBytes {
		t.Fatal("maximum export silently truncated or exceeded output budget")
	}
}
