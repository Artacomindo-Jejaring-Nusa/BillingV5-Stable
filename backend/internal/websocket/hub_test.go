package websocket

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsOriginAllowed(t *testing.T) {
	tests := []struct {
		name           string
		origin         string
		allowLocalhost bool
		want           bool
	}{
		{"prod allowed in prod", "https://jpo.jelantik.com", false, true},
		{"staging allowed in prod", "https://staging-jpo.jelantik.com", false, true},
		{"localhost rejected in prod", "http://localhost:5173", false, false},
		{"127.0.0.1 rejected in prod", "http://127.0.0.1:3000", false, false},
		{"localhost allowed in dev", "http://localhost:5173", true, true},
		{"127.0.0.1 allowed in dev", "http://127.0.0.1:8080", true, true},
		{"evil domain rejected", "https://evil.com", true, false},
		{"prefix spoof rejected", "https://jpo.jelantik.com.evil.com", true, false},
		{"localhost spoof rejected", "http://localhost.evil.com", true, false},
		{"http prod rejected", "http://jpo.jelantik.com", true, false},
		{"empty origin rejected by IsOriginAllowed", "", true, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsOriginAllowed(tc.origin, tc.allowLocalhost); got != tc.want {
				t.Fatalf("IsOriginAllowed(%q, %v) = %v, want %v", tc.origin, tc.allowLocalhost, got, tc.want)
			}
		})
	}
}

func TestUpgraderCheckOrigin(t *testing.T) {
	ConfigureOriginPolicy(false)

	t.Run("allows native client with no Origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ws/notifications", nil)
		if !Upgrader.CheckOrigin(req) {
			t.Fatal("expected CheckOrigin to allow empty Origin")
		}
	})

	t.Run("allows production origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ws/notifications", nil)
		req.Header.Set("Origin", "https://jpo.jelantik.com")
		if !Upgrader.CheckOrigin(req) {
			t.Fatal("expected CheckOrigin to allow https://jpo.jelantik.com")
		}
	})

	t.Run("rejects localhost in production", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ws/notifications", nil)
		req.Header.Set("Origin", "http://localhost:5173")
		if Upgrader.CheckOrigin(req) {
			t.Fatal("expected CheckOrigin to reject localhost when allowLocalhost=false")
		}
	})

	t.Run("rejects evil origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ws/notifications", nil)
		req.Header.Set("Origin", "https://attacker.example")
		if Upgrader.CheckOrigin(req) {
			t.Fatal("expected CheckOrigin to reject attacker origin")
		}
	})
}
