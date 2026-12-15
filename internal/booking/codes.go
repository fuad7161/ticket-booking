package booking

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
)

// codeAlphabet has 32 symbols with no 0/O/1/I, so codes can be read aloud
// and typed without mistakes. 32 divides 256, so b%32 has no modulo bias.
const (
	codeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	codeLength   = 8
)

// newCode returns a random booking code such as "K7QX3MWD" (40 bits).
// It is unique per provider; the caller retries on the rare collision.
func newCode() string {
	var b [codeLength]byte
	_, _ = rand.Read(b[:]) // never fails (crypto/rand panics on broken systems)
	for i := range b {
		b[i] = codeAlphabet[b[i]%byte(len(codeAlphabet))]
	}
	return string(b[:])
}

// NormalizeCode turns what a person typed ("k7qx 3mwd", "K7QX-3MWD") into
// the stored form.
func NormalizeCode(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '\t':
			return -1
		}
		if r >= 'a' && r <= 'z' {
			return r - 'a' + 'A'
		}
		return r
	}, s)
}

// manageToken derives the secret for a booking's manage link from the
// idempotency key: HMAC-SHA256(tokenKey, provider || key). Deriving it
// (instead of storing it) lets a retried form submit get the same link back
// while the database only ever holds its hash.
func (e *Engine) manageToken(providerID int64, idempotencyKey string) string {
	mac := hmac.New(sha256.New, e.tokenKey)
	mac.Write([]byte("booking-manage-token\x00"))
	mac.Write([]byte(strconv.FormatInt(providerID, 10)))
	mac.Write([]byte{0})
	mac.Write([]byte(idempotencyKey))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// hashToken is what is stored and looked up for a manage token.
func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
