package usecase

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"billing-backend/config"
	"billing-backend/internal/domain"
	"billing-backend/internal/websocket"
	"billing-backend/pkg/database"
	"billing-backend/pkg/fcm"
	"billing-backend/pkg/logger"
	"billing-backend/pkg/mikrotik"
	"billing-backend/pkg/utils"

	"github.com/go-routeros/routeros"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"gorm.io/plugin/dbresolver"
)

type billingUsecase struct {
	invoiceRepo    domain.InvoiceRepository
	langgananRepo  domain.LanggananRepository
	pelangganRepo  domain.PelangganRepository
	paketRepo      domain.PaketLayananRepository
	brandRepo      domain.HargaLayananRepository
	dataTeknisRepo domain.DataTeknisRepository
	mikrotikRepo   domain.MikrotikRepository
	diskonRepo     domain.DiskonRepository
	systemRepo     domain.SystemRepository
	cfg            *config.Config
}

func NewBillingUsecase(
	ir domain.InvoiceRepository,
	lr domain.LanggananRepository,
	pr domain.PelangganRepository,
	pkr domain.PaketLayananRepository,
	br domain.HargaLayananRepository,
	dtr domain.DataTeknisRepository,
	mr domain.MikrotikRepository,
	dr domain.DiskonRepository,
	sr domain.SystemRepository,
	cfg *config.Config,
) domain.BillingUsecase {
	return &billingUsecase{
		invoiceRepo:    ir,
		langgananRepo:  lr,
		pelangganRepo:  pr,
		paketRepo:      pkr,
		brandRepo:      br,
		dataTeknisRepo: dtr,
		mikrotikRepo:   mr,
		diskonRepo:     dr,
		systemRepo:     sr,
		cfg:            cfg,
	}
}

func (u *billingUsecase) logActivity(ctx context.Context, action string, details string) {
	if u.systemRepo == nil {
		return
	}
	log := &domain.ActivityLog{
		UserID:    utils.GetUserIDFromCtx(ctx),
		Action:    action,
		Details:   &details,
		Timestamp: time.Now(),
	}
	_ = u.systemRepo.CreateActivityLog(ctx, log)
}

// --- Invoice Logic ---

func (u *billingUsecase) FetchInvoices(ctx context.Context, page, pageSize int, search, status string, pelangganID *uint64) ([]domain.Invoice, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}
	offset := (page - 1) * pageSize
	invoices, total, err := u.invoiceRepo.GetAll(ctx, pageSize, offset, search, status, pelangganID)
	if err != nil {
		return nil, 0, err
	}
	for i := range invoices {
		if invoices[i].Pelanggan != nil {
			invoices[i].PelangganNama = invoices[i].Pelanggan.Nama
		}
	}
	return invoices, total, nil
}

func (u *billingUsecase) GetInvoice(ctx context.Context, id uint64) (*domain.Invoice, error) {
	inv, err := u.invoiceRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if inv != nil && inv.Pelanggan != nil {
		inv.PelangganNama = inv.Pelanggan.Nama
	}
	return inv, nil
}

func (u *billingUsecase) CreateInvoice(ctx context.Context, invoice *domain.Invoice) error {
	if invoice.InvoiceNumber == "" || invoice.TotalHarga < 0 {
		return errors.New("invalid invoice data")
	}
	pelanggan, err := u.pelangganRepo.GetByID(ctx, invoice.PelangganID)
	if err != nil || pelanggan == nil {
		return errors.New("pelanggan not found")
	}
	if pelanggan.IDBrand == nil || *pelanggan.IDBrand == "" {
		return errors.New("brand not found")
	}
	brand, err := u.brandRepo.GetByID(ctx, *pelanggan.IDBrand)
	if err != nil || brand == nil {
		return errors.New("brand not found")
	}
	pelanggan.HargaLayanan = brand
	var dt *domain.DataTeknis
	if u.dataTeknisRepo != nil {
		dt, _ = u.dataTeknisRepo.GetByPelangganID(ctx, pelanggan.ID)
	}
	if dt == nil {
		return errors.New("data teknis missing")
	}
	invoice.IDPelanggan = dt.IDPelanggan
	invoice.Brand = brand.Brand
	invoice.NoTelp = pelanggan.NoTelp
	invoice.Email = pelanggan.Email
	pajak := invoice.TotalHarga - math.Round(invoice.TotalHarga/(1.0+(brand.Pajak/100.0)))
	noTelpXendit := utils.NormalizePhoneForXendit(pelanggan.NoTelp)
	itemPrefix := "Biaya berlangganan internet"
	if invoice.LanggananID != nil {
		if lang, _ := u.langgananRepo.GetByID(ctx, *invoice.LanggananID); lang != nil {
			if pkt, _ := u.paketRepo.GetByID(ctx, lang.PaketLayananID); pkt != nil && pkt.Kecepatan > 0 {
				itemPrefix = fmt.Sprintf("Biaya berlangganan internet up to %d Mbps", pkt.Kecepatan)
			}
		}
	}
	deskripsi := fmt.Sprintf("%s jatuh tempo pembayaran tanggal %s", itemPrefix, invoice.TglJatuhTempo.Format("02/01/2006"))
	invoice.StatusInvoice = "Belum Bayar"
	invoice.InvoiceType = "manual"
	if err := u.invoiceRepo.Create(ctx, invoice); err != nil {
		u.logSystem(ctx, "ERROR", fmt.Sprintf("CreateInvoice: Gagal menyimpan invoice manual %s ke DB: %v", invoice.InvoiceNumber, err))
		return err
	}

	u.logSystem(ctx, "INFO", fmt.Sprintf("CreateInvoice: User membuat invoice manual %s untuk pelanggan %s (ID: %d) sebesar Rp %.2f (Due: %s)", invoice.InvoiceNumber, pelanggan.Nama, invoice.PelangganID, invoice.TotalHarga, invoice.TglJatuhTempo.Format("2006-01-02")))

	xResp, xErr := u.createXenditInvoice(ctx, invoice, pelanggan, nil, deskripsi, pajak, noTelpXendit)
	if xErr == nil {
		shortURL, _ := xResp["short_url"].(string)
		if shortURL == "" {
			shortURL, _ = xResp["invoice_url"].(string)
		}
		xID, _ := xResp["id"].(string)
		invoice.PaymentLink = &shortURL
		invoice.XenditID = &xID
		invoice.XenditStatus = "pending"

		u.logSystem(ctx, "INFO", fmt.Sprintf("CreateInvoice: Invoice manual %s berhasil dibuat dengan Payment Link: %s (Xendit ID: %s)", invoice.InvoiceNumber, shortURL, xID))

		if shortURL != "" {
			go u.sendQontakInvoiceBroadcast(context.Background(), pelanggan, invoice, shortURL)
		}
		go u.sendCustomerInvoicePush(invoice, *pelanggan)
	} else {
		u.logSystem(ctx, "ERROR", fmt.Sprintf("CreateInvoice: Gagal membuat Xendit invoice untuk pelanggan %s (ID: %d): %v", pelanggan.Nama, invoice.PelangganID, xErr))
		errMsg := xErr.Error()
		invoice.XenditStatus = "failed"
		invoice.XenditErrorMessage = &errMsg
	}

	err = u.invoiceRepo.Update(ctx, invoice)
	if err == nil {
		u.logActivity(ctx, "Create Invoice", fmt.Sprintf("Created invoice: %s for Pelanggan ID %d", invoice.InvoiceNumber, invoice.PelangganID))
		websocket.InvalidateDashboardCache(ctx)
	}
	return err
}

func getIndonesianMonthName(m time.Month) string {
	months := map[time.Month]string{
		time.January:   "Januari",
		time.February:  "Februari",
		time.March:     "Maret",
		time.April:     "April",
		time.May:       "Mei",
		time.June:      "Juni",
		time.July:      "Juli",
		time.August:    "Agustus",
		time.September: "September",
		time.October:   "Oktober",
		time.November:  "November",
		time.December:  "Desember",
	}
	if name, ok := months[m]; ok {
		return name
	}
	return m.String()
}

func formatIndonesianDate(t time.Time) string {
	return fmt.Sprintf("%02d %s %d", t.Day(), getIndonesianMonthName(t.Month()), t.Year())
}

func (u *billingUsecase) sendQontakInvoiceBroadcast(ctx context.Context, pelanggan *domain.Pelanggan, invoice *domain.Invoice, paymentLink string) {
	if u.cfg == nil || pelanggan == nil || invoice == nil || paymentLink == "" {
		return
	}

	if !u.cfg.QontakBroadcastEnabled {
		logger.Info("Mekari Qontak WA broadcast is disabled (QONTAK_BROADCAST_ENABLED=false), skipping broadcast for invoice %s", invoice.InvoiceNumber)
		return
	}

	brandName := "JELANTIK"
	if pelanggan.HargaLayanan != nil && strings.Contains(strings.ToUpper(pelanggan.HargaLayanan.XenditKeyName), "JAKINET") {
		brandName = "JAKINET"
	} else if strings.Contains(strings.ToUpper(invoice.Brand), "JAKINET") {
		brandName = "JAKINET"
	}

	integrationID := u.cfg.GetQontakIntegrationID(brandName)
	templateID := u.cfg.GetQontakTemplateID(brandName)

	if u.cfg.QontakClientID == "" || u.cfg.QontakClientSecret == "" || integrationID == "" || templateID == "" {
		logger.Warn("Mekari Qontak credentials/template not configured, skipping WA broadcast for invoice %s", invoice.InvoiceNumber)
		return
	}

	client := utils.NewMekariQontakClient(u.cfg.QontakClientID, u.cfg.QontakClientSecret, integrationID)

	alamat := pelanggan.Alamat
	if alamat == "" {
		alamat = "-"
	}

	// Use invoice due date to represent the billing month & year in Indonesian
	periode := fmt.Sprintf("%s %d", getIndonesianMonthName(invoice.TglJatuhTempo.Month()), invoice.TglJatuhTempo.Year())
	totalAmount := fmt.Sprintf("Rp %.0f", invoice.TotalHarga)
	dueDate := formatIndonesianDate(invoice.TglJatuhTempo)

	payload := utils.DirectBroadcastPayload{
		ToName:               pelanggan.Nama,
		ToNumber:             pelanggan.NoTelp,
		MessageTemplateID:    templateID,
		ChannelIntegrationID: integrationID,
		Language:             utils.QontakLanguage{Code: "id"},
		Parameters: utils.QontakParameters{
			Body: []utils.QontakParamBody{
				{Key: "1", Value: "nama", ValueText: pelanggan.Nama},
				{Key: "2", Value: "alamat", ValueText: alamat},
				{Key: "3", Value: "periode", ValueText: periode},
				{Key: "4", Value: "jumlah_tagihan", ValueText: totalAmount},
				{Key: "5", Value: "jatuh_tempo", ValueText: dueDate},
				{Key: "6", Value: "link_pembayaran", ValueText: paymentLink},
			},
		},
	}

	resp, err := client.SendDirectBroadcast(payload)
	if err != nil {
		logger.Error("Mekari Qontak WA broadcast failed for invoice %s: %v", invoice.InvoiceNumber, err)
		u.logSystem(ctx, "ERROR", fmt.Sprintf("Qontak WA broadcast failed for invoice %s: %v", invoice.InvoiceNumber, err))
		return
	}

	logger.Info("Mekari Qontak WA broadcast successfully sent for invoice %s (Status: %s)", invoice.InvoiceNumber, resp.Status)
}

func (u *billingUsecase) UpdateInvoiceStatus(ctx context.Context, id uint64, status string) error {
	invoice, err := u.invoiceRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	oldStatus := invoice.StatusInvoice
	if status == "Lunas" && oldStatus != "Lunas" {
		paidAmount := invoice.TotalHarga
		if invoice.PaidAmount != nil && *invoice.PaidAmount > 0 {
			paidAmount = *invoice.PaidAmount
		}
		paidAt := time.Now()
		if invoice.PaidAt != nil && !invoice.PaidAt.IsZero() {
			paidAt = *invoice.PaidAt
		}
		return u.processSuccessfulPayment(ctx, invoice, paidAmount, paidAt)
	}

	invoice.StatusInvoice = status
	err = u.invoiceRepo.Update(ctx, invoice)
	if err == nil {
		u.logActivity(ctx, "Update Invoice Status", fmt.Sprintf("Updated invoice %s status from %s to %s", invoice.InvoiceNumber, oldStatus, status))
		websocket.InvalidateDashboardCache(ctx)
	}
	return err
}

func (u *billingUsecase) MarkInvoiceAsPaid(ctx context.Context, id uint64, paymentMethod string) error {
	invoice, err := u.invoiceRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if invoice == nil {
		return errors.New("invoice tidak ditemukan")
	}

	if invoice.StatusInvoice == "Lunas" {
		return errors.New("invoice sudah berstatus Lunas")
	}

	if paymentMethod != "" {
		invoice.MetodePembayaran = &paymentMethod
	} else if invoice.MetodePembayaran == nil || *invoice.MetodePembayaran == "" {
		defaultMethod := "Cash"
		invoice.MetodePembayaran = &defaultMethod
	}

	paidAmount := invoice.TotalHarga
	if invoice.PaidAmount != nil && *invoice.PaidAmount > 0 {
		paidAmount = *invoice.PaidAmount
	}
	paidAt := time.Now()
	if invoice.PaidAt != nil && !invoice.PaidAt.IsZero() {
		paidAt = *invoice.PaidAt
	}

	// Auto-expire di Xendit jika ada tagihan aktif agar tidak terjadi double pay oleh pelanggan
	go func(inv *domain.Invoice, pel *domain.Pelanggan) {
		bgCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = u.expireXenditInvoice(bgCtx, inv, pel)
	}(invoice, invoice.Pelanggan)

	if err := u.processSuccessfulPayment(ctx, invoice, paidAmount, paidAt); err != nil {
		return err
	}

	methodStr := "Cash"
	if invoice.MetodePembayaran != nil {
		methodStr = *invoice.MetodePembayaran
	}
	u.logActivity(ctx, "Mark Invoice As Paid", fmt.Sprintf("Invoice %s ditandai lunas manual via %s", invoice.InvoiceNumber, methodStr))
	websocket.InvalidateDashboardCache(ctx)
	return nil
}

func (u *billingUsecase) GetInvoiceSummary(ctx context.Context) (*domain.InvoiceSummaryStats, error) {
	return u.invoiceRepo.GetInvoiceSummary(ctx)
}

// --- Langganan Logic ---

func (u *billingUsecase) FetchLangganan(ctx context.Context, page, pageSize int, filters domain.LanggananFilterParams) ([]domain.Langganan, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}
	offset := (page - 1) * pageSize
	return u.langgananRepo.GetAll(ctx, pageSize, offset, filters)
}

func (u *billingUsecase) GetNewUserLangganans(ctx context.Context) ([]domain.Langganan, error) {
	return u.langgananRepo.GetNewUserLangganans(ctx)
}

func (u *billingUsecase) GetActivePelangganIDs(ctx context.Context) ([]uint64, error) {
	return u.langgananRepo.GetActivePelangganIDs(ctx)
}

func (u *billingUsecase) GetLangganan(ctx context.Context, id uint64) (*domain.Langganan, error) {
	return u.langgananRepo.GetByID(ctx, id)
}

func (u *billingUsecase) GetDiscountedPrice(ctx context.Context, cluster string, originalPrice float64) float64 {
	c := strings.TrimSpace(cluster)
	if c == "" {
		return originalPrice
	}
	today := time.Now()
	d, err := u.diskonRepo.GetActiveForCluster(ctx, c, today)
	if err != nil || d == nil {
		return originalPrice
	}
	return originalPrice - math.Floor((originalPrice*d.PersentaseDiskon/100.0)+0.5)
}

func (u *billingUsecase) applyInvoiceDiscount(ctx context.Context, inv *domain.Invoice, method, cluster string, checkDate time.Time) {
	originalPrice := inv.TotalHarga
	// Prorate already includes any next-month discount in its stored price.
	if method != "Prorate" && u.diskonRepo != nil {
		discountedPrice := u.GetDiscountedPrice(ctx, cluster, originalPrice)
		if discountedPrice < originalPrice {
			inv.TotalHarga = discountedPrice
			activeDiscount, _ := u.diskonRepo.GetActiveForCluster(ctx, strings.TrimSpace(cluster), checkDate)
			if activeDiscount != nil {
				inv.DiskonID = &activeDiscount.ID
				pVal := activeDiscount.PersentaseDiskon
				inv.DiskonPersen = &pVal
				dAmount := math.Floor((originalPrice * pVal / 100.0) + 0.5)
				inv.DiskonAmount = &dAmount
				inv.HargaSebelumDiskon = &originalPrice
			}
		}
	}
	inv.TotalHarga = math.Round(inv.TotalHarga)
}

