package http

import (
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

var allowedUploadTypes = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".pdf":  "application/pdf",
}

func saveValidatedUpload(c *gin.Context, file *multipart.FileHeader, subDir, prefix string) (fileURL, detectedType string, size int64, status int, errMsg string) {
	ext := strings.ToLower(filepath.Ext(file.Filename))
	expectedType, ok := allowedUploadTypes[ext]
	if !ok {
		return "", "", 0, http.StatusBadRequest, "Tipe file tidak diizinkan. Hanya .jpg, .jpeg, .png, .webp, dan .pdf yang diperbolehkan"
	}

	src, err := file.Open()
	if err != nil {
		return "", "", 0, http.StatusBadRequest, "Gagal membaca file yang diunggah"
	}
	buf := make([]byte, 512)
	n, readErr := io.ReadFull(src, buf)
	src.Close()
	if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
		return "", "", 0, http.StatusBadRequest, "Gagal memeriksa konten file"
	}

	detectedType = http.DetectContentType(buf[:n])
	if detectedType != expectedType {
		return "", "", 0, http.StatusBadRequest, "Konten file tidak sesuai dengan ekstensi yang diizinkan"
	}

	uniqueFilename := fmt.Sprintf("%s%d%s", prefix, time.Now().UnixNano(), ext)
	dir := filepath.Join("./uploads", subDir)
	if err := os.MkdirAll(dir, os.ModePerm); err != nil {
		return "", "", 0, http.StatusInternalServerError, "Failed to create upload directory"
	}

	filePath := filepath.Join(dir, uniqueFilename)
	if err := c.SaveUploadedFile(file, filePath); err != nil {
		return "", "", 0, http.StatusInternalServerError, "Failed to save file: " + err.Error()
	}

	if fileInfo, err := os.Stat(filePath); err == nil {
		size = fileInfo.Size()
	}

	fileURL = fmt.Sprintf("/static/uploads/%s/%s", subDir, uniqueFilename)
	return fileURL, detectedType, size, http.StatusOK, ""
}

// NewUploadsHandler registers routes for file uploads
func NewUploadsHandler(r *gin.RouterGroup, authMiddleware gin.HandlerFunc) {
	g := r.Group("/uploads")
	g.Use(authMiddleware)
	{
		g.POST("/evidence", uploadFile("evidence"))
		g.POST("/speedtest", uploadFile("speedtest"))
		g.POST("/chat", uploadFile("chat"))
	}
}

func uploadFile(subDir string) gin.HandlerFunc {
	return func(c *gin.Context) {
		file, err := c.FormFile("file")
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "No file uploaded"})
			return
		}

		fileURL, contentType, size, status, errMsg := saveValidatedUpload(c, file, subDir, "")
		if status != http.StatusOK {
			c.JSON(status, gin.H{"error": errMsg})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"file_url":     fileURL,
			"filename":     file.Filename,
			"content_type": contentType,
			"size":         size,
		})
	}
}
