package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/mehtahetul/proximate/internal/connection"
	"github.com/mehtahetul/proximate/internal/db"
	"github.com/mehtahetul/proximate/internal/models"
	profilerules "github.com/mehtahetul/proximate/internal/profile"
	"github.com/mehtahetul/proximate/internal/repository"
	"gorm.io/gorm"
)

// ── Create Profile ───────────────────────────────────────────────────────────

type CreateProfileRequest struct {
	Name        string   `json:"name"`
	Headline    string   `json:"headline"`
	CompanyName string   `json:"company_name"`
	Bio         string   `json:"bio"`
	Skills      []string `json:"skills"`
	LinkedInURL string   `json:"linkedin_url"`
}

func CreateProfile(c *gin.Context) {
	userIDStr := c.MustGet("user_id").(string)
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		serverError(c, "invalid user id in token", err)
		return
	}

	var req CreateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	profile := models.Profile{
		UserID:      userID,
		Name:        req.Name,
		Headline:    req.Headline,
		CompanyName: req.CompanyName,
		Bio:         req.Bio,
		Skills:      pq.StringArray(req.Skills),
		LinkedInURL: req.LinkedInURL,
	}

	if err := profilerules.Clean(&profile); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// UNIQUE (user_id) is what rejects a second profile.
	if err := db.DB.Create(&profile).Error; errors.Is(err, gorm.ErrDuplicatedKey) {
		c.JSON(http.StatusConflict, gin.H{"error": "profile already exists"})
		return
	} else if err != nil {
		serverError(c, "could not create profile", err)
		return
	}

	c.JSON(http.StatusCreated, profile)
}

// ── Update Profile (partial) ─────────────────────────────────────────────────

// Pointer fields let us distinguish "not sent" (nil) from "sent as empty" (&"").
type UpdateProfileRequest struct {
	Name        *string   `json:"name"`
	Headline    *string   `json:"headline"`
	CompanyName *string   `json:"company_name"`
	Bio         *string   `json:"bio"`
	Skills      *[]string `json:"skills"`
	LinkedInURL *string   `json:"linkedin_url"`
}

func UpdateProfile(c *gin.Context) {
	userIDStr := c.MustGet("user_id").(string)
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		serverError(c, "invalid user id in token", err)
		return
	}

	var profile models.Profile
	if err := db.DB.Where("user_id = ?", userID).First(&profile).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "profile not found"})
		return
	} else if err != nil {
		serverError(c, "could not load profile", err)
		return
	}

	var req UpdateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Only change fields that were actually sent in the request
	if req.Name != nil {
		profile.Name = *req.Name
	}
	if req.Headline != nil {
		profile.Headline = *req.Headline
	}
	if req.CompanyName != nil {
		profile.CompanyName = *req.CompanyName
	}
	if req.Bio != nil {
		profile.Bio = *req.Bio
	}
	if req.Skills != nil {
		profile.Skills = pq.StringArray(*req.Skills)
	}
	if req.LinkedInURL != nil {
		profile.LinkedInURL = *req.LinkedInURL
	}

	// Check the whole result, so an edit can't leave a profile that could
	// never have been created.
	if err := profilerules.Clean(&profile); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := db.DB.Save(&profile).Error; err != nil { // also sets updated_at
		serverError(c, "could not update profile", err)
		return
	}
	c.JSON(http.StatusOK, profile)
}

// ── Get My Profile ────────────────────────────────────────────────────────────

func GetMyProfile(c *gin.Context) {
	userIDStr := c.MustGet("user_id").(string)
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		serverError(c, "invalid user id in token", err)
		return
	}

	var profile models.Profile
	if err := db.DB.Where("user_id = ?", userID).First(&profile).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "profile not found"})
		return
	} else if err != nil {
		serverError(c, "could not load profile", err)
		return
	}

	c.JSON(http.StatusOK, profile)
}

// ── Get Profile By User ID ───────────────────────────────────────────────────

func GetProfileByID(c *gin.Context) {
	viewerID, err := uuid.Parse(c.MustGet("user_id").(string))
	if err != nil {
		serverError(c, "invalid user id in token", err)
		return
	}
	targetID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	var profile models.Profile
	if err := db.DB.Where("user_id = ?", targetID).First(&profile).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "profile not found"})
		return
	} else if err != nil {
		serverError(c, "could not load profile", err)
		return
	}

	// Viewing your own profile through this route: show everything.
	if viewerID == targetID {
		c.JSON(http.StatusOK, profile)
		return
	}

	conn, err := repository.GetConnection(db.DB, viewerID, targetID)
	if err != nil {
		serverError(c, "could not load connection", err)
		return
	}
	// A block in either direction: same 404 as a missing profile.
	if conn != nil && conn.Status == connection.StatusBlocked {
		c.JSON(http.StatusNotFound, gin.H{"error": "profile not found"})
		return
	}
	// LinkedIn is for connections only. omitempty drops the blank field.
	if conn == nil || conn.Status != connection.StatusAccepted {
		profile.LinkedInURL = ""
	}

	status := connection.ViewNone
	if conn != nil {
		status = connection.ViewFor(conn.State(), viewerID)
	}
	c.JSON(http.StatusOK, ProfileResponse{Profile: profile, ConnectionStatus: status})
}

// ProfileResponse is someone else's profile plus how you two are connected,
// so the app can show the right buttons without a second request. The
// embedded Profile's fields appear at the top level of the JSON.
type ProfileResponse struct {
	models.Profile
	ConnectionStatus connection.View `json:"connection_status"`
}
