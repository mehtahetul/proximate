package pagination

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"

	"github.com/google/uuid"
)

// NearbyCursor marks the last person the client has already seen.
type NearbyCursor struct {
	DistanceMetres float64
	UserID         uuid.UUID
}

var ErrInvalidCursor = errors.New("invalid cursor")

// EncodeCursor encrypts the cursor, because it holds an exact distance and
// base64 alone can be decoded by anyone. `search` names the search it came
// from; the cursor can't be used with a different one.
func EncodeCursor(c NearbyCursor, search string) (string, error) {
	aead, err := cursorCipher()
	if err != nil {
		return "", fmt.Errorf("encode cursor: %w", err)
	}
	// Always 24 bytes. The length of a JSON number would hint at its size.
	raw := binary.BigEndian.AppendUint64(nil, math.Float64bits(c.DistanceMetres))
	raw = append(raw, c.UserID[:]...)
	return base64.RawURLEncoding.EncodeToString(aead.Seal(nil, nil, raw, []byte(search))), nil
}

// DecodeCursor reverses EncodeCursor. It fails if the cursor was changed,
// or belongs to a different search.
func DecodeCursor(s, search string) (NearbyCursor, error) {
	aead, err := cursorCipher()
	if err != nil {
		return NearbyCursor{}, fmt.Errorf("decode cursor: %w", err)
	}
	sealed, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return NearbyCursor{}, ErrInvalidCursor
	}
	raw, err := aead.Open(nil, nil, sealed, []byte(search))
	if err != nil || len(raw) != 24 {
		return NearbyCursor{}, ErrInvalidCursor
	}
	return NearbyCursor{
		DistanceMetres: math.Float64frombits(binary.BigEndian.Uint64(raw)),
		UserID:         uuid.UUID(raw[8:]),
	}, nil
}

// cursorCipher is AES-256-GCM, which hides the contents and detects changes.
// Its key is derived from JWT_SECRET, so cursors and login tokens never
// share a key and there is no extra secret to manage.
func cursorCipher() (cipher.AEAD, error) {
	mac := hmac.New(sha256.New, []byte(os.Getenv("JWT_SECRET")))
	mac.Write([]byte("nearby cursor"))
	block, err := aes.NewCipher(mac.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
