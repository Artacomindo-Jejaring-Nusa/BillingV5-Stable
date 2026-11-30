package http

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
)

func performUploadRequest(router *gin.Engine, path, filename string, content []byte) *httptest.ResponseRecorder {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		panic(err)
	}
	if _, err := part.Write(content); err != nil {
		panic(err)
	}
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestUploadValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	api := router.Group("/api/v1")
	NewUploadsHandler(api, func(c *gin.Context) { c.Next() })

	defer os.RemoveAll("./uploads")

	t.Run("rejects html extension", func(t *testing.T) {
		w := performUploadRequest(router, "/api/v1/uploads/evidence", "evil.html", []byte("<html><script>alert(1)</script></html>"))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("rejects svg extension", func(t *testing.T) {
		w := performUploadRequest(router, "/api/v1/uploads/evidence", "icon.svg", []byte("<svg onload=alert(1)></svg>"))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("rejects spoofed jpg with html content", func(t *testing.T) {
		w := performUploadRequest(router, "/api/v1/uploads/evidence", "fake.jpg", []byte("<html><script>alert(1)</script></html>"))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("accepts valid png", func(t *testing.T) {
		// Minimal valid PNG magic header + IHDR bytes
		pngHeader := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 'I', 'H', 'D', 'R'}
		w := performUploadRequest(router, "/api/v1/uploads/evidence", "photo.png", pngHeader)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
	})
}
