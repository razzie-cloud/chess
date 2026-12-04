package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"net/http"

	"github.com/razzie-cloud/chess/internal/game"
)

const MaiaURL = "http://127.0.0.1:8081/predict"

// Maia is an independent AGPL executable. Only its public HTTP data contract
// crosses this boundary; no Maia packages are linked into the MIT worker.
func predictMaia(ctx context.Context, endpoint string, g *game.Game, level int) (string, error) {
	if g.Chess960 {
		return "", errors.New("Maia supports standard chess only")
	}
	history := make([]string, 0, 7)
	for i := max(0, len(g.History)-8); i < len(g.History)-1; i++ {
		history = append(history, g.History[i].Fen())
	}
	input := struct {
		FEN      string   `json:"fen"`
		History  []string `json:"history"`
		Self     int      `json:"elo_self"`
		Opponent int      `json:"elo_opponent"`
	}{g.Board.Fen(), history, Difficulties[level-1].MaiaElo, Difficulties[level-1].MaiaElo}
	data, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := Client()
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("Maia request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("Maia prediction unavailable")
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, (64<<10)+1))
	if err != nil || len(data) > 64<<10 {
		return "", errors.New("invalid Maia response")
	}
	var prediction struct {
		Moves []struct {
			UCI         string  `json:"uci"`
			Probability float64 `json:"probability"`
		} `json:"moves"`
	}
	if err = json.Unmarshal(data, &prediction); err != nil {
		return "", errors.New("invalid Maia response")
	}
	// Validate the full distribution against our authoritative rules, including
	// converting ordinary king-destination castling back to canonical rook UCI.
	var total float64
	seen := make(map[string]bool)
	for i := range prediction.Moves {
		m := &prediction.Moves[i]
		move, err := game.LegalMove(g.Board, m.UCI, false)
		if err != nil || math.IsNaN(m.Probability) || math.IsInf(m.Probability, 0) || m.Probability < 0 || m.Probability > 1 {
			return "", errors.New("invalid Maia move distribution")
		}
		m.UCI = move.Uci(g.Board)
		if seen[m.UCI] {
			return "", errors.New("duplicate Maia move")
		}
		seen[m.UCI] = true
		total += m.Probability
	}
	if total <= 0 {
		return "", errors.New("empty Maia move distribution")
	}
	// Sampling the policy preserves human-like variation instead of always
	// selecting the most likely move. Normalization tolerates float rounding.
	target := rand.Float64() * total
	var selected string
	for _, m := range prediction.Moves {
		if m.Probability > 0 {
			selected = m.UCI
		}
		target -= m.Probability
		if target < 0 {
			return m.UCI, nil
		}
	}
	return selected, nil
}
