package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"net/http"

	"github.com/malbrecht/chess"
	"github.com/razzie-cloud/chess/internal/game"
	"github.com/razzie-cloud/chess/internal/gifstream"
	"github.com/razzie/chessimage"
)

const (
	gifSquare   = 64
	gifSize     = 8 * gifSquare
	maxGIFMoves = 512
	maxGIFBytes = 32 << 20
)

var (
	errGIFLimit = errors.New("GIF export supports at most 512 moves and 32 MiB. Export the complete game as PGN instead.")
	errGIFBusy  = errors.New("GIF rendering is busy. Please try again shortly.")
	gifSlots    = make(chan struct{}, 2)
	gifPalette  = legacyGIFPalette()
)

// Match the original RazChess palette, including its antialiasing colors.
func legacyGIFPalette() color.Palette {
	pieces := []color.Color{color.White, color.Black, color.Gray{Y: 128}}
	squares := []color.Color{
		color.RGBA{240, 217, 181, 255}, color.RGBA{181, 136, 99, 255},
		color.RGBA{247, 193, 99, 255}, color.RGBA{215, 149, 54, 255},
		color.RGBA{255, 0, 0, 255},
	}
	palette := append(color.Palette{}, pieces...)
	palette = append(palette, squares...)
	for _, piece := range pieces {
		for _, square := range squares {
			r1, g1, b1, _ := piece.RGBA()
			r2, g2, b2, _ := square.RGBA()
			palette = append(palette, color.RGBA{uint8((r1 + r2) / 2), uint8((g1 + g2) / 2), uint8((b1 + b2) / 2), 255})
		}
	}
	return palette
}

func gifFrame(board *chess.Board, last string) (*image.Paletted, error) {
	renderer, err := chessimage.NewRendererFromFEN(board.Fen())
	if err != nil {
		return nil, err
	}
	if len(last) >= 4 {
		from, err := chessimage.TileFromAN(last[:2])
		if err != nil {
			return nil, err
		}
		to, err := chessimage.TileFromAN(last[2:4])
		if err != nil {
			return nil, err
		}
		renderer.SetLastMove(chessimage.LastMove{From: from, To: to})
	}
	if check, _ := board.IsCheckOrMate(); check {
		for sq, piece := range board.Piece {
			if piece == chess.Piece(board.SideToMove|chess.King) {
				tile, err := chessimage.TileFromAN(chess.Sq(sq).String())
				if err != nil {
					return nil, err
				}
				renderer.SetCheckTile(tile)
				break
			}
		}
	}
	rendered, err := renderer.Render(chessimage.Options{PieceRatio: 1, BoardSize: gifSize})
	if err != nil {
		return nil, err
	}
	frame := image.NewPaletted(rendered.Bounds(), gifPalette)
	draw.Draw(frame, frame.Bounds(), rendered, image.Point{}, draw.Over)
	return frame, nil
}

type gifWriter struct {
	ctx context.Context
	buf bytes.Buffer
}

func (w *gifWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) > maxGIFBytes-w.buf.Len() {
		return 0, errGIFLimit
	}
	return w.buf.Write(p)
}

// RenderGIF consumes an already-authorized consistent snapshot. Frames are
// rendered and encoded one at a time; only the bounded output is retained.
func RenderGIF(ctx context.Context, g *game.Game) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if g == nil || g.Board == nil || len(g.Moves) > maxGIFMoves || len(g.History) != len(g.Moves)+1 {
		return nil, errGIFLimit
	}
	select {
	case gifSlots <- struct{}{}:
		defer func() { <-gifSlots }()
	default:
		return nil, errGIFBusy
	}
	writer := &gifWriter{ctx: ctx}
	err := gifstream.Encode(writer, image.Pt(gifSize, gifSize), len(g.History), func(i int) (*image.Paletted, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		board := g.History[i]
		if board == nil {
			return nil, errGIFLimit
		}
		last := ""
		if i > 0 {
			last = g.Moves[i-1].UCI
		}
		return gifFrame(board, last)
	})
	if err != nil {
		return nil, err
	}
	// Keep the embedded artwork's attribution with a downloaded derivative.
	comment := []byte("Cburnett chess artwork; CC BY-SA 3.0: https://creativecommons.org/licenses/by-sa/3.0/ . Source: https://commons.wikimedia.org/wiki/Category:PNG_chess_pieces/Standard_transparent . GIF artwork uses the same license.")
	writer.buf.Truncate(writer.buf.Len() - 1)
	if _, err := writer.Write(append(append([]byte{0x21, 0xfe, byte(len(comment))}, comment...), 0, 0x3b)); err != nil {
		return nil, err
	}
	return writer.buf.Bytes(), nil
}

func (s *Server) writeGIF(w http.ResponseWriter, r *http.Request, g *game.Game) {
	data, err := RenderGIF(r.Context(), g)
	if err != nil {
		w.Header().Del("Content-Disposition")
		switch {
		case errors.Is(err, errGIFLimit):
			localizedHTTPError(w, r, errGIFLimit.Error(), http.StatusUnprocessableEntity)
		case errors.Is(err, errGIFBusy):
			w.Header().Set("Retry-After", "2")
			localizedHTTPError(w, r, errGIFBusy.Error(), http.StatusServiceUnavailable)
		default:
			s.fail(w, r, err)
		}
		return
	}
	w.Header().Set("Content-Type", "image/gif")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
