package auth

import "testing"

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatalf("HashPassword error: %v", err)
	}
	if !VerifyPassword("correct-horse-battery", hash) {
		t.Fatal("expected password verification to succeed")
	}
	if VerifyPassword("wrong-password", hash) {
		t.Fatal("expected wrong password verification to fail")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected error for short password")
	}
}

func TestOpaqueToken(t *testing.T) {
	raw1, hash1, err := NewOpaqueToken()
	if err != nil {
		t.Fatalf("NewOpaqueToken error: %v", err)
	}
	raw2, hash2, err := NewOpaqueToken()
	if err != nil {
		t.Fatalf("NewOpaqueToken error: %v", err)
	}
	if raw1 == raw2 || hash1 == hash2 {
		t.Fatal("expected unique tokens")
	}
	if HashToken(raw1) != hash1 {
		t.Fatal("expected deterministic SHA-256 hash")
	}
}
