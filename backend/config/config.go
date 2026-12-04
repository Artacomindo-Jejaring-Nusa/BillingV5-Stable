package config

import (
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Environment                     string
	DatabaseURL                     string
	DBSlaveURL                      string
	XenditCallbackTokenArtacomindo  string
	XenditCallbackTokenJelantik     string
	SecretKey                       string
	Algorithm                       string
	AccessTokenExpireMinutes        int
	XenditApiKeyJakinet             string
	XenditApiKeyJelantik            string
	XenditApiUrl                    string
	XenditInvoiceDurationDays       int
	EncryptionKey                   string
	AlibabaCloudApiKey              string
	WatzapApiKey                    string
	WatzapNumberKey                 string
	WatzapAccessToken               string
	QontakClientID                  string
	QontakClientSecret              string
	QontakIntegrationIDJakinet      string
	QontakIntegrationIDJelantik     string
	QontakTemplateIDInvoice         string
	QontakTemplateIDInvoiceJakinet  string
	QontakTemplateIDInvoiceJelantik string
	QontakBroadcastEnabled          bool
	Menus                           []string
	DashboardWidgets                []string
	SystemFeatures                  []string
	DashboardWidgetPermissions      map[string][]string
	SchedulerEnabled                bool
	ZteOltApiURL                    string
	ZteOltApiKey                    string
	AIRouterURL                     string
	AIRouterKey                     string
	AIRouterModel                   string
	AIRouterEnabled                 bool
	AIProvider                      string
	MLLocalURL                      string
	FirebaseCredentialsPath         string
	SMTPHost                        string
	SMTPPort                        int
	SMTPUser                        string
	SMTPPassword                    string
	SMTPFromName                    string
}

var GlobalConfig *Config

