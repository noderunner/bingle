package session

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxNameRunes is the most characters (not bytes) a player's name may have.
const MaxNameRunes = 40

// The refusals of a player's name. They are plain words, with no front door's
// prefix: each door says them as its own.
var (
	ErrNameRequired = errors.New("player_name is required")
	ErrNameTooLong  = fmt.Errorf("player_name must be at most %d characters", MaxNameRunes)
	ErrNameControl  = errors.New("player_name must not contain control characters")
)

// CheckName is the rule for a player's name that every front door keeps to: not
// blank, at most MaxNameRunes characters, no control character, all judged on
// the name without its surrounding space. It returns the refusal, or nil.
func CheckName(name string) error {
	if strings.TrimSpace(name) == "" {
		return ErrNameRequired
	}
	return checkNameChars(name)
}

// checkNameChars is CheckName for what a name is made of, leaving a blank
// name to the callers that have always allowed one.
func checkNameChars(name string) error {
	trimmed := strings.TrimSpace(name)
	if utf8.RuneCountInString(trimmed) > MaxNameRunes {
		return ErrNameTooLong
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return ErrNameControl
		}
	}
	return nil
}
