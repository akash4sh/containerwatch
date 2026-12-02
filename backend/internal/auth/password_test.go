package auth

import (
	"crypto/rand"
	"testing"
)

func TestPasswordHash(t *testing.T) {
	password := rand.Text()
	hash := HashPassword(password)
	if hash == HashPassword(password) {
		t.Fatal("password hashes must use a random salt")
	}
	if !verifyPassword(password, hash) || verifyPassword(rand.Text(), hash) {
		t.Fatal("password verification mismatch")
	}
	if verifyPassword(password, hash+"$extra") {
		t.Fatal("malformed hash accepted")
	}
}
