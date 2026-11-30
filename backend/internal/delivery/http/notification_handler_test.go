package http

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"billing-backend/config"
	"billing-backend/internal/websocket"
	"billing-backend/pkg/utils"

	"github.com/gin-gonic/gin"
)

func TestNotificationWebSocketAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{
		SecretKey:                "test-secret-key",
		AccessTokenExpireMinutes: 30,
	}

	router := gin.New()
	router.GET("/ws/notifications", HandleWebSocket(cfg))

	// Ensure GlobalHub is nil so a valid JWT stops cleanly at Hub check instead of upgrading
	prevHub := websocket.GlobalHub
	websocket.GlobalHub = nil
	defer func() { websocket.GlobalHub = prevHub }()

	t.Run("rejects missing token", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ws/notifications", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", w.Code)
		}
	})

	t.Run("rejects invalid token", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ws/notifications?token=invalid.jwt.token", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", w.Code)
		}
	})

	t.Run("accepts valid query token before hub check", func(t *testing.T) {
		tok, err := utils.GenerateJWT(cfg, 1, "admin@test.local", "admin")
		if err != nil {
			t.Fatalf("failed to generate jwt: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "/ws/notifications?token="+tok, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500 (passed auth, stopped at nil GlobalHub), got %d", w.Code)
		}
	})

	t.Run("accepts valid bearer token before hub check", func(t *testing.T) {
		tok, err := utils.GenerateJWT(cfg, 1, "admin@test.local", "admin")
		if err != nil {
			t.Fatalf("failed to generate jwt: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "/ws/notifications", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500 (passed auth, stopped at nil GlobalHub), got %d", w.Code)
		}
	})
}
