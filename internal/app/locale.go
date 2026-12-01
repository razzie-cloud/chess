package app

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/razzie-cloud/chess/internal/bot"
	"github.com/razzie-cloud/chess/internal/game"
	"github.com/razzie-cloud/chess/internal/puzzle"
	"github.com/razzie-cloud/chess/internal/store"
	"github.com/razzie-cloud/chess/internal/web"
)

type languageKey struct{}

func withLanguage(r *http.Request) *http.Request {
	locale := web.SelectLanguage(strings.Join(r.Header.Values("Accept-Language"), ","))
	return r.WithContext(context.WithValue(r.Context(), languageKey{}, locale))
}

func requestLanguage(r *http.Request) web.Language {
	locale, _ := r.Context().Value(languageKey{}).(web.Language)
	return locale
}

func languageHeaders(w http.ResponseWriter, locale web.Language) {
	w.Header().Set("Content-Language", locale.Tag())
	w.Header().Add("Vary", "Accept-Language")
}

func localizedHTTPError(w http.ResponseWriter, r *http.Request, source string, status int) {
	locale := requestLanguage(r)
	languageHeaders(w, locale)
	http.Error(w, locale.T(source), status)
}

func (p Page) OpponentName(match store.Match) string {
	if match.BotLevel >= 1 && match.BotLevel <= len(bot.Difficulties) {
		return p.T("%s · %s", bot.EngineName(match.BotEngine), p.T(bot.Difficulties[match.BotLevel-1].Name))
	}
	return match.GuestName
}

func (p Page) MatchStatus(status string) string {
	switch status {
	case "pending", "active", "completed":
		return p.T(status)
	default:
		return status
	}
}

func reasonText(locale web.Language, reason string) string {
	switch reason {
	case "checkmate", "stalemate", "resignation":
		return locale.T(reason)
	case "seventy_five_moves":
		return locale.T("seventy-five-move rule")
	case "insufficient_material":
		return locale.T("insufficient material")
	case "fivefold_repetition":
		return locale.T("fivefold repetition")
	case "imported_result":
		return locale.T("imported result")
	default:
		return reason
	}
}

func (p Page) MatchReason(reason string) string {
	return reasonText(p.Language, reason)
}

func validationText(locale web.Language, err error) string {
	var input *game.InputError
	if errors.As(err, &input) {
		args := make([]any, len(input.Args))
		for i, arg := range input.Args {
			switch arg := arg.(type) {
			case error:
				detail := validationText(locale, arg)
				if detail == "" {
					detail = locale.T(store.ErrInvalid.Error())
				}
				args[i] = detail
			case game.EndReason:
				args[i] = reasonText(locale, string(arg))
			default:
				args[i] = arg
			}
		}
		return locale.T(input.Format, args...)
	}
	for _, known := range []error{
		puzzle.ErrIncorrectMove, puzzle.ErrInvalidMove, store.ErrPuzzleState,
	} {
		if errors.Is(err, known) {
			return locale.T(known.Error())
		}
	}
	return ""
}

func invalidRequestText(locale web.Language, err error) string {
	text := locale.T(store.ErrInvalid.Error())
	if detail := validationText(locale, err); detail != "" {
		return text + " " + detail
	}
	return text
}
