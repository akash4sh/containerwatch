package hosts

import (
	"bytes"
	"strings"
	"testing"
)

func TestSecretDigest(t *testing.T) {
	token, hash := secret("cwe_")
	other, _ := secret("cwe_")
	if token == other || !strings.HasPrefix(token, "cwe_") || !bytes.Equal(digest(token, "cwe_"), hash) || len(hash) != 32 {
		t.Fatal("invalid secret generation or digest")
	}
	if digest(token, "cwa_") != nil || digest(token+"=", "cwe_") != nil {
		t.Fatal("accepted wrong secret purpose or noncanonical encoding")
	}
}
