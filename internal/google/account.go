// Package google holds the rules for "Continue with Google": what Google
// told us, and which account that lets someone into. No database or HTTP
// here, so every rule can be tested on its own.
package google

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Identity is what we learn from Google about the person signing in.
type Identity struct {
	Subject       string // Google's permanent ID for this account
	Email         string // lowercase
	Authoritative bool   // Google itself controls this mailbox
}

type claims struct {
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	HostedDomain  string `json:"hd"` // set for Google Workspace accounts
	jwt.RegisteredClaims
}

// ReadIDToken checks and reads the ID token that comes with Google's access
// token. The signature is not checked, which is safe ONLY because our server
// got the token straight from Google over HTTPS. Never use this on a token
// that arrived from a browser.
func ReadIDToken(idToken, clientID string, now time.Time) (Identity, error) {
	var c claims
	if _, _, err := jwt.NewParser().ParseUnverified(idToken, &c); err != nil {
		return Identity{}, err
	}
	switch {
	case c.Issuer != "https://accounts.google.com" && c.Issuer != "accounts.google.com":
		return Identity{}, errors.New("id token: wrong issuer")
	case !slices.Contains(c.Audience, clientID):
		return Identity{}, errors.New("id token: made for another app")
	case c.ExpiresAt == nil || !now.Before(c.ExpiresAt.Time):
		return Identity{}, errors.New("id token: expired")
	case c.Subject == "" || c.Email == "":
		return Identity{}, errors.New("id token: missing subject or email")
	case !c.EmailVerified:
		return Identity{}, errors.New("id token: email not verified")
	}
	email := strings.ToLower(c.Email)
	return Identity{
		Subject:       c.Subject,
		Email:         email,
		Authoritative: c.HostedDomain != "" || strings.HasSuffix(email, "@gmail.com"),
	}, nil
}

// Action is what to do with a Google sign-in.
type Action int

const (
	Create        Action = iota // nobody has this account or email yet
	LogIn                       // this Google account has signed in before
	Link                        // join the password account with this email
	UsePassword                 // Google can't prove who owns this mailbox
	OtherGoogleID               // the email belongs to another Google account
)

// Existing is the account already using the person's email, if any.
type Existing struct {
	Found     bool
	HasGoogle bool
}

// Decide picks the action. knownSubject says an account already has this
// Google ID; that wins over email, because an email address can change.
func Decide(who Identity, knownSubject bool, sameEmail Existing) Action {
	switch {
	case knownSubject:
		return LogIn
	case !sameEmail.Found:
		return Create
	case sameEmail.HasGoogle:
		return OtherGoogleID
	case !who.Authoritative:
		return UsePassword
	default:
		return Link
	}
}
