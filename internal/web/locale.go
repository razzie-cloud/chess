package web

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"golang.org/x/text/language"
)

// Language's zero value uses the English source messages.
type Language string

const Hungarian Language = "hu"

var languageMatcher = language.NewMatcher([]language.Tag{language.English, language.Hungarian})

//go:embed locale/hu.json
var hungarianJSON []byte

var hungarianCatalog = func() map[string]string {
	var catalog map[string]string
	if err := json.Unmarshal(hungarianJSON, &catalog); err != nil {
		panic(err)
	}
	return catalog
}()

func SelectLanguage(accept string) Language {
	if _, index := language.MatchStrings(languageMatcher, accept); index == 1 {
		return Hungarian
	}
	return ""
}

func (l Language) Tag() string {
	if l == Hungarian {
		return "hu"
	}
	return "en"
}

func (l Language) T(source string, args ...any) string {
	if l == Hungarian {
		if translated := hungarianCatalog[source]; translated != "" {
			source = translated
		}
	}
	if len(args) == 0 {
		return source
	}
	return fmt.Sprintf(source, args...)
}

func (l Language) Count(count int, singular, plural string) string {
	if count == 1 {
		return l.T(singular, count)
	}
	return l.T(plural, count)
}

type turnIndicator struct{ Piece, Text string }

func (l Language) DisplayTurn(side string) turnIndicator {
	switch side {
	case "Black":
		return turnIndicator{"bN", l.T("Black to move")}
	case "White":
		return turnIndicator{"wN", l.T("White to move")}
	}
	return turnIndicator{}
}

func (l Language) BrowserMessages() map[string]string {
	return map[string]string{
		"leaveDraft":        l.T("Leave this unsaved position or PGN draft?"),
		"chess960Ready":     l.T("New starting position ready."),
		"chess960Failed":    l.T("Unable to refresh. Your current position is kept; try again."),
		"sessionExpired":    l.T("Your cloud session expired."),
		"signIn":            l.T("Sign in again"),
		"matchUnavailable":  l.T("This match is no longer available or your access expired. Reopen your playing link."),
		"castle":            l.T("Castle {move}"),
		"viewDisabled":      l.T("Public viewing is disabled. Ask the creator to create a viewing link."),
		"exportUnavailable": l.T("The export is unavailable. Refresh your access."),
		"pollInterrupted":   l.T("Connection interrupted. Retrying…"),
		"sendingRequest":    l.T("Sending request…"),
		"requestRejected":   l.T("Request not accepted. Refreshing the position…"),
		"requestUncertain":  l.T("The request may have arrived. Checking the saved position…"),
		"sendingMove":       l.T("Sending move…"),
		"updateFailed":      l.T("The response could not update this match. Checking the saved position…"),
		"moveRejected":      l.T("Move not accepted. Refreshing the position…"),
		"moveUncertain":     l.T("The move may have arrived. Checking the saved position…"),
		"puzzleRejected":    l.T("Unable to verify this move. Your boards are preserved; try again."),
		"puzzleInterrupted": l.T("Connection interrupted. Your boards are preserved; retry the move."),
		"guestMissing":      l.T("Reopen the original playing link to continue."),
		"guestUnavailable":  l.T("This playing link is unavailable. Ask the creator for a current link."),
		"guestInterrupted":  l.T("Unable to connect. Try opening the playing link again."),
		"pageUnavailable":   l.T("Unable to load this page."),
		"openPage":          l.T("Open this page to sign in again or retry."),
	}
}