func (u *billingUsecase) GenerateManualInvoice(ctx context.Context, langgananID uint64) (*domain.Invoice, error) {
	langganan, err := u.langgananRepo.GetByID(ctx, langgananID)
	if err != nil || langganan == nil {
		return nil, errors.New("langganan not found")
	}

	pelanggan, err := u.pelangganRepo.GetByID(ctx, langganan.PelangganID)
	if err != nil || pelanggan == nil {
		return nil, errors.New("pelanggan not found")
	}

	if pelanggan.IDBrand == nil || *pelanggan.IDBrand == "" {
		return nil, errors.New("brand not found")
	}

	brand, err := u.brandRepo.GetByID(ctx, *pelanggan.IDBrand)
	if err != nil || brand == nil {
		return nil, errors.New("brand not found")
	}
	pelanggan.HargaLayanan = brand

	var dt *domain.DataTeknis
	if u.dataTeknisRepo != nil {
		dt, _ = u.dataTeknisRepo.GetByPelangganID(ctx, pelanggan.ID)
	}

	now := time.Now()
	harga := langganan.HargaAwal
	if harga == nil {
		paket, err := u.paketRepo.GetByID(ctx, langganan.PaketLayananID)
		if err != nil || paket == nil {
			return nil, errors.New("paket not found")
		}
		h := paket.Harga * (1.0 + (brand.Pajak / 100.0))
		harga = &h
	}

	totalHarga := math.Round(*harga)
	// Prioritaskan tgl_jatuh_tempo_pembayaran (Kotak 3) sebagai jatuh tempo pembayaran invoice
	dueDate := langganan.TglJatuhTempoPembayaran
	if dueDate == nil {
		dueDate = langganan.TglJatuhTempo // Fallback ke perilaku lama
	}
	if dueDate == nil {
		d := now.AddDate(0, 1, 0)
		dueDate = &d
	}

	// Validasi pencegahan invoice ganda/duplikat untuk siklus bulan yang sama
	checkDate := dueDate
	if checkDate == nil {
		checkDate = langganan.TglJatuhTempo
	}
	if checkDate == nil {
		checkDate = &now
	}
	startCycle := time.Date(checkDate.Year(), checkDate.Month(), 1, 0, 0, 0, 0, checkDate.Location())
	endCycle := time.Date(checkDate.Year(), checkDate.Month()+1, 0, 23, 59, 59, 0, checkDate.Location())

	existingCycleInv, errCycle := u.invoiceRepo.GetInvoiceByPelangganAndDueDateRange(ctx, langganan.PelangganID, startCycle, endCycle)
	if errCycle == nil && existingCycleInv != nil {
		if strings.EqualFold(existingCycleInv.StatusInvoice, "Lunas") {
			return nil, fmt.Errorf("pelanggan sudah memiliki invoice yang LUNAS untuk periode ini (%s)", existingCycleInv.InvoiceNumber)
		}
		if strings.EqualFold(existingCycleInv.StatusInvoice, "Belum Bayar") {
			return nil, fmt.Errorf("invoice untuk periode ini sudah ada (%s) dan masih berstatus Belum Bayar", existingCycleInv.InvoiceNumber)
		}
	}

	re := regexp.MustCompile(`[^a-zA-Z0-9]`)
	namaSingkat := strings.ToUpper(re.ReplaceAllString(pelanggan.Nama, ""))
	brandSingkat := strings.ToUpper(re.ReplaceAllString(brand.Brand, ""))
	alamatSingkat := utils.GenerateAlamatSingkat(pelanggan.Alamat, pelanggan.Blok, pelanggan.Unit, 10)
	bulanTahun := fmt.Sprintf("%s-%d", strings.ToUpper(dueDate.Month().String()), dueDate.Year())

	idSuffix := "TMP"
	if dt != nil && dt.IDPelanggan != "" {
		if len(dt.IDPelanggan) >= 3 {
			idSuffix = dt.IDPelanggan[len(dt.IDPelanggan)-3:]
		} else {
			idSuffix = dt.IDPelanggan
		}
	}

	invoiceNumber := fmt.Sprintf("%s/ftth/%s/%s/%s/%s", brandSingkat, namaSingkat, bulanTahun, alamatSingkat, idSuffix)
	counter := 0
	for {
		existing, err := u.invoiceRepo.GetByInvoiceNumber(ctx, invoiceNumber)
		if err != nil {
			if err.Error() == "invoice not found" {
				break
			}
			return nil, err
		}
		if existing != nil {
			counter++
			invoiceNumber = fmt.Sprintf("%s/ftth/%s/%s/%s/%s-%d", brandSingkat, namaSingkat, bulanTahun, alamatSingkat, idSuffix, counter)
		} else {
			break
		}
	}

	invoice := &domain.Invoice{
		InvoiceNumber: invoiceNumber,
		PelangganID:   langganan.PelangganID,
		LanggananID:   &langgananID,
		TotalHarga:    totalHarga,
		TglInvoice:    now,
		TglJatuhTempo: *dueDate,
		StatusInvoice: "Belum Bayar",
		InvoiceType:   "manual",
		Brand:         brand.Brand,
		NoTelp:        pelanggan.NoTelp,
		Email:         pelanggan.Email,
	}

	u.applyInvoiceDiscount(ctx, invoice, langganan.MetodePembayaran, pelanggan.Alamat, now)
	totalHarga = invoice.TotalHarga

	if dt != nil {
		invoice.IDPelanggan = dt.IDPelanggan
	}

	noTelpXendit := utils.NormalizePhoneForXendit(pelanggan.NoTelp)
	pajak := totalHarga - math.Round(totalHarga/(1.0+(brand.Pajak/100.0)))
	// Load Paket Layanan untuk Kecepatan
	paket, _ := u.paketRepo.GetByID(ctx, langganan.PaketLayananID)
	kecepatan := 0
	if paket != nil {
		kecepatan = paket.Kecepatan
	}

	var itemPrefix string
	if kecepatan > 0 {
		itemPrefix = fmt.Sprintf("Biaya berlangganan internet up to %d Mbps", kecepatan)
	} else {
		itemPrefix = "Biaya berlangganan internet"
	}

	var deskripsi string
	if langganan.MetodePembayaran == "Prorate" {
		periodeStart := now
		if langganan.TglMulaiLangganan != nil {
			periodeStart = *langganan.TglMulaiLangganan
		}

		targetEnd := *dueDate
		if langganan.TglJatuhTempo != nil {
			targetEnd = *langganan.TglJatuhTempo
		}

		periodeEnd := targetEnd
		if targetEnd.Day() == 1 {
			periodeEnd = targetEnd.AddDate(0, 0, -1)
		}

		getIndonesianMonth := func(m time.Month) string {
			months := map[time.Month]string{
				time.January:   "Januari",
				time.February:  "Februari",
				time.March:     "Maret",
				time.April:     "April",
				time.May:       "Mei",
				time.June:      "Juni",
				time.July:      "Juli",
				time.August:    "Agustus",
				time.September: "September",
				time.October:   "Oktober",
				time.November:  "November",
				time.December:  "Desember",
			}
			return months[m]
		}

		var periodDesc string
		if periodeStart.Month() == periodeEnd.Month() && periodeStart.Year() == periodeEnd.Year() {
			periodDesc = fmt.Sprintf("Periode Tgl %d-%d %s %d",
				periodeStart.Day(), periodeEnd.Day(),
				getIndonesianMonth(periodeEnd.Month()), periodeEnd.Year())
		} else if periodeStart.Year() == periodeEnd.Year() {
			periodDesc = fmt.Sprintf("Periode Tgl %d %s - %d %s %d",
				periodeStart.Day(), getIndonesianMonth(periodeStart.Month()),
				periodeEnd.Day(), getIndonesianMonth(periodeEnd.Month()), periodeEnd.Year())
		} else {
			periodDesc = fmt.Sprintf("Periode Tgl %d %s %d - %d %s %d",
				periodeStart.Day(), getIndonesianMonth(periodeStart.Month()), periodeStart.Year(),
				periodeEnd.Day(), getIndonesianMonth(periodeEnd.Month()), periodeEnd.Year())
		}

		deskripsi = fmt.Sprintf("%s, %s", itemPrefix, periodDesc)
	} else {
		deskripsi = fmt.Sprintf("%s jatuh tempo pembayaran tanggal %s",
			itemPrefix, dueDate.Format("02/01/2006"))
	}

	if err := u.invoiceRepo.Create(ctx, invoice); err != nil {
		u.logSystem(ctx, "ERROR", fmt.Sprintf("GenerateManualInvoice: Gagal menyimpan invoice dasar %s ke DB: %v", invoice.InvoiceNumber, err))
		return nil, err
	}

	u.logSystem(ctx, "INFO", fmt.Sprintf("GenerateManualInvoice: User generate invoice manual %s untuk Langganan ID %d (Pelanggan: %s, ID: %d) sebesar Rp %.2f (Due: %s)", invoice.InvoiceNumber, langgananID, pelanggan.Nama, invoice.PelangganID, invoice.TotalHarga, dueDate.Format("2006-01-02")))

	xResp, xErr := u.createXenditInvoice(ctx, invoice, pelanggan, nil, deskripsi, pajak, noTelpXendit)
	if xErr == nil {
		shortURL, _ := xResp["short_url"].(string)
		if shortURL == "" {
			shortURL, _ = xResp["invoice_url"].(string)
		}
		xID, _ := xResp["id"].(string)
		if shortURL != "" {
			invoice.PaymentLink = &shortURL
		}
		if xID != "" {
			invoice.XenditID = &xID
		}
		invoice.XenditStatus = "pending"
		u.logSystem(ctx, "INFO", fmt.Sprintf("GenerateManualInvoice: Invoice %s berhasil dibuat dengan Payment Link: %s (Xendit ID: %s)", invoice.InvoiceNumber, shortURL, xID))

		if shortURL != "" {
			go u.sendQontakInvoiceBroadcast(context.Background(), pelanggan, invoice, shortURL)
		}
		go u.sendCustomerInvoicePush(invoice, *pelanggan)
	} else {
		u.logSystem(ctx, "ERROR", fmt.Sprintf("GenerateManualInvoice: Gagal membuat Xendit invoice untuk pelanggan %s (ID: %d): %v", pelanggan.Nama, invoice.PelangganID, xErr))
		errMsg := xErr.Error()
		invoice.XenditStatus = "failed"
		invoice.XenditErrorMessage = &errMsg
	}

	if err := u.invoiceRepo.Update(ctx, invoice); err != nil {
		u.logSystem(ctx, "ERROR", fmt.Sprintf("GenerateManualInvoice: Gagal update invoice %s di DB: %v", invoice.InvoiceNumber, err))
		return nil, err
	}
	u.logActivity(ctx, "Generate Manual Invoice", fmt.Sprintf("Generated manual invoice %s for Langganan ID %d", invoice.InvoiceNumber, langgananID))
	websocket.InvalidateDashboardCache(ctx)
	return invoice, nil
}

func (u *billingUsecase) DeleteInvoice(ctx context.Context, id uint64) error {
	invoice, err := u.invoiceRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if invoice == nil {
		return errors.New("invoice tidak ditemukan")
	}

	// Auto-expire invoice di Xendit jika belum lunas agar pelanggan tidak bisa membayar link yang sudah dihapus
	if invoice.StatusInvoice != "Lunas" {
		expCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		if errExp := u.expireXenditInvoice(expCtx, invoice, invoice.Pelanggan); errExp != nil {
			logger.Warn("Gagal auto-expire invoice Xendit %s: %v", invoice.InvoiceNumber, errExp)
			u.logSystem(ctx, "WARN", fmt.Sprintf("DeleteInvoice: Gagal auto-expire invoice Xendit %s: %v", invoice.InvoiceNumber, errExp))
		} else {
			logger.Info("Berhasil auto-expire invoice Xendit %s karena invoice dihapus di billing portal", invoice.InvoiceNumber)
			u.logSystem(ctx, "INFO", fmt.Sprintf("DeleteInvoice: Berhasil auto-expire invoice Xendit %s di dashboard Xendit", invoice.InvoiceNumber))
		}
		cancel()
	}

	err = u.invoiceRepo.Delete(ctx, id)
	if err == nil {
		u.logActivity(ctx, "Delete Invoice", fmt.Sprintf("Deleted invoice %s (ID: %d)", invoice.InvoiceNumber, id))
		websocket.InvalidateDashboardCache(ctx)
	}
	return err
}

func (u *billingUsecase) ExpireInvoice(ctx context.Context, id uint64) (*domain.Invoice, error) {
	invoice, err := u.invoiceRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if invoice == nil {
		return nil, errors.New("invoice tidak ditemukan")
	}

	if invoice.StatusInvoice == "Lunas" {
		return nil, errors.New("invoice sudah berstatus Lunas dan tidak dapat di-expire")
	}
	if invoice.StatusInvoice == "Expired" {
		return nil, errors.New("invoice sudah berstatus Expired")
	}

	if u.cfg != nil && ((invoice.XenditID != nil && *invoice.XenditID != "") || strings.EqualFold(invoice.XenditStatus, "pending")) {
		expCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		expErr := u.expireXenditInvoice(expCtx, invoice, invoice.Pelanggan)
		cancel()
		if expErr != nil {
			errMsg := expErr.Error()
			// Proceed locally only if the invoice doesn't exist on Xendit; otherwise fail so DB stays in sync with Xendit
			if !strings.Contains(errMsg, "not found") && !strings.Contains(errMsg, "tidak dapat menemukan") {
				u.logSystem(ctx, "ERROR", fmt.Sprintf("ExpireInvoice: Gagal expire invoice Xendit %s: %v", invoice.InvoiceNumber, expErr))
				return nil, fmt.Errorf("gagal meng-expire invoice di Xendit: %w", expErr)
			}
			logger.Warn("ExpireInvoice: Invoice Xendit %s tidak ditemukan di gateway (%v), lanjut expire lokal", invoice.InvoiceNumber, expErr)
		}
	}

	invoice.StatusInvoice = "Expired"
	invoice.XenditStatus = "expired"
	if err := u.invoiceRepo.Update(ctx, invoice); err != nil {
		return nil, err
	}

	u.logActivity(ctx, "Expire Invoice", fmt.Sprintf("Expired invoice %s (ID: %d) and synced with Xendit", invoice.InvoiceNumber, id))
	u.logSystem(ctx, "INFO", fmt.Sprintf("ExpireInvoice: Invoice %s (ID: %d) berhasil diubah ke Expired dan disinkronkan ke Xendit", invoice.InvoiceNumber, id))
	websocket.InvalidateDashboardCache(ctx)

	return invoice, nil
}

func (u *billingUsecase) expireXenditInvoice(ctx context.Context, inv *domain.Invoice, pelanggan *domain.Pelanggan) error {
	if u.cfg == nil {
		return errors.New("xendit config is nil (unit testing)")
	}
	if inv == nil {
		return errors.New("invoice is nil")
	}

	// 1. Resolve Brand & API Key
	var keyName, idBrand, brandName string
	if pelanggan != nil {
		if pelanggan.IDBrand != nil {
			idBrand = *pelanggan.IDBrand
		}
		if pelanggan.HargaLayanan != nil {
			keyName = pelanggan.HargaLayanan.XenditKeyName
			brandName = pelanggan.HargaLayanan.Brand
		}
	}
	if brandName == "" && inv.Brand != "" {
		brandName = inv.Brand
	}
	// Fallback detection from invoice number
	invNumUpper := strings.ToUpper(inv.InvoiceNumber)
	if strings.Contains(invNumUpper, "NAGRAK") {
		brandName = "JELANTIK NAGRAK"
	} else if strings.Contains(invNumUpper, "JAKINET") || strings.Contains(invNumUpper, "ARTACOMINDO") {
		brandName = "ARTACOMINDO"
	} else if strings.Contains(invNumUpper, "JELANTIK") && brandName == "" {
		brandName = "JELANTIK"
	}

	primaryApiKey := u.cfg.GetXenditApiKey(keyName, idBrand, brandName)
	var alternateApiKey string
	if primaryApiKey == u.cfg.XenditApiKeyJakinet {
		alternateApiKey = u.cfg.XenditApiKeyJelantik
	} else {
		alternateApiKey = u.cfg.XenditApiKeyJakinet
	}

	apiKeys := []string{}
	if primaryApiKey != "" {
		apiKeys = append(apiKeys, primaryApiKey)
	}
	if alternateApiKey != "" && alternateApiKey != primaryApiKey {
		apiKeys = append(apiKeys, alternateApiKey)
	}
	if len(apiKeys) == 0 {
		return errors.New("xendit API key not configured")
	}

	// 2. Resolve Xendit ID & External ID
	xenditID := ""
	if inv.XenditID != nil && *inv.XenditID != "" {
		xenditID = strings.TrimSpace(*inv.XenditID)
	}

	externalID := strings.TrimSpace(inv.InvoiceNumber)
	if inv.XenditExternalID != nil && *inv.XenditExternalID != "" {
		externalID = strings.TrimSpace(*inv.XenditExternalID)
	}

	baseUrl := "https://api.xendit.co"
	if u.cfg.XenditApiUrl != "" {
		if parsed, err := url.Parse(u.cfg.XenditApiUrl); err == nil && parsed.Scheme != "" && parsed.Host != "" {
			baseUrl = fmt.Sprintf("%s://%s", parsed.Scheme, parsed.Host)
		}
	}

	tryExpire := func(xID, apiKey string) (bool, error) {
		endpoints := []string{
			fmt.Sprintf("%s/invoices/%s/expire!", baseUrl, xID),
			fmt.Sprintf("%s/invoices/%s/expire", baseUrl, xID),
		}

		auth := base64.StdEncoding.EncodeToString([]byte(apiKey + ":"))
		client := &http.Client{Timeout: 6 * time.Second}

		var lastErr error
		for _, uStr := range endpoints {
			req, err := http.NewRequestWithContext(ctx, "POST", uStr, bytes.NewBuffer([]byte("{}")))
			if err != nil {
				return false, err
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Basic "+auth)

			resp, err := client.Do(req)
			if err != nil {
				lastErr = err
				continue
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()

			if resp.StatusCode == http.StatusOK {
				return true, nil
			}

			bodyStr := string(body)
			if resp.StatusCode == http.StatusBadRequest && (strings.Contains(bodyStr, "ALREADY_EXPIRED") || strings.Contains(strings.ToLower(bodyStr), "already expired")) {
				return true, nil
			}

			if resp.StatusCode == http.StatusNotFound {
				lastErr = fmt.Errorf("xendit invoice %s not found (status 404): %s", xID, bodyStr)
				continue
			}

			lastErr = fmt.Errorf("status %d: %s", resp.StatusCode, bodyStr)
		}
		return false, lastErr
	}

	findXenditIDByExternalID := func(extID, apiKey string) string {
		if extID == "" {
			return ""
		}
		endpoint := fmt.Sprintf("%s/v2/invoices?external_id=%s", baseUrl, url.QueryEscape(extID))
		req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
		if err != nil {
			return ""
		}
		auth := base64.StdEncoding.EncodeToString([]byte(apiKey + ":"))
		req.Header.Set("Authorization", "Basic "+auth)
		client := &http.Client{Timeout: 6 * time.Second}
		resp, err := client.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				resp.Body.Close()
			}
			return ""
		}
		defer resp.Body.Close()

		var results []map[string]interface{}
		if err := json.NewDecoder(resp.Body).Decode(&results); err == nil && len(results) > 0 {
			if idStr, ok := results[0]["id"].(string); ok {
				return idStr
			}
		}
		return ""
	}

	var expireErr error
	for _, apiKey := range apiKeys {
		targetID := xenditID

		if targetID != "" {
			success, err := tryExpire(targetID, apiKey)
			if success {
				return nil
			}
			expireErr = err
		}

		// If direct xenditID failed or wasn't present, lookup by external_id
		if externalID != "" {
			discoveredID := findXenditIDByExternalID(externalID, apiKey)
			if discoveredID != "" && discoveredID != targetID {
				success, err := tryExpire(discoveredID, apiKey)
				if success {
					return nil
				}
				expireErr = err
			}
		}
	}

	if expireErr != nil {
		return expireErr
	}
	return fmt.Errorf("tidak dapat menemukan invoice Xendit yang cocok untuk %s (ID: %s, External ID: %s)", inv.InvoiceNumber, xenditID, externalID)
}

func (u *billingUsecase) ResendWhatsAppNotification(ctx context.Context, id uint64) error {
	invoice, err := u.invoiceRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if invoice == nil {
		return errors.New("invoice tidak ditemukan")
	}

	pelanggan, err := u.pelangganRepo.GetByID(ctx, invoice.PelangganID)
	if err != nil {
		return err
	}
	if pelanggan == nil {
		return errors.New("pelanggan tidak ditemukan")
	}

	if invoice.PaymentLink == nil || *invoice.PaymentLink == "" {
		return errors.New("invoice ini tidak memiliki link pembayaran")
	}

	// Trigger broadcast
	go u.sendQontakInvoiceBroadcast(context.Background(), pelanggan, invoice, *invoice.PaymentLink)

	// Log activity
	u.logActivity(ctx, "Resend WhatsApp Notification", fmt.Sprintf("Resent WhatsApp invoice broadcast for %s to %s", invoice.InvoiceNumber, pelanggan.Nama))

	return nil
}

func (u *billingUsecase) RemindMobileNotification(ctx context.Context, id uint64) (int, error) {
	invoice, err := u.invoiceRepo.GetByID(ctx, id)
	if err != nil {
		return 0, err
	}
	if invoice == nil {
		return 0, errors.New("invoice tidak ditemukan")
	}

	pelanggan, err := u.pelangganRepo.GetByID(ctx, invoice.PelangganID)
	if err != nil {
		return 0, err
	}
	if pelanggan == nil {
		return 0, errors.New("pelanggan tidak ditemukan")
	}

	title := "Pengingat Tagihan"
	body := fmt.Sprintf("Halo %s, mohon segera lakukan pembayaran invoice %s sebesar Rp %d.",
		pelanggan.Nama, invoice.InvoiceNumber, int(invoice.TotalHarga))

	sentCount, err := u.dispatchCustomerInvoiceFCM(ctx, *pelanggan, invoice, title, body)
	if err != nil {
		return 0, err
	}

	u.logActivity(ctx, "Remind Mobile Notification", fmt.Sprintf("Sent FCM invoice reminder for %s to %s (%d device)", invoice.InvoiceNumber, pelanggan.Nama, sentCount))
	return sentCount, nil
}

func (u *billingUsecase) RetryXenditInvoice(ctx context.Context, id uint64) (*domain.Invoice, error) {
	invoice, err := u.invoiceRepo.GetByID(ctx, id)
	if err != nil || invoice == nil {
		return nil, errors.New("invoice tidak ditemukan")
	}

	if invoice.StatusInvoice == "Lunas" {
		return nil, errors.New("invoice sudah berstatus lunas, tidak perlu diterbitkan ulang")
	}

	pelanggan, err := u.pelangganRepo.GetByID(ctx, invoice.PelangganID)
	if err != nil || pelanggan == nil {
		return nil, errors.New("data pelanggan tidak ditemukan")
	}

	var brand *domain.HargaLayanan
	if pelanggan.IDBrand != nil && *pelanggan.IDBrand != "" {
		brand, _ = u.brandRepo.GetByID(ctx, *pelanggan.IDBrand)
	}
	if brand == nil {
		brand = &domain.HargaLayanan{Brand: invoice.Brand, Pajak: 11}
	}
	pelanggan.HargaLayanan = brand

	noTelpXendit := utils.NormalizePhoneForXendit(pelanggan.NoTelp)
	pajak := invoice.TotalHarga - math.Round(invoice.TotalHarga/(1.0+(brand.Pajak/100.0)))
	itemPrefix := "Biaya berlangganan internet"
	if invoice.LanggananID != nil {
		if lang, _ := u.langgananRepo.GetByID(ctx, *invoice.LanggananID); lang != nil {
			if pkt, _ := u.paketRepo.GetByID(ctx, lang.PaketLayananID); pkt != nil && pkt.Kecepatan > 0 {
				itemPrefix = fmt.Sprintf("Biaya berlangganan internet up to %d Mbps", pkt.Kecepatan)
			}
		}
	}
	deskripsi := fmt.Sprintf("%s jatuh tempo pembayaran tanggal %s", itemPrefix, invoice.TglJatuhTempo.Format("02/01/2006"))

	u.logSystem(ctx, "INFO", fmt.Sprintf("RetryXenditInvoice: Mencoba menerbitkan ulang invoice %s untuk pelanggan %s ke Xendit...", invoice.InvoiceNumber, pelanggan.Nama))

	xResp, xErr := u.createXenditInvoice(ctx, invoice, pelanggan, nil, deskripsi, pajak, noTelpXendit)
	if xErr == nil {
		shortURL, _ := xResp["short_url"].(string)
		if shortURL == "" {
			shortURL, _ = xResp["invoice_url"].(string)
		}
		xID, _ := xResp["id"].(string)
		if shortURL != "" {
			invoice.PaymentLink = &shortURL
		}
		if xID != "" {
			invoice.XenditID = &xID
		}
		invoice.StatusInvoice = "Belum Bayar"
		invoice.XenditStatus = "pending"
		invoice.XenditErrorMessage = nil

		u.logSystem(ctx, "INFO", fmt.Sprintf("RetryXenditInvoice: Invoice %s BERHASIL diterbitkan ulang di Xendit dengan Payment Link: %s (Xendit ID: %s)", invoice.InvoiceNumber, shortURL, xID))

		if shortURL != "" {
			go u.sendQontakInvoiceBroadcast(context.Background(), pelanggan, invoice, shortURL)
		}
	} else {
		u.logSystem(ctx, "ERROR", fmt.Sprintf("RetryXenditInvoice: GAGAL menerbitkan ulang invoice %s untuk pelanggan %s: %v", invoice.InvoiceNumber, pelanggan.Nama, xErr))
		errMsg := xErr.Error()
		invoice.XenditStatus = "failed"
		invoice.XenditErrorMessage = &errMsg
	}

	if err := u.invoiceRepo.Update(ctx, invoice); err != nil {
		u.logSystem(ctx, "ERROR", fmt.Sprintf("RetryXenditInvoice: Gagal update invoice %s di DB: %v", invoice.InvoiceNumber, err))
		return nil, err
	}

	u.logActivity(ctx, "Retry Xendit Invoice", fmt.Sprintf("Retried Xendit publishing for invoice %s (Status: %s)", invoice.InvoiceNumber, invoice.XenditStatus))
	websocket.InvalidateDashboardCache(ctx)

	if xErr != nil {
		return invoice, fmt.Errorf("gagal terbit di Xendit: %v", xErr)
	}

	return invoice, nil
}

