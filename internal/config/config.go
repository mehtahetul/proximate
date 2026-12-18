// Package config loads and checks the server's settings before it starts.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

// minSecretLength: HS256 is only as strong as its key, and a short one can
// be guessed offline from a single token. `openssl rand -hex 32` gives 64.
const minSecretLength = 32

type Config struct {
	Port           string
	TrustedProxies []string // nil means trust nobody
}

// Load reads .env if there is one, then checks the settings. In Docker there
// is no .env file inside the container: the values are already in the
// environment, and those always win over the file.
func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("read .env file: %w", err)
	}

	// Report everything that is wrong at once, not one problem per restart.
	var problems []error
	for _, name := range []string{"DB_HOST", "DB_PORT", "DB_USER", "DB_NAME", "REDIS_HOST", "REDIS_PORT"} {
		if os.Getenv(name) == "" {
			problems = append(problems, fmt.Errorf("%s is not set", name))
		}
	}
	// Without this check an empty secret would still "work", and anyone
	// could sign a token for any user.
	if len(os.Getenv("JWT_SECRET")) < minSecretLength {
		problems = append(problems, fmt.Errorf("JWT_SECRET must be at least %d characters", minSecretLength))
	}
	if len(problems) > 0 {
		return Config{}, fmt.Errorf("bad settings: %w", errors.Join(problems...))
	}

	cfg := Config{Port: os.Getenv("PORT")}
	if cfg.Port == "" {
		cfg.Port = "8080"
	}
	for _, p := range strings.Split(os.Getenv("TRUSTED_PROXIES"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			cfg.TrustedProxies = append(cfg.TrustedProxies, p)
		}
	}
	return cfg, nil
}
