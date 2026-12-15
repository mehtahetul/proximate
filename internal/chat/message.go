// Package chat holds the parts of messaging that need no database or HTTP.
package chat

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const MaxMessageLength = 2000 // characters, not bytes

var (
	ErrEmptyMessage   = errors.New("message is empty")
	ErrMessageTooLong = errors.New("message is longer than 2000 characters")
	ErrInvalidText    = errors.New("message contains invalid characters")
)

// CleanBody trims surrounding whitespace and checks the result.
func CleanBody(raw string) (string, error) {
	body := strings.TrimSpace(raw)
	if body == "" {
		return "", ErrEmptyMessage
	}
	// Postgres TEXT can't store a NUL character.
	if !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		return "", ErrInvalidText
	}
	// Count runes: len() counts bytes, and one Hindi letter is 3 of those.
	if utf8.RuneCountInString(body) > MaxMessageLength {
		return "", ErrMessageTooLong
	}
	return body, nil
}