func (u *billingUsecase) CreateLangganan(ctx context.Context, l *domain.Langganan) error {
	p, err := u.pelangganRepo.GetByID(ctx, l.PelangganID)
	if err != nil || p == nil {
		return errors.New("pelanggan not found")
	}
	if p.DataTeknis == nil {
		return fmt.Errorf("Langganan tidak dapat dibuat. Pelanggan '%s' belum memiliki data teknis. Tim NOC harus menambahkan data teknis terlebih dahulu sebelum membuat langganan.", p.Nama)
	}

	// 1. Distributed Mutex Lock via Redis untuk mencegah race condition / double-submit
	if rdb := websocket.GetRedisClient(); rdb != nil {
		lockKey := fmt.Sprintf("lock:langganan:create:%d", l.PelangganID)
		acquired, errLock := rdb.SetNX(ctx, lockKey, "1", 10*time.Second).Result()
		if errLock == nil && !acquired {
			return errors.New("permintaan pembuatan langganan untuk pelanggan ini sedang diproses, mohon tunggu beberapa saat")
		}
		if acquired {
			defer rdb.Del(ctx, lockKey)
		}
	}

	// 2. Proteksi Duplikasi: Periksa apakah pelanggan sudah memiliki langganan aktif
	if u.langgananRepo != nil {
		existingLangs, errL := u.langgananRepo.GetByPelangganID(ctx, l.PelangganID)
		if errL == nil && len(existingLangs) > 0 {
			for _, el := range existingLangs {
				if el.Status == "Aktif" {
					if el.PaketLayananID == l.PaketLayananID {
						if el.CreatedAt != nil && time.Since(*el.CreatedAt) < 30*time.Second {
							return errors.New("langganan aktif untuk paket ini baru saja dibuat untuk pelanggan ini (duplikasi dicegah)")
						}
					}
					return fmt.Errorf("pelanggan '%s' sudah memiliki langganan aktif (ID: %d). Hentikan atau edit langganan yang ada terlebih dahulu", p.Nama, el.ID)
				}
			}
		}
	}

	brand, _ := u.brandRepo.GetByID(ctx, *p.IDBrand)
	paket, _ := u.paketRepo.GetByID(ctx, l.PaketLayananID)
	if brand == nil || paket == nil {
		return errors.New("brand or paket missing")
	}
	startDate := time.Now()
	if l.TglMulaiLangganan != nil {
		startDate = *l.TglMulaiLangganan
	}
	hargaAwal := paket.Harga * (1.0 + (brand.Pajak / 100.0))
	var dueDate time.Time
	var payDate time.Time
	var tglMulai time.Time

	if l.MetodePembayaran == "Prorate" {
		tglMulai = startDate
		dueDate = time.Date(startDate.Year(), startDate.Month()+1, 0, 0, 0, 0, 0, startDate.Location())
		payDate = startDate

		lastDayNum := float64(dueDate.Day())
		remDays := float64(dueDate.Day() - startDate.Day() + 1)
		hargaAwal = (paket.Harga / lastDayNum * remDays) * (1.0 + (brand.Pajak / 100.0))
		if l.SertakanBulanDepan {
			dueDate = time.Date(startDate.Year(), startDate.Month()+2, 0, 0, 0, 0, 0, startDate.Location())
			hargaNormal := paket.Harga * (1.0 + (brand.Pajak / 100.0))
			today := time.Now()
			if u.diskonRepo != nil {
				d, _ := u.diskonRepo.GetActiveForCluster(ctx, p.Alamat, today)
				if d != nil {
					hargaNormal -= math.Floor((hargaNormal * d.PersentaseDiskon / 100.0) + 0.5)
				}
			}
			hargaAwal += hargaNormal
		}
	} else {
		// Otomatis â€” Tanggal berakhir langganan adalah hari terakhir bulan berjalan (misal 31/08/2026 atau 30)
		tglMulai = startDate
		dueDate = time.Date(startDate.Year(), startDate.Month()+1, 0, 0, 0, 0, 0, startDate.Location())
		payDate = startDate
	}
	h := math.Round(hargaAwal)
	l.HargaAwal = &h
	l.TglMulaiLangganan = &tglMulai
	l.TglJatuhTempo = &dueDate
	l.TglJatuhTempoPembayaran = &payDate
	if l.Status == "" {
		l.Status = "Aktif"
	}
	err = u.langgananRepo.Create(ctx, l)
	if err == nil {
		u.logActivity(ctx, "Create Langganan", fmt.Sprintf("Created subscription for Pelanggan ID %d (ID: %d)", l.PelangganID, l.ID))
		websocket.InvalidateDashboardCache(ctx)
	}
	return err
}

func (u *billingUsecase) UpdateLangganan(ctx context.Context, id uint64, l *domain.Langganan) error {
	existing, err := u.langgananRepo.GetByID(ctx, id)
	if err != nil || existing == nil {
		return errors.New("langganan not found")
	}
	if l.Status == "Berhenti" && existing.Status != "Berhenti" {
		now := time.Now()
		existing.TglBerhenti = &now
		var rl []map[string]interface{}
		if existing.RiwayatTglBerhenti != nil && *existing.RiwayatTglBerhenti != "" {
			json.Unmarshal([]byte(*existing.RiwayatTglBerhenti), &rl)
		}
		alasan := ""
		if l.AlasanBerhenti != nil {
			alasan = *l.AlasanBerhenti
		}
		rl = append(rl, map[string]interface{}{"tanggal": now.Format("2006-01-02"), "alasan": alasan, "timestamp": time.Now().Format(time.RFC3339)})
		rb, _ := json.Marshal(rl)
		rs := string(rb)
		existing.RiwayatTglBerhenti = &rs
		existing.AlasanBerhenti = l.AlasanBerhenti
	} else if l.Status != "Berhenti" && existing.Status == "Berhenti" {
		existing.TglBerhenti = nil
	}
	statusChanged := false
	if l.Status != "" && l.Status != existing.Status {
		statusChanged = true
		existing.Status = l.Status
	}
	if l.TglJatuhTempo != nil {
		existing.TglJatuhTempo = l.TglJatuhTempo
	}
	if l.TglJatuhTempoPembayaran != nil {
		existing.TglJatuhTempoPembayaran = l.TglJatuhTempoPembayaran
	}
	if l.TglMulaiLangganan != nil {
		existing.TglMulaiLangganan = l.TglMulaiLangganan
	}
	if l.MetodePembayaran != "" {
		existing.MetodePembayaran = l.MetodePembayaran
	}
	if l.HargaAwal != nil {
		existing.HargaAwal = l.HargaAwal
	}

	err = u.langgananRepo.Update(ctx, existing)
	if err == nil {
		u.logActivity(ctx, "Update Langganan", fmt.Sprintf("Updated subscription ID: %d to status: %s", id, existing.Status))
		websocket.InvalidateDashboardCache(ctx)
		if statusChanged {
			pName := ""
			pppoeID := ""
			if existing.Pelanggan != nil {
				pName = existing.Pelanggan.Nama
				if existing.Pelanggan.DataTeknis != nil {
					pppoeID = existing.Pelanggan.DataTeknis.IDPelanggan
				}
			}

			if l.Status == "Suspended" {
				u.logSystem(ctx, "WARN", fmt.Sprintf("Manual Suspend: Layanan Langganan ID %d (Pelanggan: %s, PPPoE: %s) diubah manual menjadi SUSPENDED oleh user/admin.", id, pName, pppoeID))
			} else if l.Status == "Aktif" {
				u.logSystem(ctx, "INFO", fmt.Sprintf("Manual Unsuspend: Layanan Langganan ID %d (Pelanggan: %s, PPPoE: %s) diaktifkan kembali (UNSUSPENDED) secara manual oleh user/admin.", id, pName, pppoeID))
			} else {
				u.logSystem(ctx, "INFO", fmt.Sprintf("Update Langganan: Status Langganan ID %d (Pelanggan: %s) diubah menjadi %s.", id, pName, l.Status))
			}

			if existing.Pelanggan != nil && existing.Pelanggan.DataTeknis != nil {
				syncErr := u.triggerMikrotikUpdate(ctx, existing.Pelanggan.DataTeknis.IDPelanggan, existing.Pelanggan.DataTeknis, l.Status)
				if syncErr != nil {
					u.logSystem(ctx, "ERROR", fmt.Sprintf("Update Langganan: Gagal sync status Mikrotik ke %s untuk user %s: %v", l.Status, existing.Pelanggan.DataTeknis.IDPelanggan, syncErr))
				}
			}
		}
	}
	return err
}

func (u *billingUsecase) DeleteLangganan(ctx context.Context, id uint64) error {
	err := u.langgananRepo.Delete(ctx, id)
	if err == nil {
		u.logActivity(ctx, "Delete Langganan", fmt.Sprintf("Deleted subscription ID: %d", id))
		websocket.InvalidateDashboardCache(ctx)
	}
	return err
}

// --- Calculations ---

func (u *billingUsecase) CalculatePrice(ctx context.Context, req *domain.LanggananCalculateRequest) (*domain.LanggananCalculateResponse, error) {
	p, _ := u.pelangganRepo.GetByID(ctx, req.PelangganID)
	if p == nil {
		return nil, errors.New("pelanggan not found")
	}
	br, _ := u.brandRepo.GetByID(ctx, *p.IDBrand)
	pk, _ := u.paketRepo.GetByID(ctx, req.PaketLayananID)
	if br == nil || pk == nil {
		return nil, errors.New("missing data")
	}
	startDate := time.Now()
	if req.TglMulai != nil {
		startDate = *req.TglMulai
	}
	harga := pk.Harga * (1.0 + (br.Pajak / 100.0))
	var jt time.Time
	var jtp time.Time
	var tml time.Time

	if req.MetodePembayaran == "Prorate" {
		tml = startDate
		jt = time.Date(startDate.Year(), startDate.Month()+1, 0, 0, 0, 0, 0, startDate.Location())
		harga = (pk.Harga / float64(jt.Day()) * float64(jt.Day()-startDate.Day()+1)) * (1.0 + (br.Pajak / 100.0))
		jtp = startDate
	} else {
		// Otomatis â€” Tanggal berakhir langganan adalah hari terakhir bulan berjalan (misal 31/08/2026 atau 30)
		tml = startDate
		jt = time.Date(startDate.Year(), startDate.Month()+1, 0, 0, 0, 0, 0, startDate.Location())
		jtp = startDate

		today := time.Now()
		if u.diskonRepo != nil {
			d, _ := u.diskonRepo.GetActiveForCluster(ctx, p.Alamat, today)
			if d != nil {
				harga -= math.Floor((harga * d.PersentaseDiskon / 100.0) + 0.5)
			}
		}
	}
	return &domain.LanggananCalculateResponse{
		HargaAwal:               math.Round(harga),
		TglJatuhTempo:           jt,
		TglJatuhTempoPembayaran: &jtp,
		TglMulaiLangganan:       &tml,
	}, nil
}

func (u *billingUsecase) CalculateProratePlusFull(ctx context.Context, req *domain.LanggananCalculateRequest) (*domain.LanggananCalculateProratePlusFullResponse, error) {
	p, err := u.pelangganRepo.GetByID(ctx, req.PelangganID)
	if err != nil || p == nil {
		return nil, errors.New("pelanggan not found")
	}
	if p.IDBrand == nil || *p.IDBrand == "" {
		return nil, errors.New("brand not set for pelanggan")
	}
	br, err := u.brandRepo.GetByID(ctx, *p.IDBrand)
	if err != nil || br == nil {
		return nil, errors.New("brand not found")
	}
	pk, err := u.paketRepo.GetByID(ctx, req.PaketLayananID)
	if err != nil || pk == nil {
		return nil, errors.New("paket layanan not found")
	}
	sd := time.Now()
	if req.TglMulai != nil {
		sd = *req.TglMulai
	}

	// End of next month
	jt := time.Date(sd.Year(), sd.Month()+2, 0, 0, 0, 0, 0, sd.Location())

	// Prorate price based on current month remaining days
	currentMonthEnd := time.Date(sd.Year(), sd.Month()+1, 0, 0, 0, 0, 0, sd.Location())
	hp := (pk.Harga / float64(currentMonthEnd.Day()) * float64(currentMonthEnd.Day()-sd.Day()+1)) * (1.0 + (br.Pajak / 100.0))
	hn := pk.Harga * (1.0 + (br.Pajak / 100.0))
	today := time.Now()
	if u.diskonRepo != nil {
		d, _ := u.diskonRepo.GetActiveForCluster(ctx, p.Alamat, today)
		if d != nil {
			hn -= math.Floor((hn * d.PersentaseDiskon / 100.0) + 0.5)
		}
	}
	jtp := sd
	tml := sd
	return &domain.LanggananCalculateProratePlusFullResponse{
		HargaProrate:            math.Round(hp),
		HargaNormal:             math.Round(hn),
		HargaTotalAwal:          math.Round(hp + hn),
		TglJatuhTempo:           jt,
		TglJatuhTempoPembayaran: &jtp,
		TglMulaiLangganan:       &tml,
	}, nil
}

func (u *billingUsecase) CalculateProrate(ctx context.Context, req *domain.ProrateCalculationRequest) (*domain.ProrateCalculationResponse, error) {
	paket, err := u.paketRepo.GetByID(ctx, req.PaketLayananID)
	if err != nil || paket == nil {
		return nil, errors.New("Paket Layanan tidak ditemukan")
	}

	brand, err := u.brandRepo.GetByID(ctx, req.IDBrand)
	if err != nil || brand == nil {
		return nil, errors.New("Brand tidak ditemukan")
	}

	var startDate time.Time
	if req.TglMulai != nil {
		startDate = *req.TglMulai
	} else {
		startDate = time.Now()
	}

	hargaPaket := paket.Harga
	pajakPersen := brand.Pajak

	lastDay := time.Date(startDate.Year(), startDate.Month()+1, 0, 0, 0, 0, 0, startDate.Location())
	lastDayNum := lastDay.Day()
	remainingDays := lastDayNum - startDate.Day() + 1
	if remainingDays < 0 {
		remainingDays = 0
	}

	hargaPerHari := hargaPaket / float64(lastDayNum)
	hargaDasarProrate := hargaPerHari * float64(remainingDays)

	pajakMentah := hargaDasarProrate * (pajakPersen / 100)
	pajak := math.Floor(pajakMentah + 0.5)

	totalHargaProrate := math.Round(hargaDasarProrate + pajak)

	res := &domain.ProrateCalculationResponse{
		HargaDasarProrate: math.Round(hargaDasarProrate),
		Pajak:             pajak,
		TotalHargaProrate: totalHargaProrate,
		PeriodeHari:       remainingDays,
	}

	if req.IncludePpnNextMonth {
		hargaBulanDepan := hargaPaket
		ppnMentahBulanDepan := hargaBulanDepan * (pajakPersen / 100)
		ppnBulanDepan := math.Floor(ppnMentahBulanDepan + 0.5)
		totalBulanDepanDenganPpn := math.Round(hargaBulanDepan + ppnBulanDepan)
		totalKeseluruhan := math.Round(totalHargaProrate + totalBulanDepanDenganPpn)

		res.HargaBulanDepan = &hargaBulanDepan
		res.PpnBulanDepan = &ppnBulanDepan
		res.TotalBulanDepanDenganPpn = &totalBulanDepanDenganPpn
		res.TotalKeseluruhan = &totalKeseluruhan
	}

	return res, nil
}

func (u *billingUsecase) CalculateDiskon(ctx context.Context, req *domain.DiskonCalculationRequest) (*domain.DiskonCalculationResponse, error) {
	paket, err := u.paketRepo.GetByID(ctx, req.PaketLayananID)
	if err != nil || paket == nil {
		return nil, errors.New("Paket Layanan tidak ditemukan")
	}
	brand, err := u.brandRepo.GetByID(ctx, req.IDBrand)
	if err != nil || brand == nil {
		return nil, errors.New("Brand tidak ditemukan")
	}

	hargaPaket := paket.Harga
	pajakPersen := brand.Pajak
	persentaseDiskon := req.PersentaseDiskon
	pajakAmount := math.Floor((hargaPaket * pajakPersen / 100) + 0.5)
	subtotalSebelumDiskon := hargaPaket + pajakAmount
	diskonAmount := math.Floor((subtotalSebelumDiskon * persentaseDiskon / 100) + 0.5)
	hargaFinal := subtotalSebelumDiskon - diskonAmount

	return &domain.DiskonCalculationResponse{
		NamaPaket: paket.NamaPaket, NamaBrand: brand.Brand, HargaPaket: math.Round(hargaPaket),
		PajakPersen: pajakPersen, PajakAmount: pajakAmount, SubtotalSebelumDiskon: subtotalSebelumDiskon,
		PersentaseDiskon: persentaseDiskon, DiskonAmount: diskonAmount, HargaFinal: hargaFinal,
		DetailPerhitungan: "Rincian kalkulasi diskon.",
	}, nil
}

// --- Scheduler / Cron Jobs ---

