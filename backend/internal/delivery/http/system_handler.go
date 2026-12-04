package http

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"billing-backend/config"
	"billing-backend/internal/domain"
	"billing-backend/internal/middleware"
	"billing-backend/internal/scheduler"
	"billing-backend/pkg/database"
	"billing-backend/pkg/fcm"
	"billing-backend/pkg/mailer"

	"github.com/gin-gonic/gin"
)

type SystemHandler struct {
	usecase      domain.SystemUsecase
	schedulerMgr *scheduler.SchedulerManager
}

func NewSystemHandler(r *gin.RouterGroup, su domain.SystemUsecase, sm *scheduler.SchedulerManager, authMiddleware gin.HandlerFunc) {
	handler := &SystemHandler{
		usecase:      su,
		schedulerMgr: sm,
	}

	// Public read-only maintenance & mobile app update status
	r.GET("/system/maintenance-status", handler.GetMaintenanceStatus)
	r.GET("/system/mobile-update-info", handler.GetMobileUpdateInfo)

	systemGroup := r.Group("/system")
	systemGroup.Use(authMiddleware)
	{
		systemGroup.GET("/settings/:key", handler.GetSetting)
		systemGroup.POST("/settings", middleware.PermissionMiddleware("manage_settings"), handler.SetSetting)
		systemGroup.POST("/broadcast-mobile-update", middleware.PermissionMiddleware("manage_settings"), handler.BroadcastMobileUpdate)
		systemGroup.GET("/email-templates", middleware.PermissionMiddleware("manage_settings"), handler.GetEmailTemplates)
		systemGroup.POST("/send-email", middleware.PermissionMiddleware("manage_settings"), handler.SendEmailBroadcast)

		// Scheduler
		systemGroup.GET("/scheduler/status", middleware.PermissionMiddleware("manage_settings"), handler.GetSchedulerStatus)
		systemGroup.POST("/scheduler/toggle", middleware.PermissionMiddleware("manage_settings"), handler.ToggleScheduler)
		systemGroup.GET("/scheduler/jobs", middleware.PermissionMiddleware("manage_settings"), handler.GetSchedulerJobs)
		systemGroup.POST("/scheduler/jobs/:job_key", middleware.PermissionMiddleware("manage_settings"), handler.UpdateSchedulerJob)
		systemGroup.POST("/scheduler/jobs/:job_key/run", middleware.PermissionMiddleware("manage_settings"), handler.RunSchedulerJob)

		// Syarat & Ketentuan (SK)
		systemGroup.GET("/sk", handler.GetSKAll)
		systemGroup.GET("/sk/:id", handler.GetSKByID)
		systemGroup.POST("/sk", middleware.PermissionMiddleware("manage_sk"), handler.CreateSK)
		systemGroup.PUT("/sk/:id", middleware.PermissionMiddleware("manage_sk"), handler.UpdateSK)
		systemGroup.DELETE("/sk/:id", middleware.PermissionMiddleware("manage_sk"), handler.DeleteSK)

		// Activity & System Logs
		systemGroup.GET("/activity-logs", handler.GetActivityLogs)
		systemGroup.GET("/system-logs", handler.GetSystemLogs)
	}

	// Register top-level compatibility routes for frontend
	compatGroup := r.Group("")
	compatGroup.Use(authMiddleware)
	{
		compatGroup.GET("/activity-logs", handler.GetActivityLogs)
		compatGroup.GET("/activity-logs/", handler.GetActivityLogs)
		compatGroup.GET("/system-logs", handler.GetSystemLogs)
		compatGroup.GET("/system-logs/", handler.GetSystemLogs)
		compatGroup.GET("/sk", handler.GetSKAll)
		compatGroup.GET("/sk/", handler.GetSKAll)
		compatGroup.GET("/sk/:id", handler.GetSKByID)
		compatGroup.POST("/sk", middleware.PermissionMiddleware("manage_sk"), handler.CreateSK)
		compatGroup.POST("/sk/", middleware.PermissionMiddleware("manage_sk"), handler.CreateSK)
		compatGroup.PUT("/sk/:id", middleware.PermissionMiddleware("manage_sk"), handler.UpdateSK)
		compatGroup.PATCH("/sk/:id", middleware.PermissionMiddleware("manage_sk"), handler.UpdateSK)
		compatGroup.DELETE("/sk/:id", middleware.PermissionMiddleware("manage_sk"), handler.DeleteSK)
	}
}

