package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"time"

	"crypto/sha256"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/mehtahetul/proximate/internal/db"
	"github.com/mehtahetul/proximate/internal/models"
	"github.com/mehtahetul/proximate/internal/ratelimit"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// ── Register ────────────────────────────────────────────────────────────────

type RegisterRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=6"`
}

func Register(c *gin.Context) {
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Hash the password — never store plaintext
	hashed, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		serverError(c, "could not hash password", err)
		return
	}

	user := models.User{
		Email:    req.Email,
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

	token, err := generateJWT(user.ID.String())
	if err != nil {
		serverError(c, "could not generate token", err)
		return
	}

	refreshToken, err := generateRefreshToken(user.ID.String())
	if err != nil {
		serverError(c, "could not generate refresh token", err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"access_token":  token,
		"refresh_token": refreshToken,
		"user":          user,
	})
}

// ── Login ────────────────────────────────────────────────────────────────────

type LoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

// loginsPerMinute is per email and IP address together.
const loginsPerMinute = 10

func Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Slows password guessing against one account. Counting email and IP
	// together means a stranger can't lock you out by failing as you.
	// Hashed so that no email address is stored in Redis.
	who := sha256.Sum256([]byte(req.Email + "|" + c.ClientIP()))
	if !ratelimit.Allow(c.Request.Context(), "login_account", hex.EncodeToString(who[:]), loginsPerMinute, time.Minute) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many login attempts, wait a minute"})
		return
	}

	var user models.User
	if err := db.DB.Where("email = ?", req.Email).First(&user).Error; errors.Is(err, gorm.ErrRecordNotFound) {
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

	token, err := generateJWT(user.ID.String())
	if err != nil {
		serverError(c, "could not generate token", err)
		return
	}

	refreshToken, err := generateRefreshToken(user.ID.String())
	if err != nil {
		serverError(c, "could not generate refresh token", err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"access_token":  token,
		"refresh_token": refreshToken,
		"user":          user,
	})
}

// ── Helper ───────────────────────────────────────────────────────────────────

func generateJWT(userID string) (string, error) {
	claims := jwt.MapClaims{
		"sub": userID,
		"exp": time.Now().Add(15 * time.Minute).Unix(), // short-lived now
		"iat": time.Now().Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(os.Getenv("JWT_SECRET")))
}

// generateRefreshToken creates a cryptographically random token string
// and stores it in the DB tied to the given userID
func generateRefreshToken(userID string) (string, error) {
	// Generate 32 random bytes and hex-encode them → 64 character string
	// This is NOT a JWT — it's just a random unguessable string
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tokenString := hex.EncodeToString(b)

	// Parse userID string back to uuid.UUID for the model
	uid, err := uuid.Parse(userID)
	if err != nil {
		return "", err
	}

	refreshToken := models.RefreshToken{
		UserID:    uid,
		Token:     tokenString,
		ExpiresAt: time.Now().Add(7 * 24 * time.Hour), // 7 days
	}

	if err := db.DB.Create(&refreshToken).Error; err != nil {
		return "", err
	}

	return tokenString, nil
}

// Refresh — POST /auth/refresh
type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

func Refresh(c *gin.Context) {
	var req RefreshRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Look up the refresh token in DB
	var rt models.RefreshToken
	if err := db.DB.Where("token = ?", req.RefreshToken).First(&rt).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		// Token not found — either never existed or already deleted (logged out)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid refresh token"})
		return
	} else if err != nil {
		serverError(c, "could not refresh session", err)
		return
	}

	// Check expiry manually — belt and suspenders
	if time.Now().After(rt.ExpiresAt) {
		// Clean up expired token
		db.DB.Delete(&rt)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "refresh token expired"})
		return
	}

	// Issue a new access token
	newAccessToken, err := generateJWT(rt.UserID.String())
	if err != nil {
		serverError(c, "could not generate token", err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"access_token": newAccessToken,
	})
}

// Logout — POST /auth/logout
type LogoutRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

func Logout(c *gin.Context) {
	var req LogoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Delete the refresh token — this kills the session
	if err := db.DB.Where("token = ?", req.RefreshToken).Delete(&models.RefreshToken{}).Error; err != nil {
		serverError(c, "could not log out", err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "logged out"})
}
