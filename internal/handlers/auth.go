package handlers

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/mehtahetul/proximate/internal/db"
	"github.com/mehtahetul/proximate/internal/models"
	"github.com/mehtahetul/proximate/internal/ratelimit"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// How long someone stays logged in, counted from when they log in.
const (
	shortSession      = 24 * time.Hour
	rememberedSession = 30 * 24 * time.Hour
)

// refreshCookie holds the refresh token in the browser.
const refreshCookie = "refresh_token"

// ── Register ────────────────────────────────────────────────────────────────

type RegisterRequest struct {
	Email    string `json:"email" binding:"required,email,max=255"`
	Password string `json:"password" binding:"required,min=6"`
	Remember bool   `json:"remember"`
}

func Register(c *gin.Context) {
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enter a valid email and a password of at least 6 characters"})
		return
	}

	// Hash the password — never store plaintext
	hashed, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if errors.Is(err, bcrypt.ErrPasswordTooLong) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password is too long, use 72 characters or fewer"})
		return
	} else if err != nil {
		serverError(c, "could not hash password", err)
		return
	}

	user := models.User{
		Email:    normalEmail(req.Email),
		Password: string(hashed),
	}

	// The UNIQUE constraint on email is what rejects duplicates.
	if err := db.DB.Create(&user).Error; errors.Is(err, gorm.ErrDuplicatedKey) {
		c.JSON(http.StatusConflict, gin.H{"error": "email already registered"})
		return
	} else if err != nil {
		serverError(c, "could not create account", err)
		return
	}

	startSession(c, http.StatusCreated, user, req.Remember)
}

// ── Login ────────────────────────────────────────────────────────────────────

type LoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
	Remember bool   `json:"remember"`
}

// loginsPerMinute is per email and IP address together.
const loginsPerMinute = 10

func Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enter your email and password"})
		return
	}

	email := normalEmail(req.Email)

	// Slows password guessing against one account. Counting email and IP
	// together means a stranger can't lock you out by failing as you.
	// Hashed so that no email address is stored in Redis.
	who := sha256.Sum256([]byte(email + "|" + c.ClientIP()))
	if !ratelimit.Allow(c.Request.Context(), "login_account", hex.EncodeToString(who[:]), loginsPerMinute, time.Minute) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many login attempts, wait a minute"})
		return
	}

	var user models.User
	if err := db.DB.Where("email = ?", email).First(&user).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		// Don't reveal whether email exists or not — security best practice
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	} else if err != nil {
		serverError(c, "could not log in", err)
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}

	startSession(c, http.StatusOK, user, req.Remember)
}

// normalEmail makes A@x.com and a@x.com the same account.
func normalEmail(email string) string {
	return strings.ToLower(email)
}

// ── Sessions ─────────────────────────────────────────────────────────────────

// startSession logs the user in. The short-lived access token goes to the
// page's JavaScript. The refresh token goes into a cookie JavaScript can't
// read, so a script injected into the page can't steal the session.
func startSession(c *gin.Context, status int, user models.User, remember bool) {
	lifetime := shortSession
	if remember {
		lifetime = rememberedSession
	}

	accessToken, err := generateJWT(user.ID.String())
	if err != nil {
		serverError(c, "could not generate token", err)
		return
	}
	if err := setSessionCookie(c, user.ID, lifetime); err != nil {
		serverError(c, "could not generate refresh token", err)
		return
	}
	c.JSON(status, gin.H{"access_token": accessToken, "user": user})
}

// setSessionCookie creates a refresh token and puts it in the cookie.
// Password and Google logins both end here.
func setSessionCookie(c *gin.Context, userID uuid.UUID, lifetime time.Duration) error {
	token, err := createRefreshToken(userID, lifetime)
	if err != nil {
		return err
	}
	setRefreshCookie(c, token, lifetime)
	return nil
}

// setRefreshCookie stores the token in the browser. A negative lifetime
// deletes it.
func setRefreshCookie(c *gin.Context, token string, lifetime time.Duration) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     refreshCookie,
		Value:    token,
		Path:     "/auth", // not sent with any other request
		MaxAge:   int(lifetime.Seconds()),
		HttpOnly: true,
		Secure:   overHTTPS(c),
		SameSite: http.SameSiteStrictMode, // never sent from another site
	})
}

// overHTTPS decides whether cookies are marked Secure. Caddy sets this
// header. Plain http://localhost has no HTTPS, and Safari drops Secure
// cookies there.
func overHTTPS(c *gin.Context) bool {
	return c.GetHeader("X-Forwarded-Proto") == "https"
}

func generateJWT(userID string) (string, error) {
	claims := jwt.MapClaims{
		"sub": userID,
		"exp": time.Now().Add(15 * time.Minute).Unix(), // short-lived now
		"iat": time.Now().Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(os.Getenv("JWT_SECRET")))
}

// createRefreshToken stores and returns a random 64-character string. It is
// not a JWT: the database row is what makes it valid, so logging out can
// delete it.
func createRefreshToken(userID uuid.UUID, lifetime time.Duration) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	return token, db.DB.Create(&models.RefreshToken{
		UserID:    userID,
		Token:     token,
		ExpiresAt: time.Now().Add(lifetime),
	}).Error
}

// Refresh — POST /auth/refresh
// Swaps the cookie for a new access token. The page calls this when it
// loads, and whenever its access token has expired.
func Refresh(c *gin.Context) {
	token, err := c.Cookie(refreshCookie)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "not logged in"})
		return
	}

	var rt models.RefreshToken
	err = db.DB.Where("token = ? AND expires_at > NOW()", token).First(&rt).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		setRefreshCookie(c, "", -time.Second)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "session expired, please log in again"})
		return
	} else if err != nil {
		serverError(c, "could not refresh session", err)
		return
	}

	accessToken, err := generateJWT(rt.UserID.String())
	if err != nil {
		serverError(c, "could not generate token", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"access_token": accessToken})
}

// Logout — POST /auth/logout
func Logout(c *gin.Context) {
	if token, err := c.Cookie(refreshCookie); err == nil {
		// Deleting the row ends the session, even if the cookie was copied.
		if err := db.DB.Where("token = ?", token).Delete(&models.RefreshToken{}).Error; err != nil {
			serverError(c, "could not log out", err)
			return
		}
	}
	setRefreshCookie(c, "", -time.Second)
	c.JSON(http.StatusOK, gin.H{"message": "logged out"})
}