func LoadConfig() *Config {
	// Try loading .env file from various paths
	wd, err := os.Getwd()
	if err == nil {
		envPaths := []string{
			filepath.Join(wd, ".env"),
			filepath.Join(wd, "..", ".env"),
			filepath.Join(wd, "config", ".env"),
		}
		for _, path := range envPaths {
			if _, err := os.Stat(path); err == nil {
				_ = godotenv.Load(path)
				break
			}
		}
	}

	GlobalConfig = &Config{
		Environment:                     getEnv("ENVIRONMENT", "development"),
		DatabaseURL:                     getEnv("DATABASE_URL", ""),
		DBSlaveURL:                      getEnv("DB_SLAVE_URL", ""),
		XenditCallbackTokenArtacomindo:  getEnv("XENDIT_CALLBACK_TOKEN_ARTACOMINDO", "default_callback_token_artacom"),
		XenditCallbackTokenJelantik:     getEnv("XENDIT_CALLBACK_TOKEN_JELANTIK", "default_callback_token_jelantik"),
		SecretKey:                       getEnv("SECRET_KEY", "default_secret_key_change_in_production"),
		Algorithm:                       getEnv("ALGORITHM", "HS256"),
		AccessTokenExpireMinutes:        getEnvAsInt("ACCESS_TOKEN_EXPIRE_MINUTES", 120),
		XenditApiKeyJakinet:             getEnv("XENDIT_API_KEY_JAKINET", ""),
		XenditApiKeyJelantik:            getEnv("XENDIT_API_KEY_JELANTIK", ""),
		XenditApiUrl:                    getEnv("XENDIT_API_URL", "https://api.xendit.co/v2/invoices"),
		XenditInvoiceDurationDays:       getEnvAsInt("XENDIT_INVOICE_DURATION_DAYS", 28),
		EncryptionKey:                   getEnv("ENCRYPTION_KEY", "default_encryption_key_change_in_production"),
		AlibabaCloudApiKey:              getEnv("ALIBABA_CLOUD_API_KEY", ""),
		WatzapApiKey:                    getEnv("WATZAP_API_KEY", ""),
		WatzapNumberKey:                 getEnv("WATZAP_NUMBER_KEY", ""),
		WatzapAccessToken:               getEnv("WATZAP_ACCESS_TOKEN", ""),
		QontakClientID:                  getEnv("QONTAK_CLIENT_ID", ""),
		QontakClientSecret:              getEnv("QONTAK_CLIENT_SECRET", ""),
		QontakIntegrationIDJakinet:     getEnv("QONTAK_INTEGRATION_ID_JAKINET", ""),
		QontakIntegrationIDJelantik:    getEnv("QONTAK_INTEGRATION_ID_JELANTIK", ""),
		QontakTemplateIDInvoice:         getEnv("QONTAK_TEMPLATE_ID_INVOICE", ""),
		QontakTemplateIDInvoiceJakinet:  getEnv("QONTAK_TEMPLATE_ID_INVOICE_JAKINET", ""),
		QontakTemplateIDInvoiceJelantik: getEnv("QONTAK_TEMPLATE_ID_INVOICE_JELANTIK", ""),
		QontakBroadcastEnabled:          getEnvAsBool("QONTAK_BROADCAST_ENABLED", false),
		SchedulerEnabled:                getEnv("SCHEDULER_ENABLED", "true") == "true",
		ZteOltApiURL:                    getEnv("ZTE_OLT_API_URL", "http://localhost:8081"),
		ZteOltApiKey:                    getEnv("ZTE_OLT_API_KEY", ""),
		AIRouterURL:                     getEnv("AI_ROUTER_URL", "https://ai.ajnusa.com/v1"),
		AIRouterKey:                     getEnv("AI_ROUTER_KEY", ""),
		AIRouterModel:                   getEnv("AI_ROUTER_MODEL", "cf/@cf/meta/llama-3.3-70b-instruct-fp8-fast"),
		AIRouterEnabled:                 getEnvAsBool("AI_ROUTER_ENABLED", true),
		AIProvider:                      getEnv("AI_PROVIDER", "9router"),
		MLLocalURL:                      getEnv("ML_LOCAL_URL", "http://127.0.0.1:8001"),
		FirebaseCredentialsPath:         getEnv("FIREBASE_CREDENTIALS_PATH", "config/firebase-service-account.json"),
		SMTPHost:                        getEnv("SMTP_HOST", "mail.ajnusa.com"),
		SMTPPort:                        getEnvAsInt("SMTP_PORT", 465),
		SMTPUser:                        getEnv("SMTP_USER", "no-reply@ajnusa.com"),
		SMTPPassword:                    getEnv("SMTP_PASSWORD", ""),
		SMTPFromName:                    getEnv("SMTP_FROM_NAME", "Portal Ajnusa"),
		
		Menus: []string{
			"Dashboard", "Pelanggan", "Langganan", "Teknis", "Paket", "Invoices", "Reports",
			"Servers", "Users", "Roles", "Permissions", "SK", "Simulasi", "Inventory",
			"Dashboard_Pelanggan", "Activity_Log", "OLT", "ODP", "Trouble_Tickets", "Diskon", "AI_Analytics",
		},
		DashboardWidgets: []string{
			"pendapatan_bulanan", "statistik_pelanggan", "statistik_server", "pelanggan_per_lokasi",
			"pelanggan_per_paket", "tren_pertumbuhan", "invoice_bulanan", "status_langganan",
			"alamat_aktif", "invoice_generation_monitor", "future_invoice_projection",
			"pelanggan_statistik_utama", "pelanggan_pendapatan_jakinet", "pelanggan_distribusi_chart",
			"pelanggan_pertumbuhan_chart", "pelanggan_status_overview_chart", "pelanggan_metrik_cepat",
			"pelanggan_tren_pendapatan_chart",
		},
		SystemFeatures: []string{
			"settings", "uploads", "traffic_monitoring",
		},
		DashboardWidgetPermissions: map[string][]string{
			"pendapatan_bulanan":          {"superadmin", "admin", "manager", "finance"},
			"invoice_bulanan":             {"superadmin", "admin", "manager", "finance"},
			"invoice_generation_monitor":  {"superadmin", "admin", "manager", "finance"},
			"future_invoice_projection":   {"superadmin", "admin", "manager", "finance"},
			"statistik_server":            {"superadmin", "admin", "noc"},
			"statistik_pelanggan":         {"superadmin", "admin", "manager", "staff", "teknisi", "noc", "finance", "bos gudang"},
			"pelanggan_per_lokasi":        {"superadmin", "admin", "manager", "staff", "teknisi", "noc", "finance", "bos gudang"},
			"pelanggan_per_paket":         {"superadmin", "admin", "manager", "staff", "teknisi", "noc", "finance", "bos gudang"},
			"tren_pertumbuhan":            {"superadmin", "admin", "manager", "finance"},
			"status_langganan":            {"superadmin", "admin", "manager", "staff", "teknisi", "noc", "finance", "bos gudang"},
			"alamat_aktif":                {"superadmin", "admin", "manager", "staff", "teknisi", "noc", "finance", "bos gudang"},
			"pelanggan_statistik_utama":   {"superadmin", "admin", "manager", "staff", "teknisi", "noc", "finance", "bos gudang", "viewer"},
			"pelanggan_pendapatan_jakinet":{"superadmin", "admin", "manager", "staff", "finance"},
			"pelanggan_distribusi_chart":  {"superadmin", "admin", "manager", "staff", "teknisi", "noc", "finance", "bos gudang", "viewer"},
			"pelanggan_pertumbuhan_chart": {"superadmin", "admin", "manager", "staff", "teknisi", "noc", "finance", "bos gudang", "viewer"},
			"pelanggan_status_overview_chart": {"superadmin", "admin", "manager", "staff", "teknisi", "noc", "finance", "bos gudang", "viewer"},
			"pelanggan_metrik_cepat":      {"superadmin", "admin", "manager", "staff", "teknisi", "noc", "finance", "bos gudang"},
			"pelanggan_tren_pendapatan_chart": {"superadmin", "admin", "manager", "staff", "finance"},
		},
	}

	if GlobalConfig.DatabaseURL == "" {
		log.Println("⚠️  DatabaseURL is not configured in environment variables or .env!")
	}

	return GlobalConfig
}

func getEnv(key, defaultVal string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultVal
}

