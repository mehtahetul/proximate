package repository

import (
	"errors"

	"github.com/mehtahetul/proximate/internal/google"
	"github.com/mehtahetul/proximate/internal/models"
	"gorm.io/gorm"
)

var (
	ErrUsePassword   = errors.New("sign in with your password")
	ErrOtherGoogleID = errors.New("email belongs to another Google account")
)

// GoogleUser returns the account for this Google sign-in, creating or
// linking one if needed. Everything happens in one transaction, so a link
// can't half-happen and leave an old session alive.
func GoogleUser(db *gorm.DB, who google.Identity) (models.User, error) {
	var user models.User
	err := db.Transaction(func(tx *gorm.DB) error {
		known, err := findUser(tx.Raw("SELECT * FROM users WHERE google_sub = ?", who.Subject), &user)
		if err != nil {
			return err
		}
		var same google.Existing
		if !known {
			// FOR UPDATE: two sign-ins can't both link this row.
			same.Found, err = findUser(tx.Raw("SELECT * FROM users WHERE email = ? FOR UPDATE", who.Email), &user)
			if err != nil {
				return err
			}
			same.HasGoogle = user.GoogleSub != nil
		}

		switch google.Decide(who, known, same) {
		case google.LogIn:
			return nil
		case google.Create:
			// An empty password matches nothing: bcrypt rejects it.
			user = models.User{Email: who.Email, GoogleSub: &who.Subject}
			return tx.Create(&user).Error
		case google.Link:
			// Whoever set that password never proved they own the email, so
			// it goes, along with every session it opened.
			err := tx.Exec("UPDATE users SET google_sub = ?, password = '', updated_at = NOW() WHERE id = ?",
				who.Subject, user.ID).Error
			if err != nil {
				return err
			}
			return tx.Where("user_id = ?", user.ID).Delete(&models.RefreshToken{}).Error
		case google.UsePassword:
			return ErrUsePassword
		default:
			return ErrOtherGoogleID
		}
	})
	return user, err
}

// findUser runs the query into user and says whether it found a row.
func findUser(query *gorm.DB, user *models.User) (bool, error) {
	result := query.Scan(user)
	return result.RowsAffected > 0, result.Error
}
