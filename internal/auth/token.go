// Package auth validates access tokens. Both the HTTP middleware and the
// WebSocket handler use it, so the security checks exist in one place.
package auth

import (
	"errors"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

var ErrInvalidToken = errors.New("invalid or expired token")

// ParseAccessToken checks signature and expiry, and returns whose token it
// is and when it stops being valid.
func ParseAccessToken(tokenString string) (userID uuid.UUID, expiresAt time.Time, err error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		// Only accept HMAC signing. This blocks the "alg:none" attack, where
		// a token with no signature claims to be valid.
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(os.Getenv("JWT_SECRET")), nil
	}, jwt.WithExpirationRequired())
	if err != nil || !token.Valid {
		return uuid.Nil, time.Time{}, ErrInvalidToken
	}

	sub, err := token.Claims.GetSubject()
	if err != nil {
		return uuid.Nil, time.Time{}, ErrInvalidToken
	}
	userID, err = uuid.Parse(sub)
	if err != nil {
		return uuid.Nil, time.Time{}, ErrInvalidToken
	}
	exp, err := token.Claims.GetExpirationTime()
	if err != nil || exp == nil {
		return uuid.Nil, time.Time{}, ErrInvalidToken
	}
	return userID, exp.Time, nil
}