func getEnvAsInt(key string, defaultVal int) int {
	valueStr := getEnv(key, "")
	if value, err := strconv.Atoi(valueStr); err == nil {
		return value
	}
	return defaultVal
}

func getEnvAsBool(key string, defaultVal bool) bool {
	valueStr := getEnv(key, "")
	if valueStr == "" {
		return defaultVal
	}
	if val, err := strconv.ParseBool(valueStr); err == nil {
		return val
	}
	return defaultVal
}

func (c *Config) XENDIT_API_KEYS() map[string]string {
	return map[string]string{
		"JAKINET":  c.XenditApiKeyJakinet,
		"JELANTIK": c.XenditApiKeyJelantik,
		"ajn-01":   c.XenditApiKeyJakinet,
		"ajn-02":   c.XenditApiKeyJelantik,
		"ajn-03":   c.XenditApiKeyJakinet,
	}
}

func (c *Config) XENDIT_CALLBACK_TOKENS() map[string]string {
	return map[string]string{
		"ARTACOMINDO": c.XenditCallbackTokenArtacomindo,
		"JELANTIK":    c.XenditCallbackTokenJelantik,
	}
}

func (c *Config) GetXenditApiKey(keyName, idBrand, brandName string) string {
	k := strings.ToUpper(strings.TrimSpace(keyName))
	b := strings.ToUpper(strings.TrimSpace(brandName))
	id := strings.ToLower(strings.TrimSpace(idBrand))

	// 1. Explicitly Jelantik only if it is NOT Nagrak
	if (k == "JELANTIK" || id == "ajn-02" || b == "JELANTIK") && !strings.Contains(b, "NAGRAK") && !strings.Contains(k, "NAGRAK") {
		return c.XenditApiKeyJelantik
	}

	// 2. Artacomindo / Jakinet / Jelantik Nagrak / ajn-01 / ajn-03 / AJN
	if strings.Contains(k, "JAKINET") || strings.Contains(k, "ARTACOMINDO") || strings.Contains(k, "AJN") ||
		strings.Contains(b, "JAKINET") || strings.Contains(b, "ARTACOMINDO") || strings.Contains(b, "NAGRAK") ||
		id == "ajn-01" || id == "ajn-03" {
		return c.XenditApiKeyJakinet
	}

	// 3. Check XENDIT_API_KEYS map
	if key, ok := c.XENDIT_API_KEYS()[k]; ok && key != "" {
		return key
	}
	if key, ok := c.XENDIT_API_KEYS()[id]; ok && key != "" {
		return key
	}

	// Fallback: if brand contains JELANTIK without NAGRAK -> Jelantik, otherwise Jakinet (Artacomindo)
	if strings.Contains(b, "JELANTIK") && !strings.Contains(b, "NAGRAK") {
		return c.XenditApiKeyJelantik
	}
	return c.XenditApiKeyJakinet
}

func (c *Config) GetQontakIntegrationID(brandOrKey string) string {
	brand := strings.ToUpper(strings.TrimSpace(brandOrKey))
	if strings.Contains(brand, "JAKINET") {
		return c.QontakIntegrationIDJakinet
	}
	// Brand JELANTIK and JELANTIK NAGRAK both map to Jelantik Integration ID
	return c.QontakIntegrationIDJelantik
}

func (c *Config) GetQontakTemplateID(brandOrKey string) string {
	brand := strings.ToUpper(strings.TrimSpace(brandOrKey))
	if strings.Contains(brand, "JAKINET") {
		if c.QontakTemplateIDInvoiceJakinet != "" {
			return c.QontakTemplateIDInvoiceJakinet
		}
	} else {
		if c.QontakTemplateIDInvoiceJelantik != "" {
			return c.QontakTemplateIDInvoiceJelantik
		}
	}
	return c.QontakTemplateIDInvoice
}

func (c *Config) CanAccessWidget(widgetName string, userRole string) bool {
	originalRole := userRole
	userRole = strings.ToLower(strings.TrimSpace(userRole))
	log.Printf("[CONFIG DEBUG] Widget: '%s', Role: '%s' (Original: '%s')", widgetName, userRole, originalRole)
	
	if userRole == "admin" || userRole == "superadmin" {
		log.Printf("[CONFIG DEBUG] Access GRANTED for '%s' to '%s' (Admin bypass)", widgetName, userRole)
		return true
	}

	if allowedRoles, exists := c.DashboardWidgetPermissions[widgetName]; exists {
		for _, role := range allowedRoles {
			if strings.ToLower(strings.TrimSpace(role)) == userRole {
				log.Printf("[CONFIG DEBUG] Access GRANTED for '%s' to '%s' (List match)", widgetName, userRole)
				return true
			}
		}
		log.Printf("[CONFIG DEBUG] Access DENIED for '%s' to '%s' (Not in: %v)", widgetName, userRole, allowedRoles)
		return false
	}
	return false
}

func (c *Config) GetUserWidgets(userRole string) []string {
	var result []string
	for _, w := range c.DashboardWidgets {
		if c.CanAccessWidget(w, userRole) {
			result = append(result, w)
		}
	}
	return result
}

