package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"billing-backend/config"
	httpDelivery "billing-backend/internal/delivery/http"
	"billing-backend/internal/domain"
	"billing-backend/internal/middleware"
	"billing-backend/internal/repository"
	"billing-backend/internal/scheduler"
	"billing-backend/internal/service"
	"billing-backend/internal/usecase"
	"billing-backend/internal/websocket"
	"billing-backend/pkg/database"
	"billing-backend/pkg/hsgqclient"
	"billing-backend/pkg/logger"
	"billing-backend/pkg/telemetry"
	"billing-backend/pkg/utils"
	"billing-backend/pkg/zteclient"
	"billing-backend/pkg/ztetelnet"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
	"strings"
)

func main() {
	// 0. Initialize OpenTelemetry Tracer
	shutdownTracer := telemetry.InitTracer("billing-backend")
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = shutdownTracer(ctx)
	}()
	// 0. Print Banner
	logger.PrintBanner()

	// 1. Load Configurations
	cfg := config.LoadConfig()

	// Set Gin mode dynamically based on ENVIRONMENT setting (case-insensitive)
	envMode := strings.ToLower(strings.TrimSpace(cfg.Environment))
	if envMode == "production" || envMode == "release" || envMode == "prod" {
		gin.SetMode(gin.ReleaseMode)
	}
	log.Printf("[System] Starting server in Environment: '%s' (Gin Mode: %s)", cfg.Environment, gin.Mode())

	// 2. Initialize Fernet Encryption Service
	err := utils.InitEncryptionService(cfg.EncryptionKey)
	if err != nil {
		log.Fatalf("Failed to initialize encryption service: %v", err)
	}

	// 3. Initialize Database Connection
	db, err := database.InitDatabase(cfg)
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	// 3.1. Ensure core system tables and columns exist immediately
	// This fixes errors where GORM expects certain columns but legacy dump doesn't have them
	db.Exec("CREATE TABLE IF NOT EXISTS system_logs (id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY, timestamp DATETIME(6), level VARCHAR(50), message TEXT);")
	db.Exec("ALTER TABLE action_taken MODIFY COLUMN action_description TEXT NULL;")

	// Auto-heal subscriptions where payment transitioned them to 'Otomatis' but harga_awal was stuck at prorate price or untaxed price
	db.Exec(`UPDATE langganan l
		JOIN paket_layanan p ON l.paket_layanan_id = p.id
		LEFT JOIN pelanggan c ON l.pelanggan_id = c.id
		LEFT JOIN harga_layanan h ON c.id_brand = h.id_brand
		SET l.harga_awal = ROUND(p.harga * (1.0 + COALESCE(h.pajak, 0) / 100.0))
		WHERE l.metode_pembayaran = 'Otomatis'
		  AND l.status != 'Berhenti'
		  AND (l.harga_awal IS NULL OR l.harga_awal < ROUND(p.harga * (1.0 + COALESCE(h.pajak, 0) / 100.0)));`)

	ensureColumn := func(tableName, columnName, columnSpec string) {
		var columnCount int
		err := db.Raw("SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?", tableName, columnName).Scan(&columnCount).Error
		if err == nil && columnCount == 0 {
			log.Printf("[DB FIX] Adding missing '%s' column to '%s' table...", columnName, tableName)
			db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s;", tableName, columnName, columnSpec))
		}
	}

	ensureColumn("trouble_ticket", "pending_start", "DATETIME NULL DEFAULT NULL")
	ensureColumn("trouble_ticket", "total_pending_minutes", "INT NOT NULL DEFAULT 0")
	ensureColumn("trouble_ticket", "downtime_start", "DATETIME NULL DEFAULT NULL")
	ensureColumn("trouble_ticket", "downtime_end", "DATETIME NULL DEFAULT NULL")
	ensureColumn("trouble_ticket", "total_downtime_minutes", "INT NULL DEFAULT NULL")
	ensureColumn("trouble_ticket", "customer_notified", "TINYINT(1) NOT NULL DEFAULT 0")
	ensureColumn("trouble_ticket", "last_customer_contact", "DATETIME NULL DEFAULT NULL")
	ensureColumn("trouble_ticket", "resolution_notes", "TEXT NULL DEFAULT NULL")
	ensureColumn("trouble_ticket", "resolved_at", "DATETIME NULL DEFAULT NULL")
	ensureColumn("trouble_ticket", "evidence", "TEXT NULL DEFAULT NULL")
	ensureColumn("mikrotik_servers", "latitude", "DOUBLE NULL DEFAULT NULL")
	ensureColumn("mikrotik_servers", "longitude", "DOUBLE NULL DEFAULT NULL")
	ensureColumn("olt", "latitude", "DOUBLE NULL DEFAULT NULL")
	ensureColumn("olt", "longitude", "DOUBLE NULL DEFAULT NULL")
	ensureColumn("pelanggan", "latitude", "DOUBLE NULL DEFAULT NULL")
	ensureColumn("pelanggan", "longitude", "DOUBLE NULL DEFAULT NULL")
	ensureColumn("odp", "odc_id", "BIGINT UNSIGNED NULL DEFAULT NULL")

	ensureColumn("action_taken", "action_description", "TEXT NULL DEFAULT NULL")
	ensureColumn("action_taken", "summary_problem", "TEXT NULL DEFAULT NULL")
	ensureColumn("action_taken", "summary_action", "TEXT NULL DEFAULT NULL")
	ensureColumn("action_taken", "evidence", "TEXT NULL DEFAULT NULL")
	ensureColumn("action_taken", "notes", "TEXT NULL DEFAULT NULL")
	ensureColumn("action_taken", "taken_by", "BIGINT UNSIGNED NULL DEFAULT NULL")

	ensureDeletedAt := func(tableName string) {
		var columnCount int
		// Check if column exists in the current database
		err := db.Raw("SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = 'deleted_at'", tableName).Scan(&columnCount).Error
		if err == nil && columnCount == 0 {
			log.Printf("[DB FIX] Adding missing 'deleted_at' column to '%s' table...", tableName)
			db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN deleted_at DATETIME NULL DEFAULT NULL;", tableName))
			db.Exec(fmt.Sprintf("CREATE INDEX idx_%s_deleted_at ON %s (deleted_at);", tableName, tableName))
		}
	}

	// Tables that use soft delete (gorm.DeletedAt) in the new backend
	ensureDeletedAt("pelanggan")
	ensureDeletedAt("invoices")
	ensureDeletedAt("mikrotik_servers")
	ensureDeletedAt("trouble_ticket")
	ensureDeletedAt("action_taken")
	ensureDeletedAt("inventory_items")
	ensureDeletedAt("users")
	ensureDeletedAt("langganan")
	ensureDeletedAt("odp")
	ensureDeletedAt("odc")
	ensureDeletedAt("olt")
	ensureDeletedAt("diskon")
	ensureDeletedAt("paket_layanan")
	ensureDeletedAt("harga_layanan")
	ensureDeletedAt("syarat_ketentuan")
	ensureDeletedAt("activity_logs")
	ensureDeletedAt("payment_callback_logs")
	ensureDeletedAt("api_keys")
	ensureDeletedAt("user_fcm_tokens")

	ensureIndex := func(table, indexName, cols string) {
		var count int64
		db.Raw("SELECT COUNT(*) FROM INFORMATION_SCHEMA.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = ?", table, indexName).Scan(&count)
		if count == 0 {
			db.Exec(fmt.Sprintf("CREATE INDEX %s ON %s (%s)", indexName, table, cols))
		}
	}
	ensureIndex("invoices", "idx_invoices_deleted_status_harga", "deleted_at, status_invoice, total_harga")
	ensureIndex("invoices", "idx_invoices_pelanggan_deleted_status", "pelanggan_id, deleted_at, status_invoice")
	ensureIndex("pelanggan", "idx_pelanggan_alamat", "alamat(100)")

	// Initialize structured logger
	logger.Init(db)
	logger.Info("Database connection established successfully")

	// 4. Auto Migrate schemas
	// We disable foreign key checks during migration to avoid issues with legacy type mismatches
	db.Exec("SET FOREIGN_KEY_CHECKS = 0;")
	modelsToMigrate := []interface{}{
		&domain.Role{},
		&domain.User{},
		&domain.HargaLayanan{},
		&domain.PaketLayanan{},
		&domain.MikrotikServer{},
		&domain.OLT{},
		&domain.ODC{},
		&domain.ODP{},
		&domain.Pelanggan{},
		&domain.DataTeknis{},
		&domain.Diskon{},
		&domain.Langganan{},
		&domain.PerubahanLayanan{},
		&domain.Invoice{},
		&domain.InvoiceArchive{},
		&domain.PaymentCallbackLog{},
		&domain.TrafficHistory{},
		&domain.ActivityLog{},
		&domain.SystemLog{},
		&domain.SystemSetting{},
		&domain.SyaratKetentuan{},
		&domain.TokenBlacklist{},
		&domain.InventoryItemType{},
		&domain.InventoryStatus{},
		&domain.InventoryItem{},
		&domain.InventoryHistory{},
		&domain.TroubleTicket{},
		&domain.TicketHistory{},
		&domain.ActionTaken{},
		&domain.WhatsAppOutbox{},
		&domain.APIKey{},
		&domain.UserFcmToken{},
		&domain.PelangganFcmToken{},
		&domain.ChatRoom{},
		&domain.ChatMessage{},
		&domain.QuickReplyTemplate{},
	}
	var migrationErrors []error
	for _, model := range modelsToMigrate {
		if err := db.AutoMigrate(model); err != nil {
			logger.Warn("AutoMigration warning for model %T: %v", model, err)
			migrationErrors = append(migrationErrors, err)
		}
	}
	db.Exec("SET FOREIGN_KEY_CHECKS = 1;")
	if len(migrationErrors) > 0 {
		logger.Warn("Database AutoMigration completed with %d warning(s)", len(migrationErrors))
	} else {
		logger.Info("Database AutoMigration completed successfully")
	}

	// Standardize legacy data
	logger.Info("Standardizing legacy data...")
	db.Exec("ALTER TABLE data_teknis MODIFY COLUMN onu_power INT SIGNED NULL;")
	db.Exec("UPDATE invoices SET status_invoice = 'Expired' WHERE status_invoice = 'Kadaluarsa';")
	db.Exec("UPDATE invoices_archive SET status_invoice = 'Expired' WHERE status_invoice = 'Kadaluarsa';")
	db.Exec("UPDATE pelanggan SET email = CONCAT('deleted_', UNIX_TIMESTAMP(), '_', email) WHERE deleted_at IS NOT NULL AND email NOT LIKE 'deleted_%';")
	db.Exec("UPDATE pelanggan SET no_ktp = CONCAT('deleted_', UNIX_TIMESTAMP(), '_', no_ktp) WHERE deleted_at IS NOT NULL AND no_ktp != '' AND no_ktp NOT LIKE 'deleted_%';")

	// Run Database Seeder
	if err := database.Seed(db); err != nil {
		logger.Warn("Seeding warning: %v", err)
	}

	// Initialize WebSocket Hub
	wsHub := websocket.NewHub()
	go wsHub.Run()
	websocket.GlobalHub = wsHub

	// Initialize Redis pub/sub for cross-instance WebSocket notifications
	websocket.InitRedis()

	router := gin.Default()
	router.Use(otelgin.Middleware("billing-backend"))
	router.Use(middleware.Gzip())

	// Set global DB in gin context
	router.Use(func(c *gin.Context) {
		c.Set("db", db)
		c.Next()
	})

	// Set CSP header for iframe embedding in Nextcloud
	router.Use(func(c *gin.Context) {
		c.Header("Content-Security-Policy", "frame-ancestors 'self' https://cloud.jelantik.com;")
		c.Next()
	})

	// 5. Setup Middleware (CORS)
	allowLocalhost := envMode != "production" && envMode != "release" && envMode != "prod"
	websocket.ConfigureOriginPolicy(allowLocalhost)

	router.Use(cors.New(cors.Config{
		AllowOriginFunc: func(origin string) bool {
			return websocket.IsOriginAllowed(origin, allowLocalhost)
		},
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization", "X-API-Key"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))

	staticUploads := router.Group("/static/uploads")
	staticUploads.Use(func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Next()
	})
	staticUploads.Static("/", "./uploads")
	router.StaticFile("/docs/openapi.yaml", "./docs/openapi.yaml")
	router.GET("/", func(c *gin.Context) {
		host := c.Request.Host
		// Only redirect to /docs when accessed via the API docs subdomain
		if host == "jpo-api-docs.jelantik.com" || host == "docs.jelantik.com" || host == "api-docs.jelantik.com" {
			c.Redirect(http.StatusFound, "/docs")
			return
		}
		c.JSON(http.StatusOK, gin.H{"service": "Billing Revaktor API", "version": "5.0.12", "docs": "/docs"})
	})
	router.GET("/docs", func(c *gin.Context) {
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.String(http.StatusOK, `<!doctype html>
<html>
  <head>
    <title>Billing Revaktor API Reference</title>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <style>
      body {
        margin: 0;
      }
    </style>
  </head>
  <body>
    <script id="api-reference" data-url="/docs/openapi.yaml"></script>
    <script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference"></script>
  </body>
</html>`)
	})
	router.GET("/ws/notifications", httpDelivery.HandleWebSocket(cfg))

	// 6. Setup Health Check (with aliases for root, frontend NetworkErrorView /api/health, and api client /api/v1/health)
	healthHandler := func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := database.HealthCheck(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok", "environment": cfg.Environment, "timestamp": time.Now()})
	}
	router.GET("/health", healthHandler)
	router.GET("/api/health", healthHandler)

	// 7. Setup Clean Architecture Layers
	api := router.Group("/api/v1")
	api.Use(middleware.NoCache())
	api.GET("/health", healthHandler)
	authMw := middleware.AuthMiddleware(cfg)

	systemRepo := repository.NewSystemRepository(db)
	systemUsecase := usecase.NewSystemUsecase(systemRepo)

	// User & Auth
	userRepo := repository.NewUserRepository(db)
	tokenBlacklistRepo := repository.NewTokenBlacklistRepository(db)
	userUsecase := usecase.NewUserUsecase(userRepo, tokenBlacklistRepo, systemRepo, cfg)
	httpDelivery.NewUserHandler(api, userUsecase, authMw)

	// Role & Permission
	roleRepo := repository.NewRoleRepository(db)
	permissionRepo := repository.NewPermissionRepository(db)
	roleUsecase := usecase.NewRoleUsecase(roleRepo)
	permissionUsecase := usecase.NewPermissionUsecase(permissionRepo)
	httpDelivery.NewRoleHandler(api, roleUsecase, authMw)
	httpDelivery.NewPermissionHandler(api, permissionUsecase, authMw)

	// API Keys Services
	apiKeyRepo := repository.NewAPIKeyRepository(db)
	apiKeyUsecase := usecase.NewAPIKeyUsecase(apiKeyRepo, roleRepo, systemRepo)
	httpDelivery.NewAPIKeyHandler(api, apiKeyUsecase, authMw)

	// Layanan
	hargaLayananRepo := repository.NewHargaLayananRepository(db)
	paketLayananRepo := repository.NewPaketLayananRepository(db)
	diskonRepo := repository.NewDiskonRepository(db)
	hargaLayananUsecase := usecase.NewHargaLayananUsecase(hargaLayananRepo)
	paketLayananUsecase := usecase.NewPaketLayananUsecase(paketLayananRepo, hargaLayananRepo)
	diskonUsecase := usecase.NewDiskonUsecase(diskonRepo)
	httpDelivery.NewLayananHandler(api, hargaLayananUsecase, paketLayananUsecase, diskonUsecase, authMw)

	// Billing & Subscriptions Repositories
	langgananRepo := repository.NewLanggananRepository(db)

	// Mikrotik
	mikrotikRepo := repository.NewMikrotikRepository(db)
	mikrotikUsecase := usecase.NewMikrotikUsecase(mikrotikRepo)
	httpDelivery.NewMikrotikHandler(api, mikrotikUsecase, authMw)

	// OLT (ZTE SNMP + ZTE Direct Telnet + HSGQ Direct Telnet)
	zteClient := zteclient.NewClient(cfg.ZteOltApiURL, cfg.ZteOltApiKey)
	zteTelnet := ztetelnet.NewClient()
	hsgqClient := hsgqclient.NewClient()
	oltRepo := repository.NewOLTRepository(db)
	oltUsecase := usecase.NewOLTUsecase(oltRepo, zteClient, hsgqClient, zteTelnet)
	httpDelivery.NewOLTHandler(api, oltUsecase, authMw)

	// ODC
	odcRepo := repository.NewODCRepository(db)
	odcUsecase := usecase.NewODCUsecase(odcRepo)
	httpDelivery.NewODCHandler(api, odcUsecase, authMw)

	// ODP
	odpRepo := repository.NewODPRepository(db)
	odpUsecase := usecase.NewODPUsecase(odpRepo)
	httpDelivery.NewODPHandler(api, odpUsecase, authMw)

	// Pelanggan Repository
	pelangganRepo := repository.NewPelangganRepository(db)

	// DataTeknis
	dataTeknisRepo := repository.NewDataTeknisRepository(db)
	dataTeknisUsecase := usecase.NewDataTeknisUsecase(dataTeknisRepo, mikrotikRepo, pelangganRepo, paketLayananRepo, oltRepo, zteClient, hsgqClient, zteTelnet)
	httpDelivery.NewDataTeknisHandler(api, dataTeknisUsecase, authMw)

	// Pelanggan Usecase & Handler (with Data Teknis auto-sync)
	pelangganUsecase := usecase.NewPelangganUsecaseFull(pelangganRepo, systemRepo, langgananRepo, paketLayananRepo, dataTeknisUsecase)
	if err := pelangganUsecase.BackfillCustomerIDs(context.Background()); err != nil {
		logger.Warn("BackfillCustomerIDs warning: %v", err)
	}
	httpDelivery.NewPelangganHandler(api, pelangganUsecase, authMw)

	// Billing
	invoiceRepo := repository.NewInvoiceRepository(db)
	billingUsecase := usecase.NewBillingUsecase(invoiceRepo, langgananRepo, pelangganRepo, paketLayananRepo, hargaLayananRepo, dataTeknisRepo, mikrotikRepo, diskonRepo, systemRepo, cfg)

	// Notification (WhatsApp Outbox)
	notifRepo := repository.NewNotificationRepository(db)
	notifUsecase := usecase.NewNotificationUsecase(notifRepo, systemRepo, cfg)

	// Perubahan Layanan (upgrade/downgrade terjadwal)
	perubahanLayananRepo := repository.NewPerubahanLayananRepository(db)
	perubahanLayananUsecase := usecase.NewPerubahanLayananUsecase(perubahanLayananRepo, langgananRepo, paketLayananRepo, dataTeknisRepo, pelangganRepo, dataTeknisUsecase)
	httpDelivery.NewPerubahanLayananHandler(api, perubahanLayananUsecase, authMw)

	// Scheduler
	schedulerMgr := scheduler.NewSchedulerManager(db, systemUsecase, billingUsecase, notifUsecase)
	httpDelivery.NewBillingHandler(api, billingUsecase, authMw)
	httpDelivery.NewSystemHandler(api, systemUsecase, schedulerMgr, authMw)

	// Inventory
	inventoryRepo := repository.NewInventoryRepository(db)
	inventoryUsecase := usecase.NewInventoryUsecase(inventoryRepo, pelangganRepo, systemRepo)
	httpDelivery.NewInventoryHandler(api, inventoryUsecase, authMw)

	// Trouble Ticket
	troubleTicketRepo := repository.NewTroubleTicketRepository(db)
	troubleTicketUsecase := usecase.NewTroubleTicketUsecase(troubleTicketRepo, systemRepo, userRepo, notifUsecase, cfg)
	httpDelivery.NewTroubleTicketHandler(api, troubleTicketUsecase, authMw)

	// Dashboard
	dashboardRepo := repository.NewDashboardRepository(db)
	dashboardUsecase := usecase.NewDashboardUsecase(dashboardRepo, cfg)
	httpDelivery.NewDashboardHandler(api, dashboardUsecase, userUsecase, authMw)
	httpDelivery.NewDashboardPelangganHandler(api, dashboardRepo, authMw)

	// Notifications
	httpDelivery.NewNotificationHandler(api, authMw)

	// In-App Real-Time Customer Support Chat (WebSocket)
	chatRepo := repository.NewChatRepository(db)
	chatUsecase := usecase.NewChatUsecase(chatRepo)

	// AI Provider: 9Router (LLM Agent) dengan fallback otomatis ke ML Local (FastAPI Chatbot)
	mlSvc := service.NewMLService(cfg)
	var aiSvc service.AIService
	if strings.ToLower(strings.TrimSpace(cfg.AIProvider)) == "9router" {
		aiSvc = service.NewAIServiceWithFallback(cfg, paketLayananRepo, mlSvc)
		log.Println("[AI] Provider: 9Router (LLM Agent) with ML Local Fallback")
	} else {
		aiSvc = mlSvc
		log.Printf("[AI] Provider: ML Local (FastAPI Chatbot) -> %s", cfg.MLLocalURL)
	}

	websocket.GlobalChatHub = websocket.NewChatHub(chatUsecase, aiSvc)
	go websocket.GlobalChatHub.Run()
	httpDelivery.NewChatHandler(api, chatUsecase, troubleTicketUsecase, authMw)

	// Portal Pelanggan High-Performance Lookup
	portalHandler := httpDelivery.NewPortalHandler(db)
	api.GET("/portal/customer/lookup", authMw, portalHandler.CustomerLookup)
	api.POST("/customer/fcm-token", portalHandler.RegisterCustomerFCMToken)
	api.POST("/portal/customer/fcm-token", portalHandler.RegisterCustomerFCMToken)

	// General Uploads
	httpDelivery.NewUploadsHandler(api, authMw)
	api.Static("/static/uploads", "./uploads")

	// 8. Start Cron Scheduler
	if cfg.SchedulerEnabled {
		schedulerMgr.Start(context.Background())
	} else {
		logger.Warn("SchedulerManager: Scheduler is disabled on this instance (SCHEDULER_ENABLED=false)")
	}

	// 9. Start Server
	port := os.Getenv("PORT")
	if port == "" { port = "8000" }

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           router,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No WriteTimeout: WebSocket chat and realtime notifications stay open.
	}

	go func() {
		logger.Info("Server is running on port %s", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("Failed to start server: %v", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	logger.Info("Shutting down server...")
	schedulerMgr.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("Server forced to shutdown: %v", err)
		os.Exit(1)
	}
	logger.Info("Server exiting")
}