func (u *billingUsecase) GenerateInvoices(ctx context.Context) error {
	u.logSystem(ctx, "INFO", "Scheduler 'job_generate_invoices' started. Processing active subscriptions...")

	limit := 500
	offset := 0
	successCount := 0

	// Gunakan zona waktu Asia/Jakarta agar perhitungan tanggal konsisten dengan legacy Python
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}

	today := time.Now().In(loc)
	// H-5 sebelum tanggal jatuh tempo.
	targetDate := time.Date(today.Year(), today.Month(), today.Day(), 23, 59, 59, 0, loc).AddDate(0, 0, 5)

	for {
		// Set parameter forInvoiceSelection menjadi true agar query selalu membaca dari Master Database (menghindari repl lag)
		langganans, _, err := u.langgananRepo.GetAll(ctx, limit, offset, domain.LanggananFilterParams{
			Status:              "Aktif",
			ForInvoiceSelection: true,
		})
		if err != nil {
			u.logSystem(ctx, "ERROR", fmt.Sprintf("Failed to fetch active subscriptions: %v", err))
			return err
		}
		u.logSystem(ctx, "INFO", fmt.Sprintf("GenerateInvoices: Found %d active subscriptions in batch", len(langganans)))
		if len(langganans) == 0 {
			break
		}

		for _, l := range langganans {
			targetDue := l.TglJatuhTempoPembayaran
			if targetDue == nil {
				targetDue = l.TglJatuhTempo
			}
			if targetDue == nil {
				u.logSystem(ctx, "INFO", fmt.Sprintf("GenerateInvoices: Langganan ID %d has nil due dates, skipping", l.ID))
				continue
			}

			// Konversi ke zona waktu Asia/Jakarta untuk pembandingan presisi
			subDue := targetDue.In(loc)
			isBefore := subDue.Before(targetDate)
			u.logSystem(ctx, "INFO", fmt.Sprintf("GenerateInvoices: Checking Langganan ID %d (Pelanggan ID %d). subDue: %s, targetDate: %s, isBefore: %t",
				l.ID, l.PelangganID, subDue.Format("2006-01-02 15:04:05 Z0700"), targetDate.Format("2006-01-02 15:04:05 Z0700"), isBefore))

			// Jika jatuh tempo berada pada atau sebelum targetDate (H-5)
			if isBefore {
				// Check if invoice already exists for this cycle (same month/year as due date)
				refDate := l.TglJatuhTempo
				if refDate == nil {
					refDate = targetDue
				}
				existing, err := u.invoiceRepo.GetInvoiceByPelangganAndDueDateRange(ctx, l.PelangganID,
					time.Date(refDate.Year(), refDate.Month(), 1, 0, 0, 0, 0, refDate.Location()),
					time.Date(refDate.Year(), refDate.Month()+1, 0, 23, 59, 59, 0, refDate.Location()))
				if err != nil {
					u.logSystem(ctx, "ERROR", fmt.Sprintf("GenerateInvoices: Gagal mengecek invoice existing untuk pelanggan %d: %v", l.PelangganID, err))
					continue
				}

				if existing != nil {
					u.logSystem(ctx, "INFO", fmt.Sprintf("GenerateInvoices: Langganan ID %d skipped because invoice already exists: ID %d, Number %s", l.ID, existing.ID, existing.InvoiceNumber))
					continue
				}

				if existing == nil {
					// Fetch full customer details to prevent missing values
					pelanggan, err := u.pelangganRepo.GetByID(ctx, l.PelangganID)
					if err != nil || pelanggan == nil {
						u.logSystem(ctx, "ERROR", fmt.Sprintf("GenerateInvoices: Pelanggan tidak ditemukan untuk langganan ID %d: %v", l.ID, err))
						continue
					}

					if pelanggan.IDBrand == nil || *pelanggan.IDBrand == "" {
						u.logSystem(ctx, "ERROR", fmt.Sprintf("GenerateInvoices: IDBrand tidak diset untuk pelanggan ID %d", pelanggan.ID))
						continue
					}

					brand, err := u.brandRepo.GetByID(ctx, *pelanggan.IDBrand)
					if err != nil || brand == nil {
						u.logSystem(ctx, "ERROR", fmt.Sprintf("GenerateInvoices: Brand %s tidak ditemukan untuk pelanggan ID %d: %v", *pelanggan.IDBrand, pelanggan.ID, err))
						continue
					}
					pelanggan.HargaLayanan = brand

					var dt *domain.DataTeknis
					if u.dataTeknisRepo != nil {
						dt, _ = u.dataTeknisRepo.GetByPelangganID(ctx, pelanggan.ID)
					}

					// Prioritaskan tgl_jatuh_tempo_pembayaran (Kotak 3) sebagai jatuh tempo pembayaran invoice
					dueDate := l.TglJatuhTempoPembayaran
					if dueDate == nil {
						dueDate = l.TglJatuhTempo
					}

					// Generate proper Indonesian invoice number format
					re := regexp.MustCompile(`[^a-zA-Z0-9]`)
					namaSingkat := strings.ToUpper(re.ReplaceAllString(pelanggan.Nama, ""))
					brandSingkat := strings.ToUpper(re.ReplaceAllString(brand.Brand, ""))
					alamatSingkat := utils.GenerateAlamatSingkat(pelanggan.Alamat, pelanggan.Blok, pelanggan.Unit, 10)

					namingDate := l.TglJatuhTempo
					if namingDate == nil {
						namingDate = targetDue
					}
					if l.MetodePembayaran == "Prorate" && namingDate.Day() == 1 {
						d := namingDate.AddDate(0, 0, -1)
						namingDate = &d
					}
					bulanTahun := fmt.Sprintf("%s-%d", strings.ToUpper(namingDate.Month().String()), namingDate.Year())

					idSuffix := "TMP"
					if dt != nil && dt.IDPelanggan != "" {
						if len(dt.IDPelanggan) >= 3 {
							idSuffix = dt.IDPelanggan[len(dt.IDPelanggan)-3:]
						} else {
							idSuffix = dt.IDPelanggan
						}
					}

					invoiceNumber := fmt.Sprintf("%s/ftth/%s/%s/%s/%s", brandSingkat, namaSingkat, bulanTahun, alamatSingkat, idSuffix)

					// Avoid duplicates
					counter := 0
					for {
						existingInv, err := u.invoiceRepo.GetByInvoiceNumber(ctx, invoiceNumber)
						if err != nil {
							if err.Error() == "invoice not found" {
								break
							}
							u.logSystem(ctx, "ERROR", fmt.Sprintf("GenerateInvoices: Gagal mengecek nomor invoice duplicate %s: %v", invoiceNumber, err))
							break
						}
						if existingInv != nil {
							counter++
							invoiceNumber = fmt.Sprintf("%s/ftth/%s/%s/%s/%s-%d", brandSingkat, namaSingkat, bulanTahun, alamatSingkat, idSuffix, counter)
						} else {
							break
						}
					}

					inv := &domain.Invoice{
						InvoiceNumber: invoiceNumber,
						PelangganID:   l.PelangganID,
						LanggananID:   &l.ID,
						TotalHarga:    0,
						TglInvoice:    today,
						TglJatuhTempo: *dueDate,
						StatusInvoice: "Belum Bayar",
						InvoiceType:   "automatic",
						Brand:         brand.Brand,
						NoTelp:        pelanggan.NoTelp,
						Email:         pelanggan.Email,
					}
					if dt != nil {
						inv.IDPelanggan = dt.IDPelanggan
					}

					// Calculate price with tax and discount
					var originalPrice float64
					var basePackagePrice float64
					paket, err := u.paketRepo.GetByID(ctx, l.PaketLayananID)
					if err == nil && paket != nil {
						basePackagePrice = math.Round(paket.Harga * (1.0 + (brand.Pajak / 100.0)))
					}

					if l.HargaAwal != nil && (l.MetodePembayaran != "Otomatis" || (paket != nil && *l.HargaAwal == paket.Harga) || (basePackagePrice > 0 && *l.HargaAwal >= basePackagePrice)) {
						originalPrice = *l.HargaAwal
					} else if basePackagePrice > 0 {
						originalPrice = basePackagePrice
						if l.MetodePembayaran == "Otomatis" && (l.HargaAwal == nil || *l.HargaAwal < basePackagePrice) {
							l.HargaAwal = &basePackagePrice
							_ = u.langgananRepo.Update(ctx, &l)
						}
					} else if l.HargaAwal != nil {
						originalPrice = *l.HargaAwal
					}

					inv.TotalHarga = originalPrice
					u.applyInvoiceDiscount(ctx, inv, l.MetodePembayaran, pelanggan.Alamat, today)

					// Calculate tax and format description for Xendit
					noTelpXendit := utils.NormalizePhoneForXendit(pelanggan.NoTelp)
					pajak := inv.TotalHarga - math.Round(inv.TotalHarga/(1.0+(brand.Pajak/100.0)))

					var itemPrefix string
					if paket == nil {
						paket, _ = u.paketRepo.GetByID(ctx, l.PaketLayananID)
					}
					if paket != nil && paket.Kecepatan > 0 {
						itemPrefix = fmt.Sprintf("Biaya berlangganan internet up to %d Mbps", paket.Kecepatan)
					} else {
						itemPrefix = "Biaya berlangganan internet"
					}

					var xenditDesc string
					if l.MetodePembayaran == "Prorate" {
						periodeStart := today
						if l.TglMulaiLangganan != nil {
							periodeStart = *l.TglMulaiLangganan
						}
						targetEnd := *dueDate
						if l.TglJatuhTempo != nil {
							targetEnd = *l.TglJatuhTempo
						}
						periodeEnd := targetEnd
						if targetEnd.Day() == 1 {
							periodeEnd = targetEnd.AddDate(0, 0, -1)
						}

						getIndonesianMonth := func(m time.Month) string {
							months := map[time.Month]string{
								time.January:   "Januari",
								time.February:  "Februari",
								time.March:     "Maret",
								time.April:     "April",
								time.May:       "Mei",
								time.June:      "Juni",
								time.July:      "Juli",
								time.August:    "Agustus",
								time.September: "September",
								time.October:   "Oktober",
								time.November:  "November",
								time.December:  "Desember",
							}
							return months[m]
						}

						var periodDesc string
						if periodeStart.Month() == periodeEnd.Month() && periodeStart.Year() == periodeEnd.Year() {
							periodDesc = fmt.Sprintf("Periode Tgl %d-%d %s %d",
								periodeStart.Day(), periodeEnd.Day(),
								getIndonesianMonth(periodeEnd.Month()), periodeEnd.Year())
						} else if periodeStart.Year() == periodeEnd.Year() {
							periodDesc = fmt.Sprintf("Periode Tgl %d %s - %d %s %d",
								periodeStart.Day(), getIndonesianMonth(periodeStart.Month()),
								periodeEnd.Day(), getIndonesianMonth(periodeEnd.Month()), periodeEnd.Year())
						} else {
							periodDesc = fmt.Sprintf("Periode Tgl %d %s %d - %d %s %d",
								periodeStart.Day(), getIndonesianMonth(periodeStart.Month()), periodeStart.Year(),
								periodeEnd.Day(), getIndonesianMonth(periodeEnd.Month()), periodeEnd.Year())
						}
						xenditDesc = fmt.Sprintf("%s, %s", itemPrefix, periodDesc)
					} else {
						xenditDesc = fmt.Sprintf("%s jatuh tempo pembayaran tanggal %s",
							itemPrefix, dueDate.Format("02/01/2006"))
					}

					// 1. Simpan invoice dasar ke database terlebih dahulu untuk mencegah race condition
					if err := u.invoiceRepo.Create(ctx, inv); err != nil {
						u.logSystem(ctx, "ERROR", fmt.Sprintf("GenerateInvoices: Gagal menyimpan invoice dasar %s ke DB: %v", inv.InvoiceNumber, err))
						continue
					}

					// 2. Buat invoice Xendit setelah data tersimpan di DB
					xResp, xErr := u.createXenditInvoice(ctx, inv, pelanggan, nil, xenditDesc, pajak, noTelpXendit)
					if xErr == nil {
						shortURL, _ := xResp["short_url"].(string)
						if shortURL == "" {
							shortURL, _ = xResp["invoice_url"].(string)
						}
						xID, _ := xResp["id"].(string)
						if shortURL != "" {
							inv.PaymentLink = &shortURL
						}
						if xID != "" {
							inv.XenditID = &xID
						}
						inv.XenditStatus = "pending"
					} else {
						u.logSystem(ctx, "ERROR", fmt.Sprintf("GenerateInvoices: Gagal membuat Xendit invoice untuk pelanggan %d: %v", l.PelangganID, xErr))
						errMsg := xErr.Error()
						inv.XenditStatus = "failed"
						inv.XenditErrorMessage = &errMsg
					}

					// 3. Update data invoice dengan informasi Xendit
					if err := u.invoiceRepo.Update(ctx, inv); err != nil {
						u.logSystem(ctx, "ERROR", fmt.Sprintf("GenerateInvoices: Gagal mengupdate link Xendit untuk invoice %s di DB: %v", inv.InvoiceNumber, err))
					} else {
						successCount++
						l.TglInvoiceTerakhir = &today
						_ = u.langgananRepo.Update(ctx, &l)

						if inv.PaymentLink != nil {
							u.logSystem(ctx, "INFO", fmt.Sprintf("GenerateInvoices: Invoice %s dibuat sukses untuk pelanggan %s dengan payment link: %s", inv.InvoiceNumber, pelanggan.Nama, *inv.PaymentLink))
						} else {
							u.logSystem(ctx, "WARN", fmt.Sprintf("GenerateInvoices: Invoice %s disimpan sebagai draft failed (tanpa link) untuk pelanggan %s", inv.InvoiceNumber, pelanggan.Nama))
						}

						// Kirim FCM Push Notification ke aplikasi mobile pelanggan
						go u.sendCustomerInvoicePush(inv, *pelanggan)
					}
					// Tambahkan jeda 200ms untuk membatasi rate limit Xendit (max 5 request per detik)
					time.Sleep(200 * time.Millisecond)
				}
			}
		}

		if len(langganans) < limit {
			break
		}
		offset += limit
	}

	u.logSystem(ctx, "INFO", fmt.Sprintf("Scheduler 'job_generate_invoices' completed. Generated %d invoices.", successCount))
	return nil
}

func (u *billingUsecase) AutoSuspend(ctx context.Context) error {
	u.logSystem(ctx, "INFO", "Scheduler 'job_suspend_services' started. Checking for overdue invoices...")

	db := database.GetDB()
	suspendedCount := 0

	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.Local
	}
	now := time.Now().In(loc)

	if db != nil {
		limit := 500
		offset := 0

		for {
			var invoices []domain.Invoice
			err := db.WithContext(ctx).
				Preload("Pelanggan").
				Preload("Pelanggan.DataTeknis").
				Preload("Pelanggan.Langganan", "status = ?", "Aktif").
				Where("status_invoice = ?", "Belum Bayar").
				Limit(limit).
				Offset(offset).
				Order("id desc").
				Find(&invoices).Error

			if err != nil {
				u.logSystem(ctx, "ERROR", fmt.Sprintf("Failed to fetch overdue invoices: %v", err))
				return err
			}

			if len(invoices) == 0 {
				break
			}

			for _, inv := range invoices {
				// Ketentuan Manajemen:
				// 1. Masa Pembayaran: Tanggal 1 â€“ 10 setiap bulannya (meskipun jatuh tempo tercatat tgl 1).
				// 2. Isolir / Suspend: Tanggal 11 pukul 00:00:00 WIB (jika belum lunas hingga tgl 10 pukul 23:59).
				var suspendCutoffDate time.Time
				invDueDate := inv.TglJatuhTempo.In(loc)

				if invDueDate.Day() <= 10 {
					// Tagihan siklus awal bulan (tgl 1-10), isolir berlaku mulai tanggal 11 pada bulan tersebut
					suspendCutoffDate = time.Date(invDueDate.Year(), invDueDate.Month(), 11, 0, 0, 0, 0, loc)
				} else {
					// Tagihan siklus tanggal lain, isolir berlaku H+1 setelah tanggal jatuh tempo
					suspendCutoffDate = time.Date(invDueDate.Year(), invDueDate.Month(), invDueDate.Day()+1, 0, 0, 0, 0, loc)
				}

				// Jika waktu sekarang belum mencapai batas isolir (misal masih tanggal 1-10), jangan diisolir
				if now.Before(suspendCutoffDate) {
					continue
				}

				// Proteksi Kritis 1: Re-check status invoice saat ini langsung dari Master DB
				// agar tidak men-suspend pelanggan yang baru saja membayar saat batch AutoSuspend berjalan.
				var currentInvoiceStatus string
				if errCur := db.WithContext(ctx).Clauses(dbresolver.Write).
					Model(&domain.Invoice{}).
					Where("id = ? AND deleted_at IS NULL", inv.ID).
					Select("status_invoice").
					Scan(&currentInvoiceStatus).Error; errCur != nil || !strings.EqualFold(currentInvoiceStatus, "Belum Bayar") {
					continue
				}

				// Proteksi Kritis 2: Cek apakah pelanggan sudah memiliki invoice LUNAS untuk siklus/bulan yang sama
				startMonth := time.Date(invDueDate.Year(), invDueDate.Month(), 1, 0, 0, 0, 0, loc)
				endMonth := time.Date(invDueDate.Year(), invDueDate.Month()+1, 0, 23, 59, 59, 0, loc)
				var paidCount int64
				errPaid := db.WithContext(ctx).Clauses(dbresolver.Write).Model(&domain.Invoice{}).
					Where("pelanggan_id = ? AND status_invoice = ? AND id != ? AND deleted_at IS NULL", inv.PelangganID, "Lunas", inv.ID).
					Where("tgl_jatuh_tempo BETWEEN ? AND ?", startMonth, endMonth).
					Count(&paidCount).Error
				if errPaid == nil && paidCount > 0 {
					pName := ""
					if inv.Pelanggan != nil {
						pName = inv.Pelanggan.Nama
					}
					u.logSystem(ctx, "WARN", fmt.Sprintf("AutoSuspend: DIBATALKAN untuk pelanggan %s (Invoice: %s). Pelanggan sudah memiliki invoice LUNAS pada periode %s-%d. Menandai invoice duplikat ini sebagai Expired.",
						pName, inv.InvoiceNumber, invDueDate.Month().String(), invDueDate.Year()))
					_ = db.WithContext(ctx).Model(&domain.Invoice{}).Where("id = ?", inv.ID).Update("status_invoice", "Expired")
					continue
				}

				if inv.Pelanggan == nil || len(inv.Pelanggan.Langganan) == 0 {
					continue
				}

				var targetLangganan *domain.Langganan
				if inv.LanggananID != nil {
					for i := range inv.Pelanggan.Langganan {
						if inv.Pelanggan.Langganan[i].ID == *inv.LanggananID {
							targetLangganan = &inv.Pelanggan.Langganan[i]
							break
						}
					}
				}
				if targetLangganan == nil {
					targetLangganan = &inv.Pelanggan.Langganan[0]
				}

				pName := ""
				pppoeID := ""
				if inv.Pelanggan != nil {
					pName = inv.Pelanggan.Nama
					if inv.Pelanggan.DataTeknis != nil {
						pppoeID = inv.Pelanggan.DataTeknis.IDPelanggan
					}
				}

				l := targetLangganan
				l.Status = "Suspended"
				if err := u.langgananRepo.Update(ctx, l); err == nil {
					suspendedCount++
					u.logSystem(ctx, "WARN", fmt.Sprintf("AutoSuspend: Layanan pelanggan %s (PPPoE: %s, Invoice: %s, Due: %s, Cutoff: %s) DIISOLIR / SUSPENDED karena melewati batas jatuh tempo.", pName, pppoeID, inv.InvoiceNumber, invDueDate.Format("2006-01-02"), suspendCutoffDate.Format("2006-01-02")))

					// Sync to Mikrotik
					if inv.Pelanggan != nil && inv.Pelanggan.DataTeknis != nil {
						syncErr := u.triggerMikrotikUpdate(ctx, inv.Pelanggan.DataTeknis.IDPelanggan, inv.Pelanggan.DataTeknis, "Suspended")
						if syncErr != nil {
							u.logSystem(ctx, "ERROR", fmt.Sprintf("AutoSuspend: Gagal isolir Mikrotik untuk %s (PPPoE: %s): %v. Ditandai untuk retry.", pName, pppoeID, syncErr))
						} else {
							u.logSystem(ctx, "INFO", fmt.Sprintf("AutoSuspend: Berhasil isolir Mikrotik untuk user %s", pppoeID))
						}
					}
				}
			}

			if len(invoices) < limit {
				break
			}
			offset += limit
		}
	} else {
		// Fallback for unit testing where database connection is mock/nil
		invoices, _, err := u.invoiceRepo.GetAll(ctx, 5000, 0, "", "", nil)
		if err != nil {
			return err
		}

		for _, inv := range invoices {
			if inv.StatusInvoice == "Belum Bayar" {
				var suspendCutoffDate time.Time
				invDueDate := inv.TglJatuhTempo.In(loc)
				if invDueDate.Day() <= 10 {
					suspendCutoffDate = time.Date(invDueDate.Year(), invDueDate.Month(), 11, 0, 0, 0, 0, loc)
				} else {
					suspendCutoffDate = time.Date(invDueDate.Year(), invDueDate.Month(), invDueDate.Day()+1, 0, 0, 0, 0, loc)
				}

				if now.Before(suspendCutoffDate) {
					continue
				}

				// Proteksi fallback: Cek apakah ada invoice LUNAS untuk pelanggan pada periode siklus yang sama
				existingPaid, _ := u.invoiceRepo.GetInvoiceByPelangganAndDueDateRange(ctx, inv.PelangganID,
					time.Date(invDueDate.Year(), invDueDate.Month(), 1, 0, 0, 0, 0, loc),
					time.Date(invDueDate.Year(), invDueDate.Month()+1, 0, 23, 59, 59, 0, loc))
				if existingPaid != nil && existingPaid.ID != inv.ID && strings.EqualFold(existingPaid.StatusInvoice, "Lunas") {
					continue
				}

				var l *domain.Langganan
				if inv.LanggananID != nil {
					l, _ = u.langgananRepo.GetByID(ctx, *inv.LanggananID)
				}
				if l == nil && u.pelangganRepo != nil {
					pelanggan, err := u.pelangganRepo.GetByID(ctx, inv.PelangganID)
					if err == nil && pelanggan != nil && len(pelanggan.Langganan) > 0 {
						l = &pelanggan.Langganan[0]
					}
				}
				if l == nil {
					// Last resort fallback (needed for legacy unit tests and older mock repositories)
					l, _ = u.langgananRepo.GetByID(ctx, inv.PelangganID)
				}
				if l != nil && l.Status == "Aktif" {
					l.Status = "Suspended"
					if err := u.langgananRepo.Update(ctx, l); err == nil {
						suspendedCount++
						pName := ""
						pppoeID := ""
						if l.Pelanggan != nil {
							pName = l.Pelanggan.Nama
							if l.Pelanggan.DataTeknis != nil {
								pppoeID = l.Pelanggan.DataTeknis.IDPelanggan
							}
						}
						u.logSystem(ctx, "WARN", fmt.Sprintf("AutoSuspend: Layanan pelanggan %s (PPPoE: %s, Invoice: %s) DIISOLIR / SUSPENDED.", pName, pppoeID, inv.InvoiceNumber))

						if l.Pelanggan != nil && l.Pelanggan.DataTeknis != nil {
							_ = u.triggerMikrotikUpdate(ctx, l.Pelanggan.DataTeknis.IDPelanggan, l.Pelanggan.DataTeknis, "Suspended")
						}
					}
				}
			}
		}
	}

	u.logSystem(ctx, "INFO", fmt.Sprintf("Scheduler 'job_suspend_services' completed. Suspended %d overdue services.", suspendedCount))
	return nil
}