func (h *SystemHandler) GetMaintenanceStatus(c *gin.Context) {
	val, err := h.usecase.GetSetting(c.Request.Context(), "maintenance_mode")
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"key": "maintenance_mode", "value": "false"}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"key": "maintenance_mode", "value": val}})
}

type MobileUpdateInfo struct {
	LatestVersion string `json:"latest_version"`
	ForceUpdate   bool   `json:"force_update"`
	AndroidURL    string `json:"android_url"`
	IOSURL        string `json:"ios_url"`
	Title         string `json:"title"`
	Message       string `json:"message"`
}

func (h *SystemHandler) GetMobileUpdateInfo(c *gin.Context) {
	info := MobileUpdateInfo{
		LatestVersion: "2.1.6",
		ForceUpdate:   false,
		Title:         "Update Aplikasi Portal Ajnusa Tersedia",
		Message:       "Versi terbaru Portal Ajnusa telah tersedia. Segera perbarui aplikasi Anda untuk pengalaman terbaik.",
	}
	val, err := h.usecase.GetSetting(c.Request.Context(), "mobile_app_update")
	if err == nil && strings.TrimSpace(val) != "" {
		var parsed MobileUpdateInfo
		if jsonErr := json.Unmarshal([]byte(val), &parsed); jsonErr == nil {
			if parsed.LatestVersion != "" {
				info.LatestVersion = parsed.LatestVersion
			}
			info.ForceUpdate = parsed.ForceUpdate
			info.AndroidURL = parsed.AndroidURL
			info.IOSURL = parsed.IOSURL
			if parsed.Title != "" {
				info.Title = parsed.Title
			}
			if parsed.Message != "" {
				info.Message = parsed.Message
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": info})
}

type BroadcastMobileUpdateRequest struct {
	Title         string `json:"title" binding:"required"`
	Body          string `json:"body" binding:"required"`
	LatestVersion string `json:"latest_version"`
}

func (h *SystemHandler) BroadcastMobileUpdate(c *gin.Context) {
	var req BroadcastMobileUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Judul dan pesan pengumuman wajib diisi"})
		return
	}

	db := database.GetDB()
	if db == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database belum siap"})
		return
	}

	var tokenStrings []string
	if err := db.WithContext(c.Request.Context()).
		Model(&domain.PelangganFcmToken{}).
		Where("token != ''").
		Distinct("token").
		Pluck("token", &tokenStrings).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal mengambil daftar perangkat mobile: " + err.Error()})
		return
	}

	if len(tokenStrings) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Belum ada perangkat mobile (FCM token) yang terdaftar"})
		return
	}

	data := map[string]string{
		"type":           "app_update",
		"latest_version": strings.TrimSpace(req.LatestVersion),
	}

	go func(tokens []string, title, body string, payload map[string]string) {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		fcm.SendToCustomerTokens(ctx, tokens, title, body, payload)
	}(tokenStrings, strings.TrimSpace(req.Title), strings.TrimSpace(req.Body), data)

	c.JSON(http.StatusOK, gin.H{
		"message":      fmt.Sprintf("Pengumuman update sedang dikirim ke %d perangkat mobile", len(tokenStrings)),
		"device_count": len(tokenStrings),
	})
}

