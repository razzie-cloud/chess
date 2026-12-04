// Package bot defines the private engine API and shared bounded worker.
package bot

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type Request struct {
	ID      string `json:"id"`
	PGN     string `json:"pgn"`
	Level   int    `json:"level"`
	Webhook string `json:"webhook"`
	Engine  string `json:"engine,omitempty"`
}

type Result struct {
	ID  string `json:"id"`
	UCI string `json:"uci"`
}

type Difficulty struct {
	Level          int
	Name           string
	StockfishSkill int
	PatriciaSkill  int
	MaiaElo        int
	Millis         int
}

var Difficulties = []Difficulty{
	{1, "Easiest", 0, 1, 600, 100},
	{2, "Easy", 3, 2, 1000, 200},
	{3, "Medium", 7, 4, 1400, 350},
	{4, "Hard", 12, 8, 1800, 600},
	{5, "Hardest", 20, 21, 2200, 1000},
}

type Engine struct{ ID, Name string }

var Engines = []Engine{{"stockfish", "Stockfish"}, {"patricia", "Patricia"}, {"maia", "Maia 3"}}

// Missing engine selections from existing clients continue to mean Stockfish.
func EngineID(id string) string {
	if id == "" {
		return "stockfish"
	}
	return id
}

func EngineName(id string) string {
	for _, engine := range Engines {
		if engine.ID == EngineID(id) {
			return engine.Name
		}
	}
	return ""
}

func Name(engine string, level int) string {
	if level < 1 || level > len(Difficulties) {
		return ""
	}
	if name := EngineName(engine); name != "" {
		return name + " · " + Difficulties[level-1].Name
	}
	return ""
}

func Authorized(r *http.Request, token string) bool {
	return len(token) >= 32 && len(r.Header.Values("Authorization")) == 1 && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) == 1
}

// Decode rejects trailing values and unknown fields as well as oversized bodies.
func Decode(w http.ResponseWriter, r *http.Request, target any, limit int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

func ValidURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(raw, "\r\n#") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return true
}

func Client() *http.Client {
	return &http.Client{Transport: &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 2}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
