package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	for _, tc := range []struct {
		name, mode, address, url, ttl string
		wantOrigin                    string
		secure                        bool
	}{
		{"production", "", ":8080", "https://Watch.example:443/", "2h", "https://watch.example", true},
		{"development", "development", "127.0.0.1:8080", "", "2h", "http://localhost:8080", false},
		{"production cleartext", "", "", "http://localhost:8080", "", "", false},
		{"development exposed", "development", ":8080", "", "", "", false},
		{"development public URL", "development", "", "http://watch.example", "", "", false},
		{"invalid origin path", "", "", "https://watch.example/login", "", "", false},
		{"invalid origin port", "", "", "https://watch.example:65536", "", "", false},
		{"invalid TTL", "", "", "https://watch.example", "1s", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgresql:///containerwatch")
			t.Setenv("APP_ENV", tc.mode)
			t.Setenv("HTTP_ADDR", tc.address)
			t.Setenv("APP_BASE_URL", tc.url)
			t.Setenv("SESSION_TTL", tc.ttl)
			t.Setenv("LOG_LEVEL", "info")
			cfg, err := Load()
			if tc.wantOrigin == "" {
				if err == nil {
					t.Fatal("invalid configuration accepted")
				}
				return
			}
			if err != nil || cfg.Origin != tc.wantOrigin || cfg.Secure != tc.secure || cfg.SessionTTL != 2*time.Hour {
				t.Fatalf("unexpected origin or session settings: %v", err)
			}
		})
	}
}

func TestFileSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte("sample-secret\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CW_TEST_SECRET_FILE", path)
	value, err := FileSecret("CW_TEST_SECRET_FILE", "")
	if err != nil || value != "sample-secret" {
		t.Fatal("secret file did not load")
	}
	if _, err := FileSecret("CW_TEST_SECRET_FILE", "conflicting-secret"); err == nil {
		t.Fatal("accepted conflicting credential sources")
	}
	if err := os.WriteFile(path, []byte("two\nlines"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := FileSecret("CW_TEST_SECRET_FILE", ""); err == nil {
		t.Fatal("accepted a multiline credential")
	}
}