func (u *billingUsecase) getXenditInvoice(ctx context.Context, xenditID string, pelanggan *domain.Pelanggan) (map[string]interface{}, error) {
	if u.cfg == nil {
		return nil, errors.New("xendit config is nil (unit testing)")
	}
	var keyName, idBrand, brandName string
	if pelanggan != nil {
		if pelanggan.IDBrand != nil {
			idBrand = *pelanggan.IDBrand
		}
		if pelanggan.HargaLayanan != nil {
			keyName = pelanggan.HargaLayanan.XenditKeyName
			brandName = pelanggan.HargaLayanan.Brand
		}
	}
	xenditApiKey := u.cfg.GetXenditApiKey(keyName, idBrand, brandName)

	if xenditApiKey == "" {
		return nil, errors.New("xendit API key not configured")
	}

	url := u.cfg.XenditApiUrl + "/" + xenditID
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}

	auth := base64.StdEncoding.EncodeToString([]byte(xenditApiKey + ":"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Basic "+auth)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("xendit API error (%d): %s", resp.StatusCode, string(body))
	}

	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	return result, nil
}

func (u *billingUsecase) VerifyPayments(ctx context.Context) error {
	u.logSystem(ctx, "INFO", "Scheduler 'job_verify_payments' started. Checking Xendit status...")

	// 1. Fetch pending invoices (Belum Bayar)
	invoices1, _, err1 := u.invoiceRepo.GetAll(ctx, 1000, 0, "", "Belum Bayar", nil)
	if err1 != nil {
		u.logSystem(ctx, "ERROR", fmt.Sprintf("VerifyPayments failed to fetch pending invoices: %v", err1))
		return err1
	}

	// 2. Fetch expired invoices (Expired)
	invoices2, _, err2 := u.invoiceRepo.GetAll(ctx, 1000, 0, "", "Expired", nil)
	if err2 != nil {
		u.logSystem(ctx, "ERROR", fmt.Sprintf("VerifyPayments failed to fetch expired invoices: %v", err2))
		return err2
	}

	var invoices []domain.Invoice
	invoices = append(invoices, invoices1...)
	invoices = append(invoices, invoices2...)

	verifiedCount := 0
	for _, inv := range invoices {
		if inv.XenditID == nil || *inv.XenditID == "" {
			continue
		}
		if inv.XenditStatus == "not_found" {
			continue
		}

		// Preload/get pelanggan full relation if not preloaded (GetAll preloads Pelanggan)
		pelanggan := inv.Pelanggan
		if pelanggan == nil && u.pelangganRepo != nil {
			p, err := u.pelangganRepo.GetByID(ctx, inv.PelangganID)
			if err == nil {
				pelanggan = p
				inv.Pelanggan = p
			}
		} else if pelanggan != nil && pelanggan.DataTeknis == nil && u.dataTeknisRepo != nil {
			dt, err := u.dataTeknisRepo.GetByPelangganID(ctx, inv.PelangganID)
			if err == nil && dt != nil {
				pelanggan.DataTeknis = dt
				inv.Pelanggan.DataTeknis = dt
			}
		}

		xResp, err := u.getXenditInvoice(ctx, *inv.XenditID, pelanggan)
		if err != nil {
			if strings.Contains(err.Error(), "INVOICE_NOT_FOUND_ERROR") {
				inv.XenditStatus = "not_found"
				_ = u.invoiceRepo.Update(ctx, &inv)
				u.logSystem(ctx, "WARN", fmt.Sprintf("VerifyPayments: Invoice %s (Xendit ID: %s) tidak ditemukan di Xendit (404). Ditandai 'not_found' agar tidak dicek ulang setiap jam.", inv.InvoiceNumber, *inv.XenditID))
				continue
			}
			u.logSystem(ctx, "ERROR", fmt.Sprintf("VerifyPayments: Gagal fetch status Xendit untuk Invoice %s (Xendit ID: %s): %v", inv.InvoiceNumber, *inv.XenditID, err))
			continue
		}

		status, _ := xResp["status"].(string)
		if status == "PAID" || status == "SETTLED" {
			paidAmount, _ := xResp["amount"].(float64)
			if pAmt, ok := xResp["paid_amount"].(float64); ok && pAmt > 0 {
				paidAmount = pAmt
			}

			paidAtStr, _ := xResp["paid_at"].(string)
			paidAt, _ := time.Parse(time.RFC3339, paidAtStr)
			if paidAt.IsZero() {
				paidAt = time.Now()
			}

			u.logSystem(ctx, "INFO", fmt.Sprintf("VerifyPayments: Invoice %s terdeteksi PAID di Xendit. Memproses pembayaran...", inv.InvoiceNumber))

			err = u.processSuccessfulPayment(ctx, &inv, paidAmount, paidAt)
			if err != nil {
				u.logSystem(ctx, "ERROR", fmt.Sprintf("VerifyPayments: Gagal memproses pembayaran untuk Invoice %s: %v", inv.InvoiceNumber, err))
				continue
			}
			verifiedCount++
		} else if status == "EXPIRED" && inv.StatusInvoice != "Expired" {
			u.logSystem(ctx, "INFO", fmt.Sprintf("VerifyPayments: Invoice %s terdeteksi EXPIRED di Xendit. Mengubah status lokal...", inv.InvoiceNumber))
			inv.StatusInvoice = "Expired"
			_ = u.invoiceRepo.Update(ctx, &inv)
		}
	}

	u.logSystem(ctx, "INFO", fmt.Sprintf("Scheduler 'job_verify_payments' completed. Processed %d missed payments.", verifiedCount))
	return nil
}

// --- Reports ---

func (u *billingUsecase) GetRevenueReport(ctx context.Context, params *domain.RevenueReportParams) (*domain.RevenueReportResponse, error) {
	return u.invoiceRepo.GetRevenueReport(ctx, params)
}

func (u *billingUsecase) GetRevenueReportDetails(ctx context.Context, params *domain.RevenueReportParams) ([]domain.InvoiceReportItem, error) {
	return u.invoiceRepo.GetRevenueReportDetails(ctx, params)
}

// --- Portability ---

func fetchInvoiceCounts(ctx context.Context) map[uint64]int64 {
	invoiceCounts := make(map[uint64]int64)
	db := database.GetDB()
	if db != nil {
		type InvCount struct {
			PelangganID uint64 `gorm:"column:pelanggan_id"`
			Total       int64  `gorm:"column:total"`
		}
		var counts []InvCount
		if err := db.WithContext(ctx).Table("invoices").Select("pelanggan_id, COUNT(*) as total").Group("pelanggan_id").Scan(&counts).Error; err == nil {
			for _, c := range counts {
				invoiceCounts[c.PelangganID] += c.Total
			}
		}
		var archiveCounts []InvCount
		if err := db.WithContext(ctx).Table("invoices_archive").Select("pelanggan_id, COUNT(*) as total").Group("pelanggan_id").Scan(&archiveCounts).Error; err == nil {
			for _, c := range archiveCounts {
				invoiceCounts[c.PelangganID] += c.Total
			}
		}
	}
	return invoiceCounts
}

func determineIsNewUser(l domain.Langganan, startOfMonth, endOfMonth, today time.Time, invoiceCounts map[uint64]int64) bool {
	// 1. Jika pelanggan sudah pernah memiliki lebih dari 1 invoice (misal sudah 2, 5, 10 kali invoice otomatis/lunas),
	// maka secara absolut mereka BUKAN user baru.
	if l.PelangganID > 0 && invoiceCounts != nil && invoiceCounts[l.PelangganID] > 1 {
		return false
	}

	// 2. Tentukan tanggal acuan bergabung/pemasangan (prioritas: tgl_instalasi fisik -> pelanggan.created_at -> langganan.created_at)
	var joinDate *time.Time
	if l.Pelanggan != nil && l.Pelanggan.TglInstalasi != nil {
		joinDate = l.Pelanggan.TglInstalasi
	} else if l.Pelanggan != nil && l.Pelanggan.CreatedAt != nil {
		joinDate = l.Pelanggan.CreatedAt
	} else if l.CreatedAt != nil {
		joinDate = l.CreatedAt
	}

	if joinDate != nil {
		// Terdaftar / dipasang di bulan berjalan
		if (joinDate.After(startOfMonth) || joinDate.Equal(startOfMonth)) && joinDate.Before(endOfMonth) {
			return true
		}
		// Atau baru dipasang dalam rentang 35 hari terakhir
		diffHours := today.Sub(*joinDate).Hours()
		if diffHours >= 0 && diffHours <= 24*35 && joinDate.Before(today.Add(24*time.Hour)) {
			return true
		}
	}
	return false
}

func (u *billingUsecase) ExportLangganan(ctx context.Context, format string, filters domain.LanggananFilterParams) ([]byte, string, error) {
	headers := []string{"ID", "Nama Pelanggan", "No. Telepon", "Alamat", "Brand", "Paket", "Status", "Kategori User", "Harga Awal", "Jatuh Tempo", "Mulai Langganan", "Tanggal Berhenti", "Alasan Berhenti", "Metode"}
	limit := 1000
	offset := 0
	today := time.Now()
	startOfMonth := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location())
	endOfMonth := startOfMonth.AddDate(0, 1, 0)
	invoiceCounts := fetchInvoiceCounts(ctx)

	brandMap := make(map[string]string)
	db := database.GetDB()
	if db != nil {
		var brands []domain.HargaLayanan
		if err := db.WithContext(ctx).Find(&brands).Error; err == nil {
			for _, b := range brands {
				if b.IDBrand != "" && b.Brand != "" {
					brandMap[strings.ToLower(b.IDBrand)] = b.Brand
					brandMap[strings.ToLower(b.Brand)] = b.Brand
				}
			}
		}
	}

	getBrandName := func(raw *string) string {
		if raw == nil || *raw == "" {
			return ""
		}
		if name, ok := brandMap[strings.ToLower(*raw)]; ok {
			return name
		}
		return *raw
	}

	if format == "excel" {
		f := excelize.NewFile()
		s := "Langganan"
		f.SetSheetName("Sheet1", s)
		for i, h := range headers {
			cell, _ := excelize.CoordinatesToCellName(i+1, 1)
			f.SetCellValue(s, cell, h)
		}

		row := 2
		for {
			chunk, _, err := u.langgananRepo.GetAll(ctx, limit, offset, filters)
			if err != nil {
				return nil, "", err
			}
			if len(chunk) == 0 {
				break
			}

			for _, l := range chunk {
				pName, pPhone, addr, pkName, brandName := "", "", "", "", ""
				if l.Pelanggan != nil {
					pName = l.Pelanggan.Nama
					pPhone = l.Pelanggan.NoTelp
					addr = l.Pelanggan.Alamat
					brandName = getBrandName(l.Pelanggan.IDBrand)
				}
				if l.PaketLayanan != nil {
					pkName = l.PaketLayanan.NamaPaket
				}
				jt, sm, tb, al := "", "", "", ""
				effectiveDueDate := l.TglJatuhTempoPembayaran
				if effectiveDueDate == nil {
					effectiveDueDate = l.TglJatuhTempo
				}
				if effectiveDueDate != nil {
					jt = effectiveDueDate.Format("2006-01-02")
				}
				if l.TglMulaiLangganan != nil {
					sm = l.TglMulaiLangganan.Format("2006-01-02")
				}
				if l.TglBerhenti != nil {
					tb = l.TglBerhenti.Format("2006-01-02")
				}
				if l.AlasanBerhenti != nil {
					al = *l.AlasanBerhenti
				}
				h := 0.0
				if l.HargaAwal != nil {
					h = *l.HargaAwal
				}

				userCategory := "Existing User"
				if determineIsNewUser(l, startOfMonth, endOfMonth, today, invoiceCounts) {
					userCategory = "New User"
				}

				vals := []interface{}{l.ID, pName, pPhone, addr, brandName, pkName, l.Status, userCategory, h, jt, sm, tb, al, l.MetodePembayaran}
				for c, v := range vals {
					cell, _ := excelize.CoordinatesToCellName(c+1, row)
					f.SetCellValue(s, cell, v)
				}
				row++
			}

			offset += limit
			if len(chunk) < limit {
				break
			}
		}

		buf, _ := f.WriteToBuffer()
		return buf.Bytes(), "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", nil
	} else {
		buf := new(bytes.Buffer)
		w := csv.NewWriter(buf)
		w.Comma = ';'
		w.Write(headers)

		for {
			chunk, _, err := u.langgananRepo.GetAll(ctx, limit, offset, filters)
			if err != nil {
				return nil, "", err
			}
			if len(chunk) == 0 {
				break
			}

			for _, l := range chunk {
				n, pPhone, addr, pk, brandName := "", "", "", "", ""
				if l.Pelanggan != nil {
					n = l.Pelanggan.Nama
					pPhone = l.Pelanggan.NoTelp
					addr = l.Pelanggan.Alamat
					brandName = getBrandName(l.Pelanggan.IDBrand)
				}
				if l.PaketLayanan != nil {
					pk = l.PaketLayanan.NamaPaket
				}
				jt, sm, tb, al := "", "", "", ""
				effectiveDueDate := l.TglJatuhTempoPembayaran
				if effectiveDueDate == nil {
					effectiveDueDate = l.TglJatuhTempo
				}
				if effectiveDueDate != nil {
					jt = effectiveDueDate.Format("2006-01-02")
				}
				if l.TglMulaiLangganan != nil {
					sm = l.TglMulaiLangganan.Format("2006-01-02")
				}
				if l.TglBerhenti != nil {
					tb = l.TglBerhenti.Format("2006-01-02")
				}
				if l.AlasanBerhenti != nil {
					al = *l.AlasanBerhenti
				}
				hStr := "0"
				if l.HargaAwal != nil {
					hStr = fmt.Sprintf("%.2f", *l.HargaAwal)
				}

				userCategory := "Existing User"
				if determineIsNewUser(l, startOfMonth, endOfMonth, today, invoiceCounts) {
					userCategory = "New User"
				}

				w.Write([]string{fmt.Sprintf("%d", l.ID), n, pPhone, addr, brandName, pk, l.Status, userCategory, hStr, jt, sm, tb, al, l.MetodePembayaran})
			}

			offset += limit
			if len(chunk) < limit {
				break
			}
		}

		w.Flush()
		return buf.Bytes(), "text/csv", nil
	}
}

