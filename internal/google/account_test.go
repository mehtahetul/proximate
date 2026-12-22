package google

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestDecide(t *testing.T) {
	owned := Identity{Authoritative: true}
	notOwned := Identity{}
	tests := []struct {
		name  string
		who   Identity
		known bool
		email Existing
		want  Action
	}{
		{"new person", owned, false, Existing{}, Create},
		{"new person, outside mailbox", notOwned, false, Existing{}, Create},
		{"returning", owned, true, Existing{Found: true, HasGoogle: true}, LogIn},
		{"returning after email change", owned, true, Existing{}, LogIn},
		{"password account", owned, false, Existing{Found: true}, Link},
		{"password account, outside mailbox", notOwned, false, Existing{Found: true}, UsePassword},
		{"email on another Google account", owned, false, Existing{Found: true, HasGoogle: true}, OtherGoogleID},
	}
	for _, tt := range tests {
		if got := Decide(tt.who, tt.known, tt.email); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestReadIDToken(t *testing.T) {
	now := time.Now()
	good := func() jwt.MapClaims {
		return jwt.MapClaims{
			"iss": "https://accounts.google.com", "aud": "me", "sub": "123",
			"email": "Alice@Gmail.com", "email_verified": true, "exp": now.Add(time.Hour).Unix(),
		}
	}
	read := func(c jwt.MapClaims) (Identity, error) {
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte("any"))
		if err != nil {
			t.Fatal(err)
		}
		return ReadIDToken(token, "me", now)
	}

	who, err := read(good())
	if err != nil || who.Email != "alice@gmail.com" || !who.Authoritative {
		t.Fatalf("good token: %+v, %v", who, err)
	}

	bad := map[string]any{
		"iss": "https://evil.example", "aud": "another-app", "sub": "",
		"email_verified": false, "exp": now.Add(-time.Minute).Unix(),
	}
	for claim, value := range bad {
		c := good()
		c[claim] = value
		if _, err := read(c); err == nil {
			t.Errorf("accepted a bad %q", claim)
		}
	}
}
