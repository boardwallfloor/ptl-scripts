// Package secure holds password hashing, token and CSRF helpers.
package secure

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters (OWASP-recommended minimum profile, fast enough on a 1 vCPU VPS).
const (
	argonTime    = 2
	argonMemory  = 19 * 1024 // KiB = 19 MiB
	argonThreads = 1
	argonKeyLen  = 32
	saltLen      = 16
)

var ErrBadHash = errors.New("invalid password hash format")

func b64(b []byte) string { return base64.RawStdEncoding.EncodeToString(b) }

// HashPassword returns a PHC-formatted argon2id hash.
func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads, b64(salt), b64(key)), nil
}

// VerifyPassword checks a password against a PHC-formatted argon2id hash in constant time.
func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var mem, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &t, &p); err != nil || mem == 0 || t == 0 || p == 0 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, t, mem, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash is used to equalise timing for unknown login emails.
var dummyHash, _ = HashPassword("dummy-password-for-timing")

// BurnTime performs a throwaway verification so unknown-email logins take similar time.
func BurnTime(password string) {
	_ = VerifyPassword(dummyHash, password)
}

// RandomToken returns a URL-safe random string of n random bytes.
func RandomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken returns the hex SHA-256 of a session token (only hashes are stored).
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// HashVisitor returns a short non-reversible hash for view de-duplication.
func HashVisitor(salt, ip, ua, slug string) string {
	sum := sha256.Sum256([]byte(salt + "|" + ip + "|" + ua + "|" + slug))
	return hex.EncodeToString(sum[:12])
}

// ParseInt parses a positive integer env/query value with a fallback.
func ParseInt(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return n
}
