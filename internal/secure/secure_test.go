package secure

import (
	"strings"
	"testing"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("rahasia-123")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=") {
		t.Fatalf("unexpected hash format: %s", hash)
	}
	if !VerifyPassword(hash, "rahasia-123") {
		t.Error("correct password rejected")
	}
	if VerifyPassword(hash, "salah") {
		t.Error("wrong password accepted")
	}
	hash2, _ := HashPassword("rahasia-123")
	if hash == hash2 {
		t.Error("hashes should be salted uniquely")
	}
	if VerifyPassword("not-a-hash", "x") {
		t.Error("malformed hash accepted")
	}
}

func TestTokensAndHashing(t *testing.T) {
	tok := RandomToken(32)
	if len(tok) < 40 {
		t.Errorf("token too short: %q", tok)
	}
	if RandomToken(32) == tok {
		t.Error("tokens should be random")
	}
	h := HashToken(tok)
	if len(h) != 64 || strings.Contains(h, tok) {
		t.Errorf("unexpected token hash: %q", h)
	}
	hv := HashVisitor("salt1", "1.2.3.4", "UA", "slug")
	if len(hv) != 24 {
		t.Errorf("visitor hash length = %d", len(hv))
	}
	if hv == HashVisitor("salt2", "1.2.3.4", "UA", "slug") {
		t.Error("visitor hash should change with daily salt")
	}
	if hv != HashVisitor("salt1", "1.2.3.4", "UA", "slug") {
		t.Error("visitor hash should be deterministic within a day")
	}
}
