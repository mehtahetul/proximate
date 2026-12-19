package pagination

import (
	"testing"

	"github.com/google/uuid"
)

func TestCursor(t *testing.T) {
	t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
	want := NearbyCursor{DistanceMetres: 61.98147933, UserID: uuid.New()}

	sealed, err := EncodeCursor(want, "search A")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DecodeCursor(sealed, "search A"); err != nil || got != want {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
	if _, err := DecodeCursor(sealed, "search B"); err == nil {
		t.Error("a cursor from another search was accepted")
	}

	tampered := []byte(sealed)
	tampered[20] ^= 1 // still a valid base64 character
	for _, bad := range []string{"", "not a cursor", string(tampered)} {
		if _, err := DecodeCursor(bad, "search A"); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}

	far, _ := EncodeCursor(NearbyCursor{DistanceMetres: 4999.12345678, UserID: want.UserID}, "search A")
	if len(far) != len(sealed) {
		t.Error("cursor length depends on the distance")
	}
}