type EmailTemplatePreset struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Subject  string `json:"subject"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	CTALabel string `json:"cta_label"`
	CTAURL   string `json:"cta_url"`
}

func (h *SystemHandler) GetEmailTemplates(c *gin.Context) {
	presets := []EmailTemplatePreset{
		{
			Key:      "invoice_info",
			Name:     "Pemberitahuan Tagihan / Invoice",
			Subject:  "[Artacom] Pemberitahuan Tagihan Layanan Internet",
			Title:    "Pemberitahuan Tagihan Layanan Internet",
			Body:     "Yth. Pelanggan Setia,\n\nTagihan layanan internet Anda untuk periode berjalan telah diterbitkan. Mohon segera melakukan pembayaran sebelum tanggal jatuh tempo agar layanan tetap aktif tanpa gangguan.\n\nAnda dapat melihat rincian tagihan dan melakukan pembayaran melalui aplikasi Portal Ajnusa.",
			CTALabel: "Buka Portal Pelanggan",
			CTAURL:   "https://www.jelantik.com",
		},
		{
			Key:      "policy_update",
			Name:     "Update Regulasi & Kebijakan Privasi",
			Subject:  "[Artacom] Pembaruan Regulasi & Kebijakan Privasi Layanan",
			Title:    "Pembaruan Syarat, Ketentuan & Kebijakan Privasi",
			Body:     "Yth. Pelanggan Setia,\n\nKami informasikan terdapat pembaruan pada Syarat & Ketentuan serta Kebijakan Privasi layanan PT. Artacomindo Jejaring Nusa guna meningkatkan transparansi dan perlindungan data pelanggan.\n\nSilakan meninjau dokumen terbaru melalui tautan di bawah ini.",
			CTALabel: "Lihat Kebijakan Privasi",
			CTAURL:   "https://jpo.jelantik.com/privacy-policy",
		},
		{
			Key:      "mobile_update",
			Name:     "Update Aplikasi Mobile (Android & iOS)",
			Subject:  "[Artacom] Pembaruan Aplikasi Portal Ajnusa Tersedia",
			Title:    "Segera Update Aplikasi Portal Ajnusa",
			Body:     "Yth. Pelanggan Setia,\n\nAplikasi Portal Ajnusa versi terbaru kini telah tersedia di Google Play Store dan Apple App Store dengan peningkatan performa, keamanan, serta kemudahan pengecekan tagihan dan Live Chat.\n\nSilakan perbarui aplikasi Anda sekarang untuk pengalaman terbaik.",
			CTALabel: "Kunjungi Website Resmi",
			CTAURL:   "https://www.ajnusa.com",
		},
		{
			Key:     "custom",
			Name:    "Pengumuman Custom",
			Subject: "[Artacom] Informasi Layanan",
			Title:   "Informasi Layanan Pelanggan",
			Body:    "Yth. Pelanggan Setia,\n\n",
		},
	}
	c.JSON(http.StatusOK, gin.H{"data": presets})
}

type SendEmailBroadcastRequest struct {
	RecipientMode string   `json:"recipient_mode" binding:"required"` // "all", "selected", "custom"
	PelangganIDs  []uint64 `json:"pelanggan_ids"`
	CustomEmails  []string `json:"custom_emails"`
	Subject       string   `json:"subject" binding:"required"`
	Title         string   `json:"title" binding:"required"`
	Body          string   `json:"body" binding:"required"`
	CTALabel      string   `json:"cta_label"`
	CTAURL        string   `json:"cta_url"`
	IsHTML        bool     `json:"is_html"`
}

func (h *SystemHandler) SendEmailBroadcast(c *gin.Context) {
	var req SendEmailBroadcastRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Subject, judul, pesan, dan mode penerima wajib diisi"})
		return
	}

	cfg := config.GlobalConfig
	if cfg == nil || strings.TrimSpace(cfg.SMTPHost) == "" || strings.TrimSpace(cfg.SMTPUser) == "" || strings.TrimSpace(cfg.SMTPPassword) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Konfigurasi SMTP server (SMTP_HOST, SMTP_USER, SMTP_PASSWORD) belum diisi di environment server"})
		return
	}

	db := database.GetDB()
	if db == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database belum siap"})
		return
	}

	emailSet := make(map[string]struct{})
	addValidEmail := func(raw string) {
		trimmed := strings.TrimSpace(strings.ToLower(raw))
		if trimmed == "" {
			return
		}
		if parsed, err := mail.ParseAddress(trimmed); err == nil && parsed.Address != "" {
			emailSet[strings.ToLower(parsed.Address)] = struct{}{}
		}
	}

	mode := strings.ToLower(strings.TrimSpace(req.RecipientMode))
	switch mode {
	case "all":
		var dbEmails []string
		if err := db.WithContext(c.Request.Context()).
			Table("pelanggan").
			Where("deleted_at IS NULL AND email IS NOT NULL AND email != ''").
			Distinct("email").
			Pluck("email", &dbEmails).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal mengambil daftar email pelanggan: " + err.Error()})
			return
		}
		for _, e := range dbEmails {
			addValidEmail(e)
		}
	case "selected":
		if len(req.PelangganIDs) == 0 && len(req.CustomEmails) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih minimal satu pelanggan atau masukkan email tujuan"})
			return
		}
		if len(req.PelangganIDs) > 0 {
			var dbEmails []string
			if err := db.WithContext(c.Request.Context()).
				Table("pelanggan").
				Where("id IN ? AND deleted_at IS NULL AND email IS NOT NULL AND email != ''", req.PelangganIDs).
				Distinct("email").
				Pluck("email", &dbEmails).Error; err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal mengambil email pelanggan terpilih: " + err.Error()})
				return
			}
			for _, e := range dbEmails {
				addValidEmail(e)
			}
		}
	case "custom":
		if len(req.CustomEmails) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Masukkan minimal satu alamat email tujuan"})
			return
		}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "recipient_mode harus bernilai all, selected, atau custom"})
		return
	}

	for _, ce := range req.CustomEmails {
		addValidEmail(ce)
	}

	recipients := make([]string, 0, len(emailSet))
	for e := range emailSet {
		recipients = append(recipients, e)
	}
	if len(recipients) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tidak ada alamat email valid yang ditemukan untuk dikirim"})
		return
	}

	bodyHTML := req.Body
	if !req.IsHTML {
		bodyHTML = strings.ReplaceAll(html.EscapeString(strings.TrimSpace(req.Body)), "\n", "<br/>")
	}

	go mailer.SendBulkEmails(
		cfg,
		recipients,
		strings.TrimSpace(req.Subject),
		strings.TrimSpace(req.Title),
		bodyHTML,
		strings.TrimSpace(req.CTALabel),
		strings.TrimSpace(req.CTAURL),
	)

	c.JSON(http.StatusOK, gin.H{
		"message":         fmt.Sprintf("Email sedang dikirim ke %d penerima dari %s", len(recipients), cfg.SMTPUser),
		"recipient_count": len(recipients),
	})
}

func (h *SystemHandler) GetSetting(c *gin.Context) {
	key := c.Param("key")
	val, err := h.usecase.GetSetting(c.Request.Context(), key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"key": key, "value": val}})
}

type SetSettingRequest struct {
	Key   string `json:"key" binding:"required"`
	Value string `json:"value" binding:"required"`
}

func (h *SystemHandler) SetSetting(c *gin.Context) {
	var req SetSettingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}

	err := h.usecase.SetSetting(c.Request.Context(), req.Key, req.Value)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Setting saved successfully"})
}

func (h *SystemHandler) GetSKAll(c *gin.Context) {
	sk, err := h.usecase.FetchSKAll(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": sk})
}

func (h *SystemHandler) GetSKByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID format"})
		return
	}

	sk, err := h.usecase.GetSKByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": sk})
}

func (h *SystemHandler) CreateSK(c *gin.Context) {
	var sk domain.SyaratKetentuan
	if err := c.ShouldBindJSON(&sk); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}

	if err := h.usecase.CreateSK(c.Request.Context(), &sk); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"data": sk})
}

func (h *SystemHandler) UpdateSK(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID format"})
		return
	}

	var sk domain.SyaratKetentuan
	if err := c.ShouldBindJSON(&sk); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}

	if err := h.usecase.UpdateSK(c.Request.Context(), id, &sk); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": sk})
}

func (h *SystemHandler) DeleteSK(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID format"})
		return
	}

	if err := h.usecase.DeleteSK(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Terms and conditions deleted successfully"})
}

func (h *SystemHandler) GetActivityLogs(c *gin.Context) {
	// Parse skip & limit (compat with skip/limit pagination)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	offset, _ := strconv.Atoi(c.DefaultQuery("skip", "0"))

	// If page/page_size are supplied instead
	if pageStr := c.Query("page"); pageStr != "" {
		page, _ := strconv.Atoi(pageStr)
		if page < 1 {
			page = 1
		}
		pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "10"))
		if pageSize < 1 {
			pageSize = 10
		}
		offset = (page - 1) * pageSize
		limit = pageSize
	}

	search := c.Query("search")
	action := c.Query("action")
	dateFrom := c.Query("date_from")
	dateTo := c.Query("date_to")

	var userID *uint64
	if userIDStr := c.Query("user_id"); userIDStr != "" {
		if id, err := strconv.ParseUint(userIDStr, 10, 64); err == nil {
			userID = &id
		}
	}

	filters := domain.ActivityLogFilters{
		Limit:    limit,
		Offset:   offset,
		Search:   search,
		UserID:   userID,
		Action:   action,
		DateFrom: dateFrom,
		DateTo:   dateTo,
	}

	logs, total, err := h.usecase.FetchActivityLogs(c.Request.Context(), filters)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  logs,
		"items": logs,
		"total": total,
		"meta": gin.H{
			"total":  total,
			"offset": offset,
			"limit":  limit,
		},
	})
}

func (h *SystemHandler) GetSystemLogs(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "15"))
	offset, _ := strconv.Atoi(c.DefaultQuery("skip", "0"))

	if pageStr := c.Query("page"); pageStr != "" {
		page, _ := strconv.Atoi(pageStr)
		if page < 1 {
			page = 1
		}
		pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "15"))
		if pageSize < 1 {
			pageSize = 15
		}
		offset = (page - 1) * pageSize
		limit = pageSize
	}

	search := c.Query("search")
	level := c.Query("level")
	dateFrom := c.Query("date_from")
	dateTo := c.Query("date_to")

	filters := domain.SystemLogFilters{
		Limit:    limit,
		Offset:   offset,
		Search:   search,
		Level:    level,
		DateFrom: dateFrom,
		DateTo:   dateTo,
	}

	logs, total, err := h.usecase.FetchSystemLogs(c.Request.Context(), filters)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":  logs,
		"items": logs,
		"total": total,
		"meta": gin.H{
			"total":  total,
			"offset": offset,
			"limit":  limit,
		},
	})
}

func (h *SystemHandler) GetSchedulerStatus(c *gin.Context) {
	enabled := h.schedulerMgr.IsGlobalEnabled(c.Request.Context())
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"enabled": enabled}})
}

type ToggleSchedulerRequest struct {
	Enabled bool `json:"enabled"`
}

func (h *SystemHandler) ToggleScheduler(c *gin.Context) {
	var req ToggleSchedulerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}

	err := h.schedulerMgr.ToggleGlobal(c.Request.Context(), req.Enabled)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	status := "enabled"
	if !req.Enabled {
		status = "disabled"
	}

	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("Scheduler globally %s", status)})
}

func (h *SystemHandler) GetSchedulerJobs(c *gin.Context) {
	jobs := h.schedulerMgr.GetJobsStatus(c.Request.Context())
	c.JSON(http.StatusOK, gin.H{"data": jobs})
}

type UpdateJobRequest struct {
	Schedule string `json:"schedule" binding:"required"`
	Enabled  bool   `json:"enabled"`
}

func (h *SystemHandler) UpdateSchedulerJob(c *gin.Context) {
	key := c.Param("job_key")
	var req UpdateJobRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}

	err := h.schedulerMgr.UpdateJob(c.Request.Context(), key, req.Schedule, req.Enabled)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Scheduler job updated successfully"})
}

func (h *SystemHandler) RunSchedulerJob(c *gin.Context) {
	key := c.Param("job_key")
	err := h.schedulerMgr.RunJobNow(c.Request.Context(), key)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("Job %s triggered successfully in the background", key)})
}