func (u *billingUsecase) ExportLanggananMultiSheet(ctx context.Context) ([]byte, string, error) {
	f := excelize.NewFile()
	today := time.Now()
	limit := 1000
	invoiceCounts := fetchInvoiceCounts(ctx)

	brandMap := make(map[string]string)
	db := database.GetDB()
	if db != nil {
		var brands []domain.HargaLayanan
		if err := db.WithContext(ctx).Find(&brands).Error; err == nil {
			for _, b := range brands {
				if b.IDBrand != "" && b.Brand != "" {
					brandMap[strings.ToLower(b.IDBrand)] = b.Brand
					brandMap[strings.ToLower(b.Brand)] = b.Brand
				}
			}
		}
	}

	getBrandName := func(raw *string) string {
		if raw == nil || *raw == "" {
			return ""
		}
		if name, ok := brandMap[strings.ToLower(*raw)]; ok {
			return name
		}
		return *raw
	}

	// 1. DAFTAR LANGGANAN
	s1 := "Daftar Langganan"
	f.SetSheetName("Sheet1", s1)
	headers1 := []string{"ID", "Nama Pelanggan", "No. Telepon", "Alamat", "Brand", "Paket", "Status", "Kategori User", "Harga Awal", "Jatuh Tempo", "Mulai Langganan", "Tanggal Berhenti", "Alasan Berhenti", "Metode"}
	for i, h := range headers1 {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(s1, cell, h)
	}

	type StoppedUser struct {
		ID             uint64
		Nama           string
		NoTelp         string
		Alamat         string
		Brand          string
		Paket          string
		MulaiLangganan string
		TglBerhenti    string
		AlasanBerhenti string
	}

	type NewUserInfo struct {
		ID             uint64
		Nama           string
		NoTelp         string
		Alamat         string
		Brand          string
		Paket          string
		Status         string
		Harga          float64
		JatuhTempo     string
		MulaiLangganan string
		Metode         string
	}

	type PasangBerhentiInfo struct {
		ID             uint64
		Nama           string
		NoTelp         string
		Alamat         string
		Brand          string
		Paket          string
		Status         string
		TanggalPasang  string
		MulaiLangganan string
		TglBerhenti    string
		AlasanBerhenti string
	}

	var totalAktif, totalSuspended, totalBerhenti, totalLangganan int64
	var totalNewUsersThisMonth, totalStoppedThisMonth int64
	var stoppedUsers []StoppedUser
	var newUsers []NewUserInfo
	var pasangBerhentiList []PasangBerhentiInfo

	startOfMonth := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location())
	endOfMonth := startOfMonth.AddDate(0, 1, 0)

	offset1 := 0
	row1 := 2
	for {
		ls, _, err := u.langgananRepo.GetAll(ctx, limit, offset1, domain.LanggananFilterParams{})
		if err != nil {
			return nil, "", err
		}
		if len(ls) == 0 {
			break
		}

		for _, l := range ls {
			totalLangganan++
			if l.Status == "Aktif" {
				totalAktif++
			} else if l.Status == "Suspended" {
				totalSuspended++
			} else if l.Status == "Berhenti" {
				totalBerhenti++
			}

			pName, pPhone, addr, brandName := "", "", "", ""
			if l.Pelanggan != nil {
				pName = l.Pelanggan.Nama
				pPhone = l.Pelanggan.NoTelp
				addr = l.Pelanggan.Alamat
				brandName = getBrandName(l.Pelanggan.IDBrand)
			}
			pkName := ""
			if l.PaketLayanan != nil {
				pkName = l.PaketLayanan.NamaPaket
			}
			jt, sm, tb, al := "", "", "", ""
			effectiveDueDate := l.TglJatuhTempoPembayaran
			if effectiveDueDate == nil {
				effectiveDueDate = l.TglJatuhTempo
			}
			if effectiveDueDate != nil {
				jt = effectiveDueDate.Format("2006-01-02")
			}
			if l.TglMulaiLangganan != nil {
				sm = l.TglMulaiLangganan.Format("2006-01-02")
			}
			if l.TglBerhenti != nil {
				tb = l.TglBerhenti.Format("2006-01-02")
			}
			if l.AlasanBerhenti != nil {
				al = *l.AlasanBerhenti
			}
			tglPasang := sm
			if l.Pelanggan != nil && l.Pelanggan.TglInstalasi != nil {
				tglPasang = l.Pelanggan.TglInstalasi.Format("2006-01-02")
			}
			pasangBerhentiList = append(pasangBerhentiList, PasangBerhentiInfo{
				ID:             l.ID,
				Nama:           pName,
				NoTelp:         pPhone,
				Alamat:         addr,
				Brand:          brandName,
				Paket:          pkName,
				Status:         l.Status,
				TanggalPasang:  tglPasang,
				MulaiLangganan: sm,
				TglBerhenti:    tb,
				AlasanBerhenti: al,
			})
			h := 0.0
			if l.HargaAwal != nil {
				h = *l.HargaAwal
			}

			// Determine if New User
			userCategory := "Existing User"
			isNew := determineIsNewUser(l, startOfMonth, endOfMonth, today, invoiceCounts)
			if isNew {
				userCategory = "New User"
				totalNewUsersThisMonth++
			}

			if isNew {
				newUsers = append(newUsers, NewUserInfo{
					ID:             l.ID,
					Nama:           pName,
					NoTelp:         pPhone,
					Alamat:         addr,
					Brand:          brandName,
					Paket:          pkName,
					Status:         l.Status,
					Harga:          h,
					JatuhTempo:     jt,
					MulaiLangganan: sm,
					Metode:         l.MetodePembayaran,
				})
			}

			if l.Status == "Berhenti" || tb != "" {
				if l.TglBerhenti != nil && (l.TglBerhenti.After(startOfMonth) || l.TglBerhenti.Equal(startOfMonth)) && l.TglBerhenti.Before(endOfMonth) {
					totalStoppedThisMonth++
				}
				stoppedUsers = append(stoppedUsers, StoppedUser{
					ID:             l.ID,
					Nama:           pName,
					NoTelp:         pPhone,
					Alamat:         addr,
					Brand:          brandName,
					Paket:          pkName,
					MulaiLangganan: sm,
					TglBerhenti:    tb,
					AlasanBerhenti: al,
				})
			}

			vals := []interface{}{l.ID, pName, pPhone, addr, brandName, pkName, l.Status, userCategory, h, jt, sm, tb, al, l.MetodePembayaran}
			for c, v := range vals {
				cell, _ := excelize.CoordinatesToCellName(c+1, row1)
				f.SetCellValue(s1, cell, v)
			}
			row1++
		}

		offset1 += limit
		if len(ls) < limit {
			break
		}
	}

	// 2. USER BARU (NEW USER) SHEET
	sNew := "User Baru (New User)"
	f.NewSheet(sNew)
	headersNew := []string{"ID", "Nama Pelanggan", "No. Telepon", "Alamat", "Brand", "Paket", "Status", "Harga Awal", "Jatuh Tempo", "Mulai Langganan", "Metode"}
	for i, h := range headersNew {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(sNew, cell, h)
	}
	for i, uNew := range newUsers {
		vals := []interface{}{uNew.ID, uNew.Nama, uNew.NoTelp, uNew.Alamat, uNew.Brand, uNew.Paket, uNew.Status, uNew.Harga, uNew.JatuhTempo, uNew.MulaiLangganan, uNew.Metode}
		for c, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(c+1, i+2)
			f.SetCellValue(sNew, cell, v)
		}
	}

	// 3. USER BERHENTI SHEET
	sStopped := "User Berhenti"
	f.NewSheet(sStopped)
	headersStopped := []string{"ID", "Nama Pelanggan", "No. Telepon", "Alamat", "Brand", "Paket", "Mulai Langganan", "Tanggal Berhenti", "Alasan Berhenti"}
	for i, h := range headersStopped {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(sStopped, cell, h)
	}
	for i, uStop := range stoppedUsers {
		vals := []interface{}{uStop.ID, uStop.Nama, uStop.NoTelp, uStop.Alamat, uStop.Brand, uStop.Paket, uStop.MulaiLangganan, uStop.TglBerhenti, uStop.AlasanBerhenti}
		for c, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(c+1, i+2)
			f.SetCellValue(sStopped, cell, v)
		}
	}

	// 4. LAPORAN PASANG & BERHENTI (AUDIT FINANCE)
	sLifecycle := "Laporan Pasang & Berhenti"
	f.NewSheet(sLifecycle)
	headersLifecycle := []string{"ID", "Nama Pelanggan", "No. Telepon", "Alamat", "Brand", "Paket", "Status", "Tanggal Pasang", "Mulai Langganan", "Tanggal Berhenti", "Alasan Berhenti"}
	for i, h := range headersLifecycle {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(sLifecycle, cell, h)
	}
	for i, pb := range pasangBerhentiList {
		vals := []interface{}{pb.ID, pb.Nama, pb.NoTelp, pb.Alamat, pb.Brand, pb.Paket, pb.Status, pb.TanggalPasang, pb.MulaiLangganan, pb.TglBerhenti, pb.AlasanBerhenti}
		for c, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(c+1, i+2)
			f.SetCellValue(sLifecycle, cell, v)
		}
	}

	// 5. DATA TEKNIS
	s2 := "Data Teknis"
	f.NewSheet(s2)
	headers2 := []string{"ID Pelanggan", "PPPoE User", "Profile", "IP Address", "VLAN", "OLT", "PON/OTB/ODC", "SN", "ONU Power"}
	for i, h := range headers2 {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(s2, cell, h)
	}

	offset2 := 0
	row2 := 2
	for {
		dts, _, err := u.dataTeknisRepo.GetAll(ctx, offset2, limit, "", "", "", "", nil, nil)
		if err != nil {
			return nil, "", err
		}
		if len(dts) == 0 {
			break
		}

		for _, d := range dts {
			prof, ip, vlan, olt, sn := "", "", "", "", ""
			if d.ProfilePppoe != nil {
				prof = *d.ProfilePppoe
			}
			if d.IPPelanggan != nil {
				ip = *d.IPPelanggan
			}
			if d.IDVlan != nil {
				vlan = *d.IDVlan
			}
			if d.Olt != nil {
				olt = *d.Olt
			}
			if d.Sn != nil {
				sn = *d.Sn
			}
			pon, otb, odc := 0, 0, 0
			if d.Pon != nil {
				pon = *d.Pon
			}
			if d.Otb != nil {
				otb = *d.Otb
			}
			if d.Odc != nil {
				odc = *d.Odc
			}
			infra := fmt.Sprintf("PON: %d, OTB: %d, ODC: %d", pon, otb, odc)
			pwr := 0
			if d.OnuPower != nil {
				pwr = *d.OnuPower
			}

			vals := []interface{}{d.IDPelanggan, d.IDPelanggan, prof, ip, vlan, olt, infra, sn, pwr}
			for c, v := range vals {
				cell, _ := excelize.CoordinatesToCellName(c+1, row2)
				f.SetCellValue(s2, cell, v)
			}
			row2++
		}

		offset2 += limit
		if len(dts) < limit {
			break
		}
	}

	// 5. RIWAYAT INVOICE (RIWAYAT PEMBAYARAN)
	s3 := "Riwayat Invoice"
	f.NewSheet(s3)
	headers3 := []string{"No Invoice", "Pelanggan", "Total Tagihan", "Status", "Tgl Invoice", "Tgl Lunas", "Metode Bayar"}
	for i, h := range headers3 {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(s3, cell, h)
	}

	offset3 := 0
	row3 := 2
	for {
		invs, _, err := u.invoiceRepo.GetAll(ctx, limit, offset3, "", "", nil)
		if err != nil {
			return nil, "", err
		}
		if len(invs) == 0 {
			break
		}

		for _, inv := range invs {
			pName := ""
			if inv.Pelanggan != nil {
				pName = inv.Pelanggan.Nama
			}
			tglInv := inv.TglInvoice.Format("2006-01-02")
			tglLunas := ""
			if inv.PaidAt != nil {
				tglLunas = inv.PaidAt.Format("2006-01-02")
			}

			vals := []interface{}{inv.InvoiceNumber, pName, inv.TotalHarga, inv.StatusInvoice, tglInv, tglLunas, inv.MetodePembayaran}
			for c, v := range vals {
				cell, _ := excelize.CoordinatesToCellName(c+1, row3)
				f.SetCellValue(s3, cell, v)
			}
			row3++
		}

		offset3 += limit
		if len(invs) < limit {
			break
		}
	}

	// 6. STATISTIK & RINGKASAN
	s4 := "Statistik & Ringkasan"
	f.NewSheet(s4)
	f.SetCellValue(s4, "A1", "RINGKASAN OPERASIONAL & KEUANGAN")
	f.SetCellValue(s4, "A2", "Generated At:")
	f.SetCellValue(s4, "B2", today.Format("2006-01-02 15:04:05"))

	f.SetCellValue(s4, "A4", "STATUS LANGGANAN")
	f.SetCellValue(s4, "A5", "Aktif")
	f.SetCellValue(s4, "B5", totalAktif)
	f.SetCellValue(s4, "A6", "Suspended")
	f.SetCellValue(s4, "B6", totalSuspended)
	f.SetCellValue(s4, "A7", "Berhenti")
	f.SetCellValue(s4, "B7", totalBerhenti)
	f.SetCellValue(s4, "A8", "TOTAL")
	f.SetCellValue(s4, "B8", totalLangganan)

	f.SetCellValue(s4, "A10", "STATISTIK PERIODE INI (AUDIT FINANCE)")
	f.SetCellValue(s4, "A11", "New User (Bulan Ini)")
	f.SetCellValue(s4, "B11", totalNewUsersThisMonth)
	f.SetCellValue(s4, "A12", "User Berhenti (Bulan Ini)")
	f.SetCellValue(s4, "B12", totalStoppedThisMonth)

	// Rincian Daftar User Berhenti di Sheet Statistik
	f.SetCellValue(s4, "A14", "DAFTAR DETAIL PELANGGAN BERHENTI (AUDIT FINANCE)")
	auditHeaders := []string{"No", "ID", "Nama Pelanggan", "Alamat", "Brand", "Paket", "Mulai Langganan", "Tanggal Berhenti", "Alasan Berhenti"}
	for i, h := range auditHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, 15)
		f.SetCellValue(s4, cell, h)
	}
	for i, uStop := range stoppedUsers {
		vals := []interface{}{i + 1, uStop.ID, uStop.Nama, uStop.Alamat, uStop.Brand, uStop.Paket, uStop.MulaiLangganan, uStop.TglBerhenti, uStop.AlasanBerhenti}
		for c, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(c+1, i+16)
			f.SetCellValue(s4, cell, v)
		}
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", nil
}

func (u *billingUsecase) ImportLanggananFromCSV(ctx context.Context, content string) (int, error) {
	rows, err := utils.ParseCSV(content)
	if err != nil || len(rows) < 2 {
		return 0, errors.New("invalid csv format")
	}

	header := rows[0]
	colMap := make(map[string]int)
	for i, name := range header {
		colMap[utils.NormalizeCSVHeader(name)] = i
		colMap[strings.ToLower(strings.TrimSpace(name))] = i
	}

	successCount := 0
	for i := 1; i < len(rows); i++ {
		row := rows[i]
		if len(row) == 0 {
			continue
		}

		getV := func(k string) string {
			if idx, ok := colMap[k]; ok && idx < len(row) {
				return strings.TrimSpace(row[idx])
			}
			return ""
		}

		email := getV("email pelanggan")
		if email == "" {
			email = getV("email")
		} // fallback

		if email == "" {
			continue
		}

		p, _ := u.pelangganRepo.GetByEmail(ctx, email)
		if p != nil {
			// Check if already has active langganan
			// We can simplify and just create if not exists
			paketIDStr := getV("id paket")
			paketID, _ := strconv.ParseUint(paketIDStr, 10, 64)
			if paketID == 0 {
				paketID = 1
			} // Default package

			lang := &domain.Langganan{
				PelangganID:      p.ID,
				PaketLayananID:   paketID,
				Status:           "Aktif",
				MetodePembayaran: "Otomatis",
			}

			if err := u.langgananRepo.Create(ctx, lang); err == nil {
				successCount++
			}
		}
	}
	return successCount, nil
}

func (u *billingUsecase) ExportInvoices(ctx context.Context, format string, search, status string, pelangganID *uint64) ([]byte, string, error) {
	headers := []string{"ID", "Invoice Number", "Pelanggan", "Deskripsi", "No. Telepon", "Alamat", "Total", "Status", "Tgl Invoice", "Tgl Lunas"}
	limit := 1000
	offset := 0

	if format == "excel" {
		f := excelize.NewFile()
		sheet := "Invoices"
		f.SetSheetName("Sheet1", sheet)
		for i, h := range headers {
			cell, _ := excelize.CoordinatesToCellName(i+1, 1)
			f.SetCellValue(sheet, cell, h)
		}

		row := 2
		for {
			invoices, _, err := u.invoiceRepo.GetAll(ctx, limit, offset, search, status, pelangganID)
			if err != nil {
				return nil, "", err
			}
			if len(invoices) == 0 {
				break
			}

			for _, inv := range invoices {
				pName, pPhone, addr := "", "", ""
				if inv.Pelanggan != nil {
					pName = inv.Pelanggan.Nama
					pPhone = inv.Pelanggan.NoTelp
					addr = inv.Pelanggan.Alamat
				}
				desc := "Biaya berlangganan internet"
				if inv.Langganan != nil && inv.Langganan.PaketLayanan != nil && inv.Langganan.PaketLayanan.Kecepatan > 0 {
					desc = fmt.Sprintf("Biaya berlangganan internet up to %d Mbps", inv.Langganan.PaketLayanan.Kecepatan)
				}
				tglInv := inv.TglInvoice.Format("2006-01-02")
				tglLunas := ""
				if inv.PaidAt != nil {
					tglLunas = inv.PaidAt.Format("2006-01-02")
				}

				vals := []interface{}{inv.ID, inv.InvoiceNumber, pName, desc, pPhone, addr, inv.TotalHarga, inv.StatusInvoice, tglInv, tglLunas}
				for c, v := range vals {
					cell, _ := excelize.CoordinatesToCellName(c+1, row)
					f.SetCellValue(sheet, cell, v)
				}
				row++
			}

			offset += limit
			if len(invoices) < limit {
				break
			}
		}

		buf, _ := f.WriteToBuffer()
		return buf.Bytes(), "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", nil
	} else {
		buf := new(bytes.Buffer)
		w := csv.NewWriter(buf)
		w.Comma = ';'
		w.Write(headers)

		for {
			invoices, _, err := u.invoiceRepo.GetAll(ctx, limit, offset, search, status, pelangganID)
			if err != nil {
				return nil, "", err
			}
			if len(invoices) == 0 {
				break
			}

			for _, inv := range invoices {
				pName, pPhone, addr := "", "", ""
				if inv.Pelanggan != nil {
					pName = inv.Pelanggan.Nama
					pPhone = inv.Pelanggan.NoTelp
					addr = inv.Pelanggan.Alamat
				}
				desc := "Biaya berlangganan internet"
				if inv.Langganan != nil && inv.Langganan.PaketLayanan != nil && inv.Langganan.PaketLayanan.Kecepatan > 0 {
					desc = fmt.Sprintf("Biaya berlangganan internet up to %d Mbps", inv.Langganan.PaketLayanan.Kecepatan)
				}
				tglInv := inv.TglInvoice.Format("2006-01-02")
				tglLunas := ""
				if inv.PaidAt != nil {
					tglLunas = inv.PaidAt.Format("2006-01-02")
				}

				w.Write([]string{
					fmt.Sprintf("%d", inv.ID),
					inv.InvoiceNumber,
					pName,
					desc,
					pPhone,
					addr,
					fmt.Sprintf("%.0f", inv.TotalHarga),
					inv.StatusInvoice,
					tglInv,
					tglLunas,
				})
			}

			offset += limit
			if len(invoices) < limit {
				break
			}
		}

		w.Flush()
		return buf.Bytes(), "text/csv", nil
	}
}

func (u *billingUsecase) ExportPaymentLinksExcel(ctx context.Context, filters map[string]string) ([]byte, error) {
	return u.invoiceRepo.ExportPaymentLinksExcel(ctx, filters)
}

func (u *billingUsecase) ArchiveOldInvoices(ctx context.Context) error {
	logger.Info("Starting auto-archiving of old invoices...")

	// Start transaction
	db := database.GetDB()
	if db == nil {
		return fmt.Errorf("database connection not initialized")
	}

	tx := db.WithContext(ctx).Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// Find invoices older than 3 months with status Lunas or Expired
	threeMonthsAgo := time.Now().AddDate(0, -3, 0)
	var oldInvoices []domain.Invoice

	if err := tx.Where("tgl_invoice < ? AND status_invoice IN ?", threeMonthsAgo, []string{"Lunas", "Expired"}).Find(&oldInvoices).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to fetch old invoices: %w", err)
	}

	if len(oldInvoices) == 0 {
		logger.Info("No invoices to archive at this time.")
		return tx.Commit().Error
	}

	logger.Info("Found %d invoices to archive.", len(oldInvoices))

	// Map and insert into archive table
	var archives []domain.InvoiceArchive
	for _, inv := range oldInvoices {
		archives = append(archives, domain.InvoiceArchive{
			InvoiceNumber:      inv.InvoiceNumber,
			PelangganID:        inv.PelangganID,
			LanggananID:        inv.LanggananID,
			IDPelanggan:        inv.IDPelanggan,
			Brand:              inv.Brand,
			NoTelp:             inv.NoTelp,
			Email:              inv.Email,
			TotalHarga:         inv.TotalHarga,
			TglInvoice:         inv.TglInvoice,
			TglJatuhTempo:      inv.TglJatuhTempo,
			StatusInvoice:      inv.StatusInvoice,
			PaymentLink:        inv.PaymentLink,
			MetodePembayaran:   inv.MetodePembayaran,
			ExpiryDate:         inv.ExpiryDate,
			PaidAmount:         inv.PaidAmount,
			PaidAt:             inv.PaidAt,
			XenditID:           inv.XenditID,
			XenditExternalID:   inv.XenditExternalID,
			IsProcessing:       inv.IsProcessing,
			XenditRetryCount:   inv.XenditRetryCount,
			XenditLastRetry:    inv.XenditLastRetry,
			XenditErrorMessage: inv.XenditErrorMessage,
			XenditStatus:       inv.XenditStatus,
			InvoiceType:        inv.InvoiceType,
			IsReinvoice:        inv.IsReinvoice,
			OriginalInvoiceID:  inv.OriginalInvoiceID,
			ReinvoiceReason:    inv.ReinvoiceReason,
			CreatedAt:          inv.CreatedAt,
			UpdatedAt:          inv.UpdatedAt,
		})
	}

	if err := tx.Create(&archives).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to insert into archive table: %w", err)
	}

	// Soft delete from main table
	var ids []uint64
	for _, inv := range oldInvoices {
		ids = append(ids, inv.ID)
	}

	if err := tx.Delete(&domain.Invoice{}, ids).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to soft delete archived invoices: %w", err)
	}

	if err := tx.Commit().Error; err != nil {
		return fmt.Errorf("transaction commit failed: %w", err)
	}

	logger.Info("Successfully archived %d invoices.", len(archives))

	// Prune system_logs older than 14 days to keep INSERT INTO system_logs fast
	cutoffLog := time.Now().AddDate(0, 0, -14)
	if err := db.WithContext(ctx).Where("timestamp < ?", cutoffLog).Delete(&domain.SystemLog{}).Error; err != nil {
		logger.Warn("Failed to prune old system_logs: %v", err)
	}

	return nil
}

// --- Helpers ---

func (u *billingUsecase) resolveActiveProfile(ctx context.Context, dt *domain.DataTeknis, c *routeros.Client) string {
	if dt.ProfilePppoe != nil {
		prof := strings.TrimSpace(*dt.ProfilePppoe)
		if prof != "" && !strings.EqualFold(prof, "SUSPENDED") && !strings.EqualFold(prof, "default") {
			return prof
		}
	}

	var speed int
	if u.langgananRepo != nil && dt.PelangganID > 0 {
		langs, err := u.langgananRepo.GetByPelangganID(ctx, dt.PelangganID)
		if err == nil && len(langs) > 0 {
			for _, l := range langs {
				if l.Status == "Aktif" && l.PaketLayananID > 0 && u.paketRepo != nil {
					pkt, _ := u.paketRepo.GetByID(ctx, l.PaketLayananID)
					if pkt != nil && pkt.Kecepatan > 0 {
						speed = pkt.Kecepatan
						break
					}
				}
			}
			if speed == 0 {
				for _, l := range langs {
					if l.Status != "Berhenti" && l.PaketLayananID > 0 && u.paketRepo != nil {
						pkt, _ := u.paketRepo.GetByID(ctx, l.PaketLayananID)
						if pkt != nil && pkt.Kecepatan > 0 {
							speed = pkt.Kecepatan
							break
						}
					}
				}
			}
		}
	}

	if speed > 0 && c != nil {
		profiles, err := mikrotik.GetAllPPPProfiles(c)
		if err == nil && len(profiles) > 0 {
			speedStr := fmt.Sprintf("%dmbps", speed)
			speedShort1 := fmt.Sprintf("%dm-", speed)
			speedShort2 := fmt.Sprintf("%dm_", speed)
			speedShort3 := fmt.Sprintf("%dm ", speed)
			speedExact := fmt.Sprintf("%dm", speed)

			for _, prof := range profiles {
				pLower := strings.ToLower(prof)
				if pLower == "default" || pLower == "default-encryption" || pLower == "suspended" {
					continue
				}
				if strings.Contains(pLower, speedStr) || strings.HasPrefix(pLower, speedShort1) ||
					strings.HasPrefix(pLower, speedShort2) || strings.HasPrefix(pLower, speedShort3) ||
					pLower == speedExact {
					dt.ProfilePppoe = &prof
					if u.dataTeknisRepo != nil {
						_ = u.dataTeknisRepo.Update(ctx, dt)
					}
					return prof
				}
			}
		}
	}

	if dt.ProfilePppoe != nil && strings.TrimSpace(*dt.ProfilePppoe) != "" && !strings.EqualFold(strings.TrimSpace(*dt.ProfilePppoe), "SUSPENDED") {
		return strings.TrimSpace(*dt.ProfilePppoe)
	}

	return "default"
}

