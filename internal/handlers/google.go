package handlers

import (
	"crypto/rand"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/mehtahetul/proximate/internal/db"
	"github.com/mehtahetul/proximate/internal/google"
	"github.com/mehtahetul/proximate/internal/models"
	"github.com/mehtahetul/proximate/internal/repository"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"
	"gorm.io/gorm"
)

// oauthCookie remembers, for the few minutes someone is at Google, what we
// need to check when they come back.
const oauthCookie = "oauth_flow"

// Google handles "Continue with Google" (the OAuth authorization code flow).
type Google struct {
	oauth oauth2.Config
}

func NewGoogle(clientID, clientSecret, publicURL string) *Google {
	return &Google{oauth: oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		// Must match, character for character, a URI listed in Google Cloud.
		RedirectURL: publicURL + "/auth/google/callback",
		Endpoint:    endpoints.Google,
		Scopes:      []string{"openid", "email"}, // nothing else is needed
	}}
}

// Start — GET /auth/google
// Sends the browser to Google.
func (g *Google) Start(c *gin.Context) {
	// state ties Google's answer to this browser, so nobody can log you in
	// to their account by sending you a callback link. verifier (PKCE) makes
	// a stolen code useless, since only this browser holds it.
	state := rand.Text()
	verifier := oauth2.GenerateVerifier()
	remember := "0"
	if c.Query("remember") == "1" {
		remember = "1"
	}
	setOAuthCookie(c, state+"."+verifier+"."+remember, 10*time.Minute)
	c.Redirect(http.StatusFound, g.oauth.AuthCodeURL(state,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("prompt", "select_account"),
	))
}

// Callback — GET /auth/google/callback
// Google sends the browser back here. This is a page load, not an API call,
// so every outcome is a redirect to the app, with a short code on failure.
func (g *Google) Callback(c *gin.Context) {
	flow, err := c.Cookie(oauthCookie)
	setOAuthCookie(c, "", -time.Second) // one use only
	parts := strings.Split(flow, ".")
	if err != nil || len(parts) != 3 || parts[0] == "" || c.Query("state") != parts[0] {
		backToApp(c, "google-failed", errors.New("google: state does not match"))
		return
	}
	if c.Query("error") != "" { // they pressed Cancel
		backToApp(c, "google-cancelled", nil)
		return
	}

	// Server to Google: swap the one-time code for the person's identity.
	token, err := g.oauth.Exchange(c.Request.Context(), c.Query("code"), oauth2.VerifierOption(parts[1]))
	if err != nil {
		backToApp(c, "google-failed", err)
		return
	}
	idToken, _ := token.Extra("id_token").(string)
	who, err := google.ReadIDToken(idToken, g.oauth.ClientID, time.Now())
	if err != nil {
		backToApp(c, "google-failed", err)
		return
	}

	user, err := signInGoogle(who)
	switch {
	case errors.Is(err, repository.ErrUsePassword):
		backToApp(c, "google-use-password", nil)
		return
	case errors.Is(err, repository.ErrOtherGoogleID):
		backToApp(c, "google-other-account", nil)
		return
	case err != nil:
		backToApp(c, "google-failed", err)
		return
	}

	lifetime := shortSession
	if parts[2] == "1" {
		lifetime = rememberedSession
	}
	if err := setSessionCookie(c, user.ID, lifetime); err != nil {
		backToApp(c, "google-failed", err)
		return
	}
	c.Set("user_id", user.ID.String()) // for the request log
	// The page loads, calls /auth/refresh with the new cookie and is logged in.
	c.Redirect(http.StatusFound, "/")
}

// signInGoogle retries once. Two first-time sign-ins at the same moment can
// both try to create the account; the second then finds the first's.
func signInGoogle(who google.Identity) (models.User, error) {
	user, err := repository.GoogleUser(db.DB, who)
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		user, err = repository.GoogleUser(db.DB, who)
	}
	return user, err
}

func backToApp(c *gin.Context, code string, cause error) {
	if cause != nil {
		c.Error(cause)
	}
	c.Redirect(http.StatusFound, "/?login="+code)
}

// The cookie is Lax, not Strict: Google's redirect back is a visit from
// another site, and a Strict cookie would not be sent with it.
func setOAuthCookie(c *gin.Context, value string, lifetime time.Duration) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     oauthCookie,
		Value:    value,
		Path:     "/auth/google",
		MaxAge:   int(lifetime.Seconds()),
		HttpOnly: true,
		Secure:   overHTTPS(c),
		SameSite: http.SameSiteLaxMode,
	})
}
