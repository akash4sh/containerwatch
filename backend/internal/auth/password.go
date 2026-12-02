package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/mail"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	passwordPrefix = "$argon2id$v=19$m=65536,t=1,p=4$"
	MaxPassword    = 1024
	MinPassword    = 15
)

var encoding = base64.RawStdEncoding

func HashPassword(password string) string {
	var salt [16]byte
	rand.Read(salt[:])
	key := passwordKey(password, salt[:])
	return passwordPrefix + encoding.EncodeToString(salt[:]) + "$" + encoding.EncodeToString(key)
}

func passwordKey(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 1, 64*1024, 4, 32)
}

func verifyPassword(password, hash string) bool {
	encoded, ok := strings.CutPrefix(hash, passwordPrefix)
	if !ok {
		return false
	}
	saltText, keyText, ok := strings.Cut(encoded, "$")
	if !ok || len(saltText) != 22 || len(keyText) != 43 {
		return false
	}
	salt, err := encoding.DecodeString(saltText)
	if err != nil || len(salt) != 16 {
		return false
	}
	key, err := encoding.DecodeString(keyText)
	if err != nil || len(key) != 32 {
		return false
	}
	return subtle.ConstantTimeCompare(passwordKey(password, salt), key) == 1
}

func NormalizeEmail(input string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(input))
	if len(email) == 0 || len(email) > 254 || strings.IndexFunc(email, func(r rune) bool {
		return r < 33 || r > 126
	}) >= 0 {
		return "", errors.New("invalid email address")
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return "", errors.New("invalid email address")
	}
	return email, nil
}
