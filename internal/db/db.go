package db

import (
	"fmt"
	"net/url"
	"os"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var DB *gorm.DB

// databaseURL builds the Postgres connection URL from .env values.
// url.UserPassword escapes special characters in the password, so a
// password containing '@' or '/' can't break the URL.
func databaseURL(scheme string) string {
	// Fine unencrypted while Postgres is on the same machine. A database
	// reached over a real network must set DB_SSLMODE=require or stricter.
	sslmode := os.Getenv("DB_SSLMODE")
	if sslmode == "" {
		sslmode = "disable"
	}
	u := url.URL{
		Scheme:   scheme,
		User:     url.UserPassword(os.Getenv("DB_USER"), os.Getenv("DB_PASSWORD")),
		Host:     os.Getenv("DB_HOST") + ":" + os.Getenv("DB_PORT"),
		Path:     os.Getenv("DB_NAME"),
		RawQuery: url.Values{"sslmode": {sslmode}}.Encode(),
	}
	return u.String()
}

func Connect() error {
	var err error
	DB, err = gorm.Open(postgres.Open(databaseURL("postgres")), &gorm.Config{
		Logger: queryLogger{},
		// Turns Postgres's "unique violation" into gorm.ErrDuplicatedKey.
		TranslateError: true,
	})
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	return nil
}