func (u *billingUsecase) triggerMikrotikUpdate(ctx context.Context, name string, dt *domain.DataTeknis, status string) error {
	if dt.MikrotikServerID == nil {
		if dt.Pelanggan != nil && dt.Pelanggan.MikrotikServerID != nil {
			dt.MikrotikServerID = dt.Pelanggan.MikrotikServerID
		} else if dt.PelangganID > 0 && u.pelangganRepo != nil {
			p, err := u.pelangganRepo.GetByID(ctx, dt.PelangganID)
			if err == nil && p != nil && p.MikrotikServerID != nil {
				dt.MikrotikServerID = p.MikrotikServerID
			}
		}
	}
	if dt.MikrotikServerID == nil {
		return errors.New("mikrotik server id is nil")
	}

	lookupName := strings.TrimSpace(name)
	if lookupName == "" {
		lookupName = strings.TrimSpace(dt.IDPelanggan)
	}

	err := u.executeRouterOS(ctx, *dt.MikrotikServerID, func(c *routeros.Client) error {
		profile, disabled := "default", "no"
		if status == "Suspended" || status == "Berhenti" {
			profile, disabled = "SUSPENDED", "yes"
		} else {
			disabled = "no"
			profile = u.resolveActiveProfile(ctx, dt, c)
		}
		ip := ""
		if dt.IPPelanggan != nil {
			ip = strings.TrimSpace(*dt.IPPelanggan)
		}
		err := mikrotik.UpdatePPPoESecret(c, lookupName, dt.IDPelanggan, dt.PasswordPppoe, profile, ip, disabled)
		if err != nil {
			return err
		}
		// Selalu putuskan active connection di RouterOS (baik saat suspend maupun unsuspend/aktif)
		// agar RouterOS memaksa CPE/modem pelanggan segera re-koneksi dan menggunakan profil & antrian bandwidth terbaru
		_ = mikrotik.RemoveActiveConnection(c, dt.IDPelanggan)
		return nil
	})

	if err != nil {
		if !dt.MikrotikSyncPending {
			dt.MikrotikSyncPending = true
			_ = u.dataTeknisRepo.Update(ctx, dt)
		}
		return err
	}
	if dt.MikrotikSyncPending {
		dt.MikrotikSyncPending = false
		_ = u.dataTeknisRepo.Update(ctx, dt)
	}
	return nil
}

func (u *billingUsecase) executeRouterOS(ctx context.Context, serverID uint64, op func(*routeros.Client) error) error {
	if u.mikrotikRepo == nil {
		return errors.New("mikrotik repository is nil")
	}
	server, err := u.mikrotikRepo.GetByID(ctx, serverID)
	if err != nil || server == nil || !server.IsActive {
		return errors.New("mikrotik server error or inactive")
	}
	decryptedPassword := utils.GlobalEncryptionService.Decrypt(server.Password)
	client, err := mikrotik.GlobalPool.GetConnection(server.HostIP, server.Port, server.Username, decryptedPassword)
	if err != nil {
		return err
	}
	defer mikrotik.GlobalPool.ReturnConnection(client, server.HostIP, server.Port)
	return op(client)
}

func (u *billingUsecase) createXenditInvoice(ctx context.Context, inv *domain.Invoice, p *domain.Pelanggan, pkt *domain.PaketLayanan, desc string, tax float64, phone string) (map[string]interface{}, error) {
	if u.cfg == nil {
		return nil, errors.New("xendit config is nil (unit testing)")
	}
	var keyName, idBrand, brandName string
	if p != nil {
		if p.IDBrand != nil {
			idBrand = *p.IDBrand
		}
		if p.HargaLayanan != nil {
			keyName = p.HargaLayanan.XenditKeyName
			brandName = p.HargaLayanan.Brand
		}
	}
	if brandName == "" && inv != nil {
		brandName = inv.Brand
	}

	xenditApiKey := u.cfg.GetXenditApiKey(keyName, idBrand, brandName)

	if xenditApiKey == "" {
		return map[string]interface{}{}, errors.New("xendit API key not configured")
	}

	durationDays := 28
	if u.cfg != nil && u.cfg.XenditInvoiceDurationDays > 0 {
		durationDays = u.cfg.XenditInvoiceDurationDays
	}

	descInvoice := desc
	if descInvoice == "" {
		descInvoice = fmt.Sprintf("Invoice #: %s", inv.InvoiceNumber)
	}

	hargaDasar := inv.TotalHarga - tax
	payload := map[string]interface{}{
		"external_id":      inv.InvoiceNumber,
		"amount":           inv.TotalHarga,
		"description":      descInvoice,
		"invoice_duration": 86400 * durationDays,
		"customer": map[string]interface{}{
			"given_names":   p.Nama,
			"email":         p.Email,
			"mobile_number": phone,
			"addresses": []map[string]interface{}{
				{
					"country":      "ID",
					"street_line1": p.Alamat,
					"city":         "",
					"province":     "",
					"postal_code":  "",
				},
			},
		},
		"currency":              "IDR",
		"with_short_url":        true,
		"should_send_email":     true,
		"should_send_whatsapp":  true,
		"notification_channels": []string{"whatsapp", "email"},
		"business_profile": map[string]interface{}{
			"business_name":     "Artacomindo Jejaring Nusa",
			"business_address":  "Indonesia",
			"business_contact":  "+628986937819",
			"business_industry": "Telecommunications",
		},
		"items": []map[string]interface{}{
			{
				"name":        desc,
				"price":       math.Round(hargaDasar),
				"quantity":    1,
				"description": desc,
				"currency":    "IDR",
				"type":        "PRODUCT",
			},
		},
		"fees": []map[string]interface{}{
			{"type": "Tax", "value": math.Round(tax)},
		},
	}

	jsonPayload, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	auth := base64.StdEncoding.EncodeToString([]byte(xenditApiKey + ":"))
	maxAttempts := 3
	var result map[string]interface{}
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		// New request reader is required for each attempt because body is read and closed by Do
		req, err := http.NewRequestWithContext(ctx, "POST", u.cfg.XenditApiUrl, bytes.NewReader(jsonPayload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Basic "+auth)
		req.Header.Set("Idempotency-key", fmt.Sprintf("create_invoice_%s", inv.InvoiceNumber))

		client := &http.Client{Timeout: 30 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			// Network timeout or temporary failure - retry with simple backoff
			if attempt < maxAttempts {
				u.logSystem(ctx, "WARN", fmt.Sprintf("createXenditInvoice: Gagal menghubungi Xendit (koneksi/timeout) untuk %s: %v. Mencoba kembali (%d/%d)...", inv.InvoiceNumber, err, attempt, maxAttempts))
				time.Sleep(time.Duration(attempt) * 2 * time.Second)
				continue
			}
			break
		}

		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		// Handle HTTP 429 Too Many Requests (Rate Limit)
		if resp.StatusCode == http.StatusTooManyRequests {
			resetHeader := resp.Header.Get("Rate-Limit-Reset")
			sleepDuration := 2 * time.Second // Fallback jika header tidak ada
			if seconds, err := strconv.Atoi(resetHeader); err == nil && seconds > 0 {
				sleepDuration = time.Duration(seconds) * time.Second
			}
			u.logSystem(ctx, "WARN", fmt.Sprintf("createXenditInvoice: Terkena Rate Limit Xendit (429) untuk %s. Menunggu %v sebelum mencoba kembali (%d/%d)...", inv.InvoiceNumber, sleepDuration, attempt, maxAttempts))
			time.Sleep(sleepDuration)
			continue
		}

		// Handle other HTTP errors
		if resp.StatusCode >= 400 {
			var errResult map[string]interface{}
			_ = json.Unmarshal(body, &errResult)
			errMsg, _ := json.Marshal(errResult)
			return nil, fmt.Errorf("xendit API error (%d): %s", resp.StatusCode, string(errMsg))
		}

		if err := json.Unmarshal(body, &result); err != nil {
			return nil, err
		}

		return result, nil
	}

	return nil, fmt.Errorf("gagal membuat invoice Xendit setelah %d percobaan: %v", maxAttempts, lastErr)
}

func (u *billingUsecase) logSystem(ctx context.Context, level, message string) {
	if u.systemRepo == nil {
		return
	}
	_ = u.systemRepo.CreateSystemLog(ctx, &domain.SystemLog{Timestamp: time.Now(), Level: level, Message: message})
}

func (u *billingUsecase) ProcessXenditCallback(ctx context.Context, xCallbackToken string, payload map[string]interface{}, idempotencyKey string) error {
	// Serialize callback payload
	jsonData, _ := json.Marshal(payload)
	dataStr := string(jsonData)

	externalID, _ := payload["external_id"].(string)
	xenditID, _ := payload["id"].(string)

	logEntry := &domain.PaymentCallbackLog{
		XenditID:     xenditID,
		ExternalID:   externalID,
		CallbackData: &dataStr,
		Status:       "PROCESSING",
		ProcessedAt:  time.Now(),
		CreatedAt:    time.Now(),
	}
	if idempotencyKey != "" {
		logEntry.IdempotencyKey = &idempotencyKey
	}

	saveLog := func(status string) {
		logEntry.Status = status
		logEntry.ProcessedAt = time.Now()
		_ = u.invoiceRepo.CreateCallbackLog(ctx, logEntry)
	}

	if externalID == "" {
		saveLog("FAILED_MISSING_EXTERNAL_ID")
		return errors.New("external_id not found")
	}

	// Dukung test payload dari Xendit Dashboard ("Test Webhook")
	if externalID == "invoice_123" || strings.HasPrefix(externalID, "test_") {
		saveLog("SUCCESS_TEST_WEBHOOK")
		return nil
	}

	// 1. Validasi token konstan waktu (mencegah timing attack)
	tokenValid := false
	if u.cfg != nil {
		if utils.SecureCompareToken(xCallbackToken, u.cfg.XenditCallbackTokenArtacomindo) ||
			utils.SecureCompareToken(xCallbackToken, u.cfg.XenditCallbackTokenJelantik) {
			tokenValid = true
		}
	}
	if !tokenValid {
		saveLog("FAILED_INVALID_TOKEN")
		return errors.New("invalid callback token")
	}

	// 2. Distributed Mutex Lock via Redis untuk mencegah race condition (Lock TTL: 30 detik)
	if rdb := websocket.GetRedisClient(); rdb != nil {
		lockKey := fmt.Sprintf("lock:xendit:callback:%s", externalID)
		acquired, errLock := rdb.SetNX(ctx, lockKey, "1", 30*time.Second).Result()
		if errLock == nil && !acquired {
			u.logSystem(ctx, "WARN", fmt.Sprintf("ProcessXenditCallback: Concurrent callback processing detected for invoice %s. Skipping duplicate execution.", externalID))
			saveLog("SKIPPED_CONCURRENT_LOCK")
			return nil
		}
		if acquired {
			defer rdb.Del(ctx, lockKey)
		}
	}

	invoice, err := u.invoiceRepo.GetInvoiceWithRelations(ctx, externalID)
	if err != nil || invoice == nil {
		saveLog("FAILED_INVOICE_NOT_FOUND")
		return errors.New("invoice not found")
	}

	// Jika invoice berstatus soft-deleted (pernah dihapus di portal) tetapi dibayar oleh pelanggan di Xendit
	if invoice.DeletedAt.Valid {
		u.logSystem(ctx, "WARN", fmt.Sprintf("ProcessXenditCallback: Invoice %s (ID: %d) berstatus soft-deleted, memulihkan invoice ke status aktif...", externalID, invoice.ID))
		_ = u.invoiceRepo.Restore(ctx, invoice.ID)
		invoice.DeletedAt = gorm.DeletedAt{}
		u.logActivity(ctx, "Restore Invoice via Xendit Callback", fmt.Sprintf("Invoice %s dipulihkan otomatis karena pembayaran sukses diterima dari Xendit", invoice.InvoiceNumber))
	}

	// Check for duplicate callbacks (idempotency or Xendit ID)
	existingLog, errLog := u.invoiceRepo.GetCallbackLog(ctx, xenditID, externalID, idempotencyKey)
	if errLog == nil && existingLog != nil {
		if invoice.StatusInvoice == "Lunas" {
			u.logSystem(ctx, "INFO", fmt.Sprintf("Duplicate Xendit callback received for already PAID Invoice %s, Xendit ID %s. Skipping.", externalID, xenditID))
			saveLog("SUCCESS_ALREADY_PAID")
			return nil
		}
		u.logSystem(ctx, "INFO", fmt.Sprintf("Duplicate Xendit callback received but Invoice %s is NOT paid. Continuing processing.", externalID))
	}

	if invoice.StatusInvoice == "Lunas" {
		saveLog("SUCCESS_ALREADY_PAID")
		return nil
	}

	status, _ := payload["status"].(string)
	if status == "PAID" {
		paidAmount, _ := payload["paid_amount"].(float64)
		paidAtStr, _ := payload["paid_at"].(string)
		paidAt, _ := time.Parse(time.RFC3339, paidAtStr)
		if paidAt.IsZero() {
			paidAt = time.Now()
		}

		err = u.processSuccessfulPayment(ctx, invoice, paidAmount, paidAt)
		if err != nil {
			saveLog("FAILED_PROCESSING_PAYMENT")
			return err
		}
		saveLog("SUCCESS")
		return nil
	}

	// Tangani status EXPIRED dari Xendit secara eksplisit
	if status == "EXPIRED" {
		invoice.StatusInvoice = "Expired"
		if err := u.invoiceRepo.Update(ctx, invoice); err != nil {
			saveLog("FAILED_UPDATING_EXPIRED_STATUS")
			return err
		}
		saveLog("SUCCESS_EXPIRED")
		return nil
	}

	saveLog("SKIPPED_UNHANDLED_STATUS_" + status)
	return nil
}

func (u *billingUsecase) processSuccessfulPayment(ctx context.Context, inv *domain.Invoice, amt float64, paidAt time.Time) error {
	inv.StatusInvoice = "Lunas"
	inv.PaidAmount = &amt
	inv.PaidAt = &paidAt
	if err := u.invoiceRepo.Update(ctx, inv); err != nil {
		return err
	}

	// Trigger WebSocket notification
	if websocket.GlobalHub != nil {
		pName := inv.PelangganNama
		if pName == "" && inv.Pelanggan != nil {
			pName = inv.Pelanggan.Nama
		}
		websocket.GlobalHub.BroadcastNotification("new_payment", map[string]interface{}{
			"invoice_number": inv.InvoiceNumber,
			"pelanggan_nama": pName,
			"amount":         amt,
		})
	}

	// Otomatis expire tagihan duplikat yang masih 'Belum Bayar' pada periode siklus yang sama
	go func(pelangganID uint64, paidInvID uint64, dueDate time.Time, paidInvNum string) {
		bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		db := database.GetDB()
		if db == nil {
			return
		}
		var duplicateInvoices []domain.Invoice
		startMonth := time.Date(dueDate.Year(), dueDate.Month(), 1, 0, 0, 0, 0, dueDate.Location())
		endMonth := time.Date(dueDate.Year(), dueDate.Month()+1, 0, 23, 59, 59, 0, dueDate.Location())

		err := db.WithContext(bgCtx).
			Where("pelanggan_id = ? AND id != ? AND status_invoice = ?", pelangganID, paidInvID, "Belum Bayar").
			Where("tgl_jatuh_tempo BETWEEN ? AND ?", startMonth, endMonth).
			Find(&duplicateInvoices).Error
		if err == nil && len(duplicateInvoices) > 0 {
			for _, dup := range duplicateInvoices {
				dup.StatusInvoice = "Expired"
				_ = db.WithContext(bgCtx).Model(&domain.Invoice{}).Where("id = ?", dup.ID).Update("status_invoice", "Expired")
				u.logSystem(bgCtx, "INFO", fmt.Sprintf("Auto-expired duplicate unpaid invoice %s (ID: %d) because invoice %s was paid", dup.InvoiceNumber, dup.ID, paidInvNum))
				_ = u.expireXenditInvoice(bgCtx, &dup, dup.Pelanggan)
			}
		}
	}(inv.PelangganID, inv.ID, inv.TglJatuhTempo, inv.InvoiceNumber)

	var targetLangganan *domain.Langganan
	if inv.LanggananID != nil && *inv.LanggananID > 0 && u.langgananRepo != nil {
		targetLangganan, _ = u.langgananRepo.GetByID(ctx, *inv.LanggananID)
	}
	if targetLangganan == nil && inv.Pelanggan != nil && len(inv.Pelanggan.Langganan) > 0 {
		if inv.LanggananID != nil {
			for i := range inv.Pelanggan.Langganan {
				if inv.Pelanggan.Langganan[i].ID == *inv.LanggananID {
					targetLangganan = &inv.Pelanggan.Langganan[i]
					break
				}
			}
		}
		if targetLangganan == nil {
			targetLangganan = &inv.Pelanggan.Langganan[0]
		}
	}
	if targetLangganan == nil && inv.PelangganID > 0 && u.langgananRepo != nil {
		langs, _ := u.langgananRepo.GetByPelangganID(ctx, inv.PelangganID)
		for i := range langs {
			if langs[i].Status != "Berhenti" {
				targetLangganan = &langs[i]
				break
			}
		}
		if targetLangganan == nil && len(langs) > 0 {
			targetLangganan = &langs[0]
		}
	}

	if targetLangganan != nil {
		l := targetLangganan
		l.Status = "Aktif"
		if l.MetodePembayaran == "Prorate" {
			l.MetodePembayaran = "Otomatis"
			refDate := time.Now()
			if l.TglJatuhTempo != nil {
				refDate = *l.TglJatuhTempo
			} else if !inv.TglJatuhTempo.IsZero() {
				refDate = inv.TglJatuhTempo
			}
			// For Prorate, align to the 1st day of the next cycle month
			next := time.Date(refDate.Year(), refDate.Month()+1, 1, 0, 0, 0, 0, refDate.Location())
			l.TglJatuhTempo = &next
			l.TglJatuhTempoPembayaran = &next
			l.TglMulaiLangganan = &next

			// Kembalikan harga langganan ke harga normal paket layanan
			if normalPrice, ok := u.getNormalPackagePrice(ctx, l, inv); ok {
				l.HargaAwal = &normalPrice
			}
		} else {
			// Otomatis (Flat bulanan): Selalu kunci jatuh tempo siklus berikutnya ke Tanggal 1 bulan depan
			refDate := time.Now()
			if !inv.TglJatuhTempo.IsZero() {
				refDate = inv.TglJatuhTempo
			} else if l.TglJatuhTempo != nil {
				refDate = *l.TglJatuhTempo
			}
			next := time.Date(refDate.Year(), refDate.Month()+1, 1, 0, 0, 0, 0, refDate.Location())
			l.TglJatuhTempo = &next
			l.TglJatuhTempoPembayaran = &next
			l.TglMulaiLangganan = &next

			// Self-heal: jika metode pembayaran sudah Otomatis tapi harga_awal masih harga prorate atau belum include pajak
			if normalPrice, ok := u.getNormalPackagePrice(ctx, l, inv); ok {
				if l.HargaAwal == nil || *l.HargaAwal < normalPrice {
					l.HargaAwal = &normalPrice
				}
			}
		}
		_ = u.langgananRepo.Update(ctx, l)
	}

	// Pastikan DataTeknis tersedia untuk unsuspend Mikrotik
	var dt *domain.DataTeknis
	if inv.Pelanggan != nil && inv.Pelanggan.DataTeknis != nil {
		dt = inv.Pelanggan.DataTeknis
	} else if inv.PelangganID > 0 && u.dataTeknisRepo != nil {
		if foundDT, errDT := u.dataTeknisRepo.GetByPelangganID(ctx, inv.PelangganID); errDT == nil && foundDT != nil {
			dt = foundDT
			if inv.Pelanggan != nil {
				inv.Pelanggan.DataTeknis = dt
			}
		}
	}

	if dt != nil {
		// Jalankan pembaruan Mikrotik secara asinkron di goroutine agar tidak memblokir HTTP response
		go func(invoiceNo string, dataTeknis domain.DataTeknis, status string) {
			// Gunakan context baru yang tidak terikat dengan lifetime HTTP request
			bgCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()

			u.logSystem(bgCtx, "INFO", fmt.Sprintf("Asynchronous Mikrotik activation started for user: %s (Invoice: %s)", dataTeknis.IDPelanggan, invoiceNo))
			err := u.triggerMikrotikUpdate(bgCtx, dataTeknis.IDPelanggan, &dataTeknis, status)
			if err != nil {
				u.logSystem(bgCtx, "ERROR", fmt.Sprintf("Asynchronous Mikrotik activation failed for user %s: %v. Marked for cron retry.", dataTeknis.IDPelanggan, err))
			} else {
				u.logSystem(bgCtx, "INFO", fmt.Sprintf("Asynchronous Mikrotik activation succeeded for user %s (Status: %s)", dataTeknis.IDPelanggan, status))
			}
		}(inv.InvoiceNumber, *dt, "Aktif")
	} else {
		u.logSystem(ctx, "WARN", fmt.Sprintf("Asynchronous Mikrotik activation skipped: DataTeknis not found for PelangganID %d (Invoice %s)", inv.PelangganID, inv.InvoiceNumber))
	}

	pName := inv.PelangganNama
	if pName == "" && inv.Pelanggan != nil {
		pName = inv.Pelanggan.Nama
	}
	pppoeID := inv.IDPelanggan
	if pppoeID == "" && dt != nil {
		pppoeID = dt.IDPelanggan
	} else if pppoeID == "" && inv.Pelanggan != nil && inv.Pelanggan.DataTeknis != nil {
		pppoeID = inv.Pelanggan.DataTeknis.IDPelanggan
	}

	u.logSystem(ctx, "INFO", fmt.Sprintf("Unsuspend/Payment: Pembayaran DITERIMA untuk Invoice %s (Rp %.2f). Layanan pelanggan %s (PPPoE: %s) berhasil DI-UNSUSPEND / DIAKTIFKAN.", inv.InvoiceNumber, amt, pName, pppoeID))
	u.logActivity(ctx, "Payment Confirmed", fmt.Sprintf("Invoice %s marked as paid (Lunas) for amount %.2f", inv.InvoiceNumber, amt))
	websocket.InvalidateDashboardCache(ctx)
	return nil
}

func (u *billingUsecase) getNormalPackagePrice(ctx context.Context, l *domain.Langganan, inv *domain.Invoice) (float64, bool) {
	if l == nil {
		return 0, false
	}
	var paket *domain.PaketLayanan
	if l.PaketLayanan != nil {
		paket = l.PaketLayanan
	} else if u.paketRepo != nil && l.PaketLayananID > 0 {
		p, err := u.paketRepo.GetByID(ctx, l.PaketLayananID)
		if err == nil && p != nil {
			paket = p
		}
	}
	if paket == nil {
		return 0, false
	}

	var pajakRate float64 = 0
	if inv != nil && inv.Pelanggan != nil && inv.Pelanggan.HargaLayanan != nil {
		pajakRate = inv.Pelanggan.HargaLayanan.Pajak
	} else if inv != nil && inv.Pelanggan != nil && inv.Pelanggan.IDBrand != nil && *inv.Pelanggan.IDBrand != "" && u.brandRepo != nil {
		b, err := u.brandRepo.GetByID(ctx, *inv.Pelanggan.IDBrand)
		if err == nil && b != nil {
			pajakRate = b.Pajak
		}
	} else if paket.HargaLayanan != nil {
		pajakRate = paket.HargaLayanan.Pajak
	} else if paket.IDBrand != "" && u.brandRepo != nil {
		b, err := u.brandRepo.GetByID(ctx, paket.IDBrand)
		if err == nil && b != nil {
			pajakRate = b.Pajak
		}
	} else if u.pelangganRepo != nil && l.PelangganID > 0 && u.brandRepo != nil {
		pel, err := u.pelangganRepo.GetByID(ctx, l.PelangganID)
		if err == nil && pel != nil && pel.IDBrand != nil && *pel.IDBrand != "" {
			b, err := u.brandRepo.GetByID(ctx, *pel.IDBrand)
			if err == nil && b != nil {
				pajakRate = b.Pajak
			}
		}
	}

	normalPrice := math.Round(paket.Harga * (1.0 + (pajakRate / 100.0)))
	return normalPrice, true
}

func (u *billingUsecase) RetryFailedMikrotikSync(ctx context.Context) error {
	pendingList, err := u.dataTeknisRepo.GetPendingSync(ctx)
	if err != nil {
		u.logSystem(ctx, "ERROR", fmt.Sprintf("Failed to fetch pending Mikrotik syncs: %v", err))
		return err
	}
	if len(pendingList) == 0 {
		return nil
	}

	u.logSystem(ctx, "INFO", fmt.Sprintf("Retrying %d failed Mikrotik syncs...", len(pendingList)))
	successCount := 0
	for i := range pendingList {
		dt := &pendingList[i]
		status := "Aktif"
		if dt.Pelanggan != nil && len(dt.Pelanggan.Langganan) > 0 {
			for _, l := range dt.Pelanggan.Langganan {
				if l.Status == "Suspended" || l.Status == "Berhenti" {
					status = l.Status
					break
				}
				if l.Status == "Aktif" {
					status = "Aktif"
				}
			}
		}
		err := u.triggerMikrotikUpdate(ctx, dt.IDPelanggan, dt, status)
		if err == nil {
			successCount++
		}
	}

	if successCount > 0 {
		u.logSystem(ctx, "INFO", fmt.Sprintf("Successfully retried and synced %d/%d pending Mikrotik records.", successCount, len(pendingList)))
	}
	return nil
}

func (u *billingUsecase) SyncAllSuspendedToMikrotik(ctx context.Context) error {
	u.logSystem(ctx, "INFO", "Scheduler 'job_sync_suspended_mikrotik' started. Memindai seluruh pelanggan berstatus Suspended/Berhenti...")

	db := database.GetDB()
	if db == nil {
		u.logSystem(ctx, "WARN", "SyncAllSuspendedToMikrotik: database connection is nil (unit test/mock)")
		return nil
	}

	limit := 200
	offset := 0
	totalProcessed := 0
	totalSuccess := 0
	totalFailed := 0
	processedPelanggan := make(map[uint64]bool)

	for {
		var langganans []domain.Langganan
		err := db.WithContext(ctx).
			Preload("Pelanggan").
			Preload("Pelanggan.DataTeknis").
			Preload("Pelanggan.Langganan").
			Where("status IN ?", []string{"Suspended", "Berhenti"}).
			Limit(limit).
			Offset(offset).
			Order("id asc").
			Find(&langganans).Error

		if err != nil {
			u.logSystem(ctx, "ERROR", fmt.Sprintf("SyncAllSuspendedToMikrotik: Gagal query langganan: %v", err))
			return err
		}

		if len(langganans) == 0 {
			break
		}

		for _, l := range langganans {
			if l.PelangganID > 0 && processedPelanggan[l.PelangganID] {
				continue
			}
			if l.PelangganID > 0 {
				processedPelanggan[l.PelangganID] = true
			}

			// Periksa apakah pelanggan ini memiliki langganan lain yang berstatus Aktif
			hasActiveSub := false
			if l.Pelanggan != nil && len(l.Pelanggan.Langganan) > 0 {
				for _, otherL := range l.Pelanggan.Langganan {
					if otherL.ID != l.ID && otherL.Status == "Aktif" {
						hasActiveSub = true
						break
					}
				}
			}
			if hasActiveSub {
				// Jangan isolir jika pelanggan masih memiliki langganan lain yang aktif
				continue
			}

			totalProcessed++

			var dt *domain.DataTeknis
			if l.Pelanggan != nil && l.Pelanggan.DataTeknis != nil {
				dt = l.Pelanggan.DataTeknis
			} else if l.PelangganID > 0 && u.dataTeknisRepo != nil {
				foundDT, errDT := u.dataTeknisRepo.GetByPelangganID(ctx, l.PelangganID)
				if errDT == nil && foundDT != nil {
					dt = foundDT
				}
			}

			if dt == nil || strings.TrimSpace(dt.IDPelanggan) == "" {
				continue
			}

			if dt.MikrotikServerID == nil {
				if l.Pelanggan != nil && l.Pelanggan.MikrotikServerID != nil {
					dt.MikrotikServerID = l.Pelanggan.MikrotikServerID
				}
			}
			if dt.MikrotikServerID == nil || *dt.MikrotikServerID == 0 {
				continue
			}

			pName := ""
			if pName == "" && l.Pelanggan != nil {
				pName = l.Pelanggan.Nama
			}

			// Eksekusi pembaruan status ke MikroTik (profil = SUSPENDED, disabled = yes, kick active session)
			errSync := u.triggerMikrotikUpdate(ctx, dt.IDPelanggan, dt, l.Status)
			if errSync != nil {
				totalFailed++
				u.logSystem(ctx, "ERROR", fmt.Sprintf("Penegakan Isolir MikroTik: Gagal isolir %s (PPPoE: %s): %v. Ditandai untuk retry.", pName, dt.IDPelanggan, errSync))
			} else {
				totalSuccess++
			}
		}

		if len(langganans) < limit {
			break
		}
		offset += limit
	}

	pLog := fmt.Sprintf("Scheduler 'job_sync_suspended_mikrotik' selesai. Total diproses: %d, Berhasil diisolir: %d, Gagal: %d.", totalProcessed, totalSuccess, totalFailed)
	u.logSystem(ctx, "INFO", pLog)
	u.logActivity(ctx, "Penegakan Isolir MikroTik", pLog)

	if websocket.GlobalHub != nil {
		websocket.GlobalHub.BroadcastNotification("scheduler_complete", map[string]interface{}{
			"job_key": "sync_suspended_mikrotik",
			"message": fmt.Sprintf("Penegakan Isolir MikroTik selesai: %d pelanggan berhasil diisolir.", totalSuccess),
		})
	}

	return nil
}

func (u *billingUsecase) GetMLRevenueInsights(ctx context.Context, brand string, location string) (*domain.MLRevenueInsightResponse, error) {
	customers, err := u.invoiceRepo.GetCustomerPaymentFeatures(ctx, brand, location)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch customer payment features: %w", err)
	}

	targetMonth := time.Now().Format("2006-01")
	reqPayload := domain.MLRevenueRequest{
		CycleDate:   "26/27",
		TargetMonth: targetMonth,
		Customers:   customers,
	}

	mlURL := "http://127.0.0.1:8001"
	if u.cfg != nil && u.cfg.MLLocalURL != "" {
		mlURL = u.cfg.MLLocalURL
	}
	endpoint := strings.TrimRight(mlURL, "/") + "/api/ml/revenue-analysis"

	var response domain.MLRevenueInsightResponse
	calledMLSuccessfully := false

	jsonBytes, err := json.Marshal(reqPayload)
	if err == nil {
		ctxTimeout, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()

		httpReq, reqErr := http.NewRequestWithContext(ctxTimeout, "POST", endpoint, bytes.NewBuffer(jsonBytes))
		if reqErr == nil {
			httpReq.Header.Set("Content-Type", "application/json")
			client := &http.Client{Timeout: 8 * time.Second}
			resp, doErr := client.Do(httpReq)
			if doErr == nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					bodyBytes, readErr := io.ReadAll(resp.Body)
					if readErr == nil {
						if jsonErr := json.Unmarshal(bodyBytes, &response); jsonErr == nil && response.Status == "success" {
							calledMLSuccessfully = true
						}
					}
				}
			}
		}
	}

	if calledMLSuccessfully {
		return &response, nil
	}

	// Fallback Heuristic Classification if Python ML Container is offline
	return u.generateFallbackMLInsights(customers, targetMonth), nil
}

func (u *billingUsecase) generateFallbackMLInsights(customers []domain.MLCustomerRecord, targetMonth string) *domain.MLRevenueInsightResponse {
	resp := &domain.MLRevenueInsightResponse{
		Status: "success (fallback heuristic)",
	}
	resp.CycleInfo.InvoiceIssuanceDate = "26/27 " + targetMonth
	resp.CycleInfo.DueDate = "01 (Bulan Berikutnya)"
	resp.CycleInfo.GracePeriodCutoff = "10 (Bulan Berikutnya, Auto-Isolir tgl 11)"
	resp.CycleInfo.TotalActiveSubscribers = len(customers)

	clusterCounts := map[string]int{
		"early_ontime":  0,
		"grace_period":  0,
		"chronic_late":  0,
		"at_risk_churn": 0,
	}
	clusterNominals := map[string]float64{
		"early_ontime":  0,
		"grace_period":  0,
		"chronic_late":  0,
		"at_risk_churn": 0,
	}

	var classified []domain.MLClassifiedCustomer
	var totalBilling float64

	for _, c := range customers {
		bill := c.MonthlyBill
		totalBilling += bill

		paidRatio := 0.0
		if c.TotalInvoices > 0 {
			paidRatio = math.Round(float64(c.PaidInvoices)/float64(c.TotalInvoices)*100) / 100
		}

		clusterKey := "early_ontime"
		clusterName := "Early Birds / Tepat Waktu"
		clusterColor := "#10B981"
		riskLevel := "Low"
		riskScore := 15
		recommendation := "Pertahankan loyalti dengan apresiasi atau program rewards bulanan."

		if (c.ExpiredInvoices > 0 && float64(c.ExpiredInvoices)/float64(c.TotalInvoices) >= 0.4) || c.RecentStatus == "Expired" {
			clusterKey = "at_risk_churn"
			clusterName = "At-Risk / Potensi Churn"
			clusterColor = "#EF4444"
			riskLevel = "Critical"
			riskScore = 85
			recommendation = "Follow-up intensif via Call/WA sebelum tanggal 10. Pertimbangkan paket retention."
		} else if c.LateRatio >= 0.35 || c.AvgPaymentDayOfMonth > 10 {
			clusterKey = "chronic_late"
			clusterName = "Terlambat Kronis (Rawan Isolir)"
			clusterColor = "#F59E0B"
			riskLevel = "High"
			riskScore = 65
			recommendation = "Kirim reminder H-2 sebelum isolir (tgl 8-9) dan ingatkan risiko pemutusan isolir otomatis."
		} else if c.GracePeriodRatio >= 0.4 || (c.AvgPaymentDayOfMonth >= 2 && c.AvgPaymentDayOfMonth <= 10) {
			clusterKey = "grace_period"
			clusterName = "Masa Tenggang (Grace Period 2-10)"
			clusterColor = "#3B82F6"
			riskLevel = "Medium"
			riskScore = 35
			recommendation = "Kirim reminder terjadwal tanggal 5 untuk mencegah pembayaran menumpuk di tanggal 10."
		}

		clusterCounts[clusterKey]++
		clusterNominals[clusterKey] += bill

		classified = append(classified, domain.MLClassifiedCustomer{
			CustomerID:     c.CustomerID,
			CustomerName:   c.CustomerName,
			NoTelp:         c.NoTelp,
			Brand:          c.Brand,
			MonthlyBill:    bill,
			ClusterKey:     clusterKey,
			ClusterName:    clusterName,
			ClusterColor:   clusterColor,
			RiskScore:      riskScore,
			RiskLevel:      riskLevel,
			AvgPaymentDay:  c.AvgPaymentDayOfMonth,
			DaysToPayAvg:   c.DaysToPayAvg,
			PaidRatio:      paidRatio,
			Recommendation: recommendation,
		})
	}

	totalCustomers := len(customers)
	if totalCustomers == 0 {
		return resp
	}

	clusterDefs := []struct {
		Key       string
		Name      string
		Color     string
		RiskLevel string
	}{
		{"early_ontime", "Early Birds / Tepat Waktu (Tgl 26-1)", "#10B981", "Low"},
		{"grace_period", "Masa Tenggang (Grace Period Tgl 2-10)", "#3B82F6", "Medium"},
		{"chronic_late", "Terlambat Kronis (Rawan Isolir)", "#F59E0B", "High"},
		{"at_risk_churn", "At-Risk / Potensi Churn", "#EF4444", "Critical"},
	}

	for _, d := range clusterDefs {
		cnt := clusterCounts[d.Key]
		nom := clusterNominals[d.Key]
		pct := 0.0
		if totalCustomers > 0 {
			pct = math.Round(float64(cnt)/float64(totalCustomers)*1000) / 10
		}
		resp.ClustersSummary = append(resp.ClustersSummary, domain.MLClusterSummary{
			Key:          d.Key,
			Name:         d.Name,
			Count:        cnt,
			Percentage:   pct,
			TotalNominal: nom,
			Color:        d.Color,
			RiskLevel:    d.RiskLevel,
		})
	}

	earlyNominal := clusterNominals["early_ontime"]
	graceNominal := clusterNominals["grace_period"]
	lateNominal := clusterNominals["chronic_late"]
	atRiskNominal := clusterNominals["at_risk_churn"]

	resp.CashFlowForecast = []domain.MLCashFlowPhase{
		{
			Phase:           "Pra-Jatuh Tempo",
			Description:     "Pembayaran awal pasca terbit invoice (Early Birds)",
			EstimatedAmount: earlyNominal * 0.35,
			Percentage:      math.Round((earlyNominal*0.35)/math.Max(totalBilling, 1)*1000) / 10,
			TargetDays:      "26 s/d Akhir Bulan",
			StatusClass:     "text-teal-400",
		},
		{
			Phase:           "Puncak Jatuh Tempo",
			Description:     "Sisa Early Birds + Gelombang pertama tanggal gajian",
			EstimatedAmount: (earlyNominal * 0.65) + (graceNominal * 0.40),
			Percentage:      math.Round(((earlyNominal*0.65)+(graceNominal*0.40))/math.Max(totalBilling, 1)*1000) / 10,
			TargetDays:      "1 s/d 5 Awal Bulan",
			StatusClass:     "text-blue-400",
		},
		{
			Phase:           "Masa Tenggang (Grace Period)",
			Description:     "Pelanggan grace period sebelum batas isolir tgl 10",
			EstimatedAmount: (graceNominal * 0.60) + (lateNominal * 0.35),
			Percentage:      math.Round(((graceNominal*0.60)+(lateNominal*0.35))/math.Max(totalBilling, 1)*1000) / 10,
			TargetDays:      "6 s/d 10 (Deadline Isolir)",
			StatusClass:     "text-amber-400",
		},
		{
			Phase:           "Jatuh Tempo Lewat / Penagihan",
			Description:     "Pelanggan terisolir & penagihan intensif",
			EstimatedAmount: (lateNominal * 0.45) + (atRiskNominal * 0.25),
			Percentage:      math.Round(((lateNominal*0.45)+(atRiskNominal*0.25))/math.Max(totalBilling, 1)*1000) / 10,
			TargetDays:      "11 s/d Akhir Periode",
			StatusClass:     "text-red-400",
		},
	}

	earlyEst := (earlyNominal * 0.35) + (earlyNominal * 0.65) + (graceNominal * 0.40)
	graceEst := (graceNominal * 0.60) + (lateNominal * 0.35)
	atRiskEst := atRiskNominal * 0.75

	totalCollectedEst := earlyEst + graceEst + (lateNominal * 0.45) + (atRiskNominal * 0.25)
	recRate := 0.0
	if totalBilling > 0 {
		recRate = math.Round(totalCollectedEst/totalBilling*1000) / 10
	}

	resp.Summary.TotalCustomers = totalCustomers
	resp.Summary.ProjectedBilling = totalBilling
	resp.Summary.ProjectedEarlyCollection = earlyEst
	resp.Summary.ProjectedGraceCollection = graceEst
	resp.Summary.ProjectedAtRisk = atRiskEst
	resp.Summary.ProjectedRecoveryRate = recRate

	resp.ClassifiedCustomers = classified

	resp.ActionableInsights = []string{
		fmt.Sprintf("Sebanyak %.1f%% pelanggan diprediksi melunasi sebelum tanggal 5 dengan estimasi cash flow Rp %.0f.",
			math.Round((earlyEst/math.Max(totalBilling, 1))*1000)/10, earlyEst),
		fmt.Sprintf("Terdapat %d pelanggan (%s %.0f) dalam kategori Masa Tenggang; optimalkan reminder WA otomatis pada tanggal 4 dan 8.",
			clusterCounts["grace_period"], "Rp", graceNominal),
		fmt.Sprintf("Potensi pendapatan tertunda/terisolir mencapai Rp %.0f dari %d pelanggan kronis dan at-risk.",
			lateNominal+atRiskNominal, clusterCounts["chronic_late"]+clusterCounts["at_risk_churn"]),
	}

	return resp
}

// dispatchCustomerInvoiceFCM looks up active customer FCM tokens and sends an invoice push notification.
func (u *billingUsecase) dispatchCustomerInvoiceFCM(ctx context.Context, pelanggan domain.Pelanggan, inv *domain.Invoice, title, body string) (int, error) {
	if inv == nil || pelanggan.ID == 0 {
		return 0, errors.New("data invoice atau pelanggan tidak valid")
	}

	db := database.GetDB()
	if db == nil {
		return 0, errors.New("database belum siap")
	}

	var tokens []domain.PelangganFcmToken
	if err := db.Where("pelanggan_id = ?", pelanggan.ID).Find(&tokens).Error; err != nil {
		return 0, err
	}

	tokenStrings := make([]string, 0, len(tokens))
	for _, t := range tokens {
		if t.Token != "" {
			tokenStrings = append(tokenStrings, t.Token)
		}
	}

	if len(tokenStrings) == 0 {
		return 0, fmt.Errorf("pelanggan %s belum memiliki perangkat mobile terdaftar", pelanggan.Nama)
	}

	data := map[string]string{
		"type":           "invoice",
		"invoice_id":     fmt.Sprintf("%d", inv.ID),
		"invoice_number": inv.InvoiceNumber,
		"pelanggan_id":   fmt.Sprintf("%d", pelanggan.ID),
	}

	sendCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	fcm.SendToCustomerTokens(sendCtx, tokenStrings, title, body, data)
	return len(tokenStrings), nil
}

// sendCustomerInvoicePush sends real-time FCM Push Notification to customer's mobile app
func (u *billingUsecase) sendCustomerInvoicePush(inv *domain.Invoice, pelanggan domain.Pelanggan) {
	if inv == nil || pelanggan.ID == 0 {
		return
	}

	title := "Tagihan Baru Telah Terbit"
	body := fmt.Sprintf("Halo %s, invoice %s sebesar Rp %d telah diterbitkan. Silakan cek menu tagihan.",
		pelanggan.Nama, inv.InvoiceNumber, int(inv.TotalHarga))

	_, _ = u.dispatchCustomerInvoiceFCM(context.Background(), pelanggan, inv, title, body)
}
