package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"billing-backend/internal/domain"

	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"gorm.io/plugin/dbresolver"
)

type invoiceRepository struct {
	db *gorm.DB
}

func NewInvoiceRepository(db *gorm.DB) domain.InvoiceRepository {
	return &invoiceRepository{db: db}
}

func (r *invoiceRepository) GetAll(ctx context.Context, limit, offset int, search, status string, pelangganID *uint64) ([]domain.Invoice, int64, error) {
	var invoices []domain.Invoice
	var total int64

	buildFilter := func(tx *gorm.DB) *gorm.DB {
		if pelangganID != nil && *pelangganID > 0 {
			tx = tx.Where("invoices.pelanggan_id = ?", *pelangganID)
		}
		if status != "" {
			tx = tx.Where("invoices.status_invoice = ?", status)
		}
		if search != "" {
			words := strings.Fields(search)
			for _, word := range words {
				wordTerm := "%" + word + "%"
				tx = tx.Where(
					"(invoices.invoice_number LIKE ? OR invoices.id_pelanggan LIKE ? OR invoices.no_telp LIKE ? OR invoices.email LIKE ? OR invoices.pelanggan_id IN (SELECT id FROM pelanggan WHERE nama LIKE ? OR customer_id LIKE ? OR no_ktp LIKE ? OR no_telp LIKE ? OR alamat LIKE ? OR alamat_2 LIKE ?))",
					wordTerm, wordTerm, wordTerm, wordTerm, wordTerm, wordTerm, wordTerm, wordTerm, wordTerm, wordTerm,
				)
			}
		}
		return tx
	}

	if err := buildFilter(r.db.WithContext(ctx).Model(&domain.Invoice{})).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	err := buildFilter(r.db.WithContext(ctx).Model(&domain.Invoice{})).
		Preload("Pelanggan").
		Preload("Pelanggan.DataTeknis").
		Preload("Pelanggan.HargaLayanan").
		Preload("Langganan.PaketLayanan").
		Limit(limit).
		Offset(offset).
		Order("invoices.id desc").
		Find(&invoices).Error

	for i := range invoices {
		if invoices[i].Pelanggan != nil {
			invoices[i].PelangganNama = invoices[i].Pelanggan.Nama
		}
	}

	return invoices, total, err
}

func (r *invoiceRepository) GetByID(ctx context.Context, id uint64) (*domain.Invoice, error) {
	var inv domain.Invoice
	err := r.db.WithContext(ctx).Preload("Pelanggan.HargaLayanan").Preload("Pelanggan.DataTeknis").Preload("Pelanggan").First(&inv, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("invoice not found")
		}
		return nil, err
	}
	return &inv, nil
}

func (r *invoiceRepository) GetByInvoiceNumber(ctx context.Context, invNumber string) (*domain.Invoice, error) {
	var inv domain.Invoice
	err := r.db.WithContext(ctx).Unscoped().Preload("Pelanggan.HargaLayanan").Preload("Pelanggan.DataTeknis").Preload("Pelanggan").Where("invoice_number = ?", invNumber).First(&inv).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("invoice not found")
		}
		return nil, err
	}
	return &inv, nil
}

func (r *invoiceRepository) Create(ctx context.Context, invoice *domain.Invoice) error {
	return r.db.WithContext(ctx).Create(invoice).Error
}

func (r *invoiceRepository) Update(ctx context.Context, invoice *domain.Invoice) error {
	return r.db.WithContext(ctx).Unscoped().Omit("Pelanggan").Save(invoice).Error
}

func (r *invoiceRepository) Delete(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Where("id = ?", id).Delete(&domain.Invoice{}).Error
}

func (r *invoiceRepository) Restore(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Unscoped().Model(&domain.Invoice{}).Where("id = ?", id).Update("deleted_at", nil).Error
}

func (r *invoiceRepository) GetCallbackLog(ctx context.Context, xenditID, externalID, idempotencyKey string) (*domain.PaymentCallbackLog, error) {
	var callbackLog domain.PaymentCallbackLog
	query := r.db.WithContext(ctx)

	if idempotencyKey != "" {
		err := query.Where("idempotency_key = ?", idempotencyKey).First(&callbackLog).Error
		if err == nil {
			return &callbackLog, nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}

	if xenditID != "" {
		err := query.Where("xendit_id = ?", xenditID).First(&callbackLog).Error
		if err == nil {
			return &callbackLog, nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}

	if externalID != "" {
		err := query.Where("external_id = ?", externalID).First(&callbackLog).Error
		if err == nil {
			return &callbackLog, nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}

	return nil, nil // Not found, no error
}

func (r *invoiceRepository) CreateCallbackLog(ctx context.Context, log *domain.PaymentCallbackLog) error {
	return r.db.WithContext(ctx).Create(log).Error
}

func (r *invoiceRepository) GetInvoiceWithRelations(ctx context.Context, externalID string) (*domain.Invoice, error) {
	var inv domain.Invoice
	err := r.db.WithContext(ctx).
		Unscoped().
		Preload("Pelanggan").
		Preload("Pelanggan.HargaLayanan").
		Preload("Pelanggan.Langganan").
		Preload("Pelanggan.Langganan.PaketLayanan").
		Preload("Pelanggan.DataTeknis").
		Where("LOWER(xendit_external_id) = LOWER(?) OR LOWER(invoice_number) = LOWER(?)", externalID, externalID).
		First(&inv).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("invoice not found")
		}
		return nil, err
	}
	return &inv, nil
}

func (r *invoiceRepository) GetUnpaidByExternalIDs(ctx context.Context, externalIDs []string) ([]domain.Invoice, error) {
	var invoices []domain.Invoice
	err := r.db.WithContext(ctx).
		Preload("Pelanggan").
		Preload("Pelanggan.HargaLayanan").
		Preload("Pelanggan.Langganan").
		Preload("Pelanggan.Langganan.PaketLayanan").
		Preload("Pelanggan.DataTeknis").
		Where("status_invoice != ?", "Lunas").
		Where("xendit_external_id IN ? OR invoice_number IN ?", externalIDs, externalIDs).
		Find(&invoices).Error
	return invoices, err
}

func (r *invoiceRepository) HasPaidInvoiceForPeriod(ctx context.Context, pelangganID uint64, targetDueDate, endOfPrevMonth time.Time) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&domain.Invoice{}).
		Where("pelanggan_id = ?", pelangganID).
		Where("status_invoice = ?", "Lunas").
		Where("tgl_jatuh_tempo IN ? OR tgl_invoice >= ?", []time.Time{targetDueDate, endOfPrevMonth}, targetDueDate).
		Count(&count).Error
	return count > 0, err
}

func (r *invoiceRepository) UpdateStatusForUnpaidInvoices(ctx context.Context, pelangganID uint64, targetDueDate, endOfPrevMonth time.Time, newStatus string) (int64, error) {
	res := r.db.WithContext(ctx).Model(&domain.Invoice{}).
		Where("pelanggan_id = ?", pelangganID).
		Where("tgl_jatuh_tempo IN ?", []time.Time{targetDueDate, endOfPrevMonth}).
		Where("status_invoice IN ?", []string{"Belum Bayar", "Expired"}).
		Update("status_invoice", newStatus)
	return res.RowsAffected, res.Error
}

func (r *invoiceRepository) GetInvoiceByPelangganAndDueDateRange(ctx context.Context, pelangganID uint64, start, end time.Time) (*domain.Invoice, error) {
	var inv domain.Invoice
	err := r.db.WithContext(ctx).
		Clauses(dbresolver.Write).
		Where("pelanggan_id = ?", pelangganID).
		Where("tgl_jatuh_tempo BETWEEN ? AND ?", start, end).
		Order("CASE WHEN status_invoice = 'Lunas' THEN 1 WHEN status_invoice = 'Belum Bayar' THEN 2 ELSE 3 END, id DESC").
		First(&inv).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &inv, nil
}

func (r *invoiceRepository) GetInvoiceSummary(ctx context.Context) (*domain.InvoiceSummaryStats, error) {
	var summary domain.InvoiceSummaryStats

	type SummaryResult struct {
		Automatic int64 `gorm:"column:automatic_count"`
		Manual    int64 `gorm:"column:manual_count"`
		Reinvoice int64 `gorm:"column:reinvoice_count"`
	}

	var res SummaryResult
	err := r.db.WithContext(ctx).Table("invoices").
		Select(`
			COALESCE(SUM(CASE WHEN invoice_type = 'automatic' THEN 1 ELSE 0 END), 0) AS automatic_count,
			COALESCE(SUM(CASE WHEN invoice_type = 'manual' THEN 1 ELSE 0 END), 0) AS manual_count,
			COALESCE(SUM(CASE WHEN is_reinvoice = 1 OR is_reinvoice = true THEN 1 ELSE 0 END), 0) AS reinvoice_count
		`).
		Where("deleted_at IS NULL").
		Scan(&res).Error

	if err != nil {
		return nil, err
	}

	summary.InvoiceTypes.Automatic = res.Automatic
	summary.InvoiceTypes.Manual = res.Manual
	summary.TotalReinvoice = res.Reinvoice

	return &summary, nil
}

func (r *invoiceRepository) GetRevenueReport(ctx context.Context, params *domain.RevenueReportParams) (*domain.RevenueReportResponse, error) {
	var report domain.RevenueReportResponse

	startDate := params.StartDate
	endDate := params.EndDate
	if endDate != "" && !strings.Contains(endDate, ":") {
		endDate = endDate + " 23:59:59"
	}

	// 1. FINANCIAL SUMMARY (CASH FLOW) - Payments RECEIVED in this period (paid_at)
	// Exact 1-to-1 V4 Python calculation (app/routers/report.py lines 44-88)
	paymentQuery := r.db.WithContext(ctx).Table("invoices").
		Joins("LEFT JOIN pelanggan ON invoices.pelanggan_id = pelanggan.id").
		Where("invoices.deleted_at IS NULL").
		Where("invoices.status_invoice = ?", "Lunas")

	if startDate != "" {
		paymentQuery = paymentQuery.Where("invoices.paid_at >= ?", startDate)
	}
	if endDate != "" {
		paymentQuery = paymentQuery.Where("invoices.paid_at <= ?", endDate)
	}
	if params.Alamat != "" {
		paymentQuery = paymentQuery.Where("pelanggan.alamat = ?", params.Alamat)
	}
	if params.IDBrand != "" {
		paymentQuery = paymentQuery.Where("pelanggan.id_brand = ?", params.IDBrand)
	}

	var totalPemasukan float64
	_ = paymentQuery.Select("COALESCE(SUM(invoices.total_harga), 0)").Row().Scan(&totalPemasukan)

	// Add archive invoices payment sum (matching Python V4 report.py lines 61-79)
	archivePaymentQuery := r.db.WithContext(ctx).Table("invoices_archive").
		Joins("LEFT JOIN pelanggan ON invoices_archive.pelanggan_id = pelanggan.id").
		Where("invoices_archive.status_invoice = ?", "Lunas")

	if startDate != "" {
		archivePaymentQuery = archivePaymentQuery.Where("invoices_archive.paid_at >= ?", startDate)
	}
	if endDate != "" {
		archivePaymentQuery = archivePaymentQuery.Where("invoices_archive.paid_at <= ?", endDate)
	}
	if params.Alamat != "" {
		archivePaymentQuery = archivePaymentQuery.Where("pelanggan.alamat = ?", params.Alamat)
	}
	if params.IDBrand != "" {
		archivePaymentQuery = archivePaymentQuery.Where("pelanggan.id_brand = ?", params.IDBrand)
	}

	var totalPemasukanArchive float64
	_ = archivePaymentQuery.Select("COALESCE(SUM(invoices_archive.total_harga), 0)").Row().Scan(&totalPemasukanArchive)
	totalPemasukan += totalPemasukanArchive

	report.TotalPendapatan = totalPemasukan
	report.FinancialSummary.TotalPemasukan = totalPemasukan
	report.FinancialSummary.SaldoAkhir = totalPemasukan

	// 2. BILLING SUMMARY & TAXES - Invoices BILLED/DUE in this period OR PAID in this period
	// Exact 1-to-1 V4 Python calculation (app/routers/report.py lines 95-200)
	billingQuery := func() *gorm.DB {
		q := r.db.WithContext(ctx).Table("invoices").
			Joins("LEFT JOIN pelanggan ON invoices.pelanggan_id = pelanggan.id").
			Where("invoices.deleted_at IS NULL")

		if startDate != "" {
			q = q.Where("((invoices.status_invoice = 'Lunas' AND (invoices.paid_at >= ? OR (invoices.paid_at IS NULL AND invoices.tgl_invoice >= ?))) OR (invoices.status_invoice != 'Lunas' AND invoices.tgl_jatuh_tempo >= ?))", startDate, startDate, startDate)
		}
		if endDate != "" {
			q = q.Where("((invoices.status_invoice = 'Lunas' AND (invoices.paid_at <= ? OR (invoices.paid_at IS NULL AND invoices.tgl_invoice <= ?))) OR (invoices.status_invoice != 'Lunas' AND invoices.tgl_jatuh_tempo <= ?))", endDate, endDate, endDate)
		}
		if params.Alamat != "" {
			q = q.Where("pelanggan.alamat = ?", params.Alamat)
		}
		if params.IDBrand != "" {
			q = q.Where("pelanggan.id_brand = ?", params.IDBrand)
		}
		return q
	}

	type StatusResult struct {
		Status      string
		Count       int
		Nominal     float64
		Diskon      float64
		TotalAmount float64
	}
	var statusResults []StatusResult
	err := billingQuery().
		Select("status_invoice as status, COUNT(*) as count, SUM(COALESCE(harga_sebelum_diskon, total_harga)) as nominal, SUM(COALESCE(diskon_amount, 0)) as diskon, SUM(total_harga) as total_amount").
		Group("status_invoice").
		Scan(&statusResults).Error
	if err != nil {
		return nil, err
	}

	var totalCount int
	var totalNominal, totalDiskon, totalAmount float64

	for _, res := range statusResults {
		stat := domain.BillStat{
			Count:   res.Count,
			Nominal: res.Nominal,
			Diskon:  res.Diskon,
			Total:   res.TotalAmount,
		}

		totalCount += res.Count
		totalNominal += res.Nominal
		totalDiskon += res.Diskon
		totalAmount += res.TotalAmount

		// Calculate taxes
		tax := domain.TaxStat{}
		if res.TotalAmount > 0 {
			tax.Ppn = math.Floor(res.TotalAmount - (res.TotalAmount / 1.11) + 0.5)
			revenueExclPpn := res.TotalAmount - tax.Ppn
			tax.Bhp = math.Floor(revenueExclPpn * 0.005 + 0.5)
			tax.Uso = math.Floor(revenueExclPpn * 0.0125 + 0.5)
			tax.TotalPajak = tax.Ppn + tax.Bhp + tax.Uso
		}

		switch res.Status {
		case "Lunas":
			report.BillingSummary.Lunas = stat
			report.TaxSummary.Lunas = tax
		case "Belum Bayar", "Belum Dibayar":
			report.BillingSummary.Pending = stat
			report.TaxSummary.Pending = tax
		case "Expired", "Kadaluarsa", "Telat", "Suspend", "Suspended":
			report.BillingSummary.Expired = stat
			report.TaxSummary.Expired = tax
		}
	}

	report.TotalInvoices = totalCount
	report.BillingSummary.TotalTagihan = domain.BillStat{
		Count:   totalCount,
		Nominal: totalNominal,
		Diskon:  totalDiskon,
		Total:   totalAmount,
	}

	report.TaxSummary.Total.Ppn = report.TaxSummary.Lunas.Ppn + report.TaxSummary.Pending.Ppn + report.TaxSummary.Expired.Ppn
	report.TaxSummary.Total.Bhp = report.TaxSummary.Lunas.Bhp + report.TaxSummary.Pending.Bhp + report.TaxSummary.Expired.Bhp
	report.TaxSummary.Total.Uso = report.TaxSummary.Lunas.Uso + report.TaxSummary.Pending.Uso + report.TaxSummary.Expired.Uso
	report.TaxSummary.Total.TotalPajak = report.TaxSummary.Total.Ppn + report.TaxSummary.Total.Bhp + report.TaxSummary.Total.Uso

	// 3. Payment Methods (Only for Lunas)
	type MethodResult struct {
		Method      string
		Count       int
		TotalAmount float64
		Diskon      float64
	}
	var methodResults []MethodResult
	err = billingQuery().
		Select("metode_pembayaran as method, COUNT(*) as count, SUM(total_harga) as total_amount, SUM(diskon_amount) as diskon").
		Where("status_invoice = ?", "Lunas").
		Group("metode_pembayaran").
		Scan(&methodResults).Error
	if err == nil {
		for _, res := range methodResults {
			method := res.Method
			if method == "" {
				method = "Lainnya"
			}
			ppn := math.Floor(res.TotalAmount - (res.TotalAmount / 1.11) + 0.5)
			report.PaymentMethods = append(report.PaymentMethods, domain.PaymentMethodStat{
				Method:      method,
				Count:       res.Count,
				TotalAmount: res.TotalAmount,
				Pajak:       ppn,
				Diskon:      res.Diskon,
			})
		}
	}

	return &report, nil
}

func (r *invoiceRepository) GetRevenueReportDetails(ctx context.Context, params *domain.RevenueReportParams) ([]domain.InvoiceReportItem, error) {
	var items []domain.InvoiceReportItem

	query := r.db.WithContext(ctx).Table("invoices").
		Select("invoices.id, invoices.invoice_number, pelanggan.nama as pelanggan_nama, pelanggan.alamat, invoices.total_harga, invoices.status_invoice, invoices.tgl_invoice, invoices.paid_at as tgl_lunas, invoices.metode_pembayaran as metode, invoices.brand").
		Joins("LEFT JOIN pelanggan ON invoices.pelanggan_id = pelanggan.id").
		Where("invoices.deleted_at IS NULL")

	if params.StartDate != "" {
		query = query.Where("((invoices.status_invoice = 'Lunas' AND (invoices.paid_at >= ? OR (invoices.paid_at IS NULL AND invoices.tgl_invoice >= ?))) OR (invoices.status_invoice != 'Lunas' AND invoices.tgl_jatuh_tempo >= ?))", params.StartDate, params.StartDate, params.StartDate)
	}
	if params.EndDate != "" {
		endDate := params.EndDate
		if !strings.Contains(endDate, ":") {
			endDate = endDate + " 23:59:59"
		}
		query = query.Where("((invoices.status_invoice = 'Lunas' AND (invoices.paid_at <= ? OR (invoices.paid_at IS NULL AND invoices.tgl_invoice <= ?))) OR (invoices.status_invoice != 'Lunas' AND invoices.tgl_jatuh_tempo <= ?))", endDate, endDate, endDate)
	}
	if params.Alamat != "" {
		query = query.Where("pelanggan.alamat = ?", params.Alamat)
	}
	if params.IDBrand != "" {
		query = query.Where("pelanggan.id_brand = ?", params.IDBrand)
	}

	if params.Limit > 0 {
		query = query.Limit(params.Limit)
	}
	if params.Skip > 0 {
		query = query.Offset(params.Skip)
	}

	err := query.Order("COALESCE(invoices.paid_at, invoices.tgl_invoice, invoices.tgl_jatuh_tempo) desc, invoices.id desc").Scan(&items).Error
	return items, err
}

func (r *invoiceRepository) ExportPaymentLinksExcel(ctx context.Context, filters map[string]string) ([]byte, error) {
	var invoices []domain.Invoice
	query := r.db.WithContext(ctx).Preload("Pelanggan").Preload("Langganan.PaketLayanan").Where("deleted_at IS NULL")

	if s, ok := filters["search"]; ok && s != "" {
		query = query.Joins("Pelanggan").Where("pelanggan.nama LIKE ? OR invoices.invoice_number LIKE ?", "%"+s+"%", "%"+s+"%")
	}
	if s, ok := filters["status_invoice"]; ok && s != "" {
		query = query.Where("status_invoice = ?", s)
	}
	if s, ok := filters["start_date"]; ok && s != "" {
		query = query.Where("tgl_invoice >= ?", s)
	}
	if s, ok := filters["end_date"]; ok && s != "" {
		query = query.Where("tgl_invoice <= ?", s+" 23:59:59")
	}

	if err := query.Order("tgl_invoice desc").Find(&invoices).Error; err != nil {
		return nil, err
	}

	f := excelize.NewFile()
	sheet := "Payment Links"
	f.SetSheetName("Sheet1", sheet)

	headers := []string{"No", "Pelanggan", "No. Telepon", "Invoice Number", "Deskripsi", "Alamat", "Total", "Status", "Link Pembayaran"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(sheet, cell, h)
	}

	for r, inv := range invoices {
		row := r + 2
		pName := ""; if inv.Pelanggan != nil { pName = inv.Pelanggan.Nama }
		pPhone := ""; if inv.Pelanggan != nil { pPhone = inv.Pelanggan.NoTelp }
		addr := ""; if inv.Pelanggan != nil { addr = inv.Pelanggan.Alamat }
		link := ""; if inv.PaymentLink != nil { link = *inv.PaymentLink }

		desc := "Biaya berlangganan internet"
		if inv.Langganan != nil && inv.Langganan.PaketLayanan != nil && inv.Langganan.PaketLayanan.Kecepatan > 0 {
			desc = fmt.Sprintf("Biaya berlangganan internet up to %d Mbps", inv.Langganan.PaketLayanan.Kecepatan)
		}

		vals := []interface{}{r + 1, pName, pPhone, inv.InvoiceNumber, desc, addr, inv.TotalHarga, inv.StatusInvoice, link}
		for c, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(c+1, row)
			f.SetCellValue(sheet, cell, v)
		}
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (r *invoiceRepository) GetCustomerPaymentFeatures(ctx context.Context, brand string, location string) ([]domain.MLCustomerRecord, error) {
	type rawCustomerStats struct {
		CustomerID           uint64  `gorm:"column:customer_id"`
		CustomerName         string  `gorm:"column:customer_name"`
		NoTelp               string  `gorm:"column:no_telp"`
		Brand                string  `gorm:"column:brand"`
		TotalInvoices        int     `gorm:"column:total_invoices"`
		PaidInvoices         int     `gorm:"column:paid_invoices"`
		ExpiredInvoices      int     `gorm:"column:expired_invoices"`
		OnTimeInvoices       int     `gorm:"column:on_time_invoices"`
		GraceInvoices        int     `gorm:"column:grace_invoices"`
		LateInvoices         int     `gorm:"column:late_invoices"`
		AvgPaymentDayOfMonth float64 `gorm:"column:avg_payment_day"`
		DaysToPayAvg         float64 `gorm:"column:days_to_pay_avg"`
		MonthlyBill          float64 `gorm:"column:monthly_bill"`
		RecentStatus         string  `gorm:"column:recent_status"`
	}

	query := r.db.WithContext(ctx).Table("pelanggan").
		Select(`
			pelanggan.id AS customer_id,
			pelanggan.nama AS customer_name,
			COALESCE(pelanggan.no_telp, '') AS no_telp,
			COALESCE(pelanggan.id_brand, '') AS brand,
			COUNT(invoices.id) AS total_invoices,
			COALESCE(SUM(CASE WHEN invoices.status_invoice = 'Lunas' THEN 1 ELSE 0 END), 0) AS paid_invoices,
			COALESCE(SUM(CASE WHEN invoices.status_invoice = 'Expired' THEN 1 ELSE 0 END), 0) AS expired_invoices,
			COALESCE(SUM(CASE WHEN invoices.status_invoice = 'Lunas' AND (DAY(invoices.paid_at) <= 1 OR invoices.paid_at <= invoices.tgl_jatuh_tempo) THEN 1 ELSE 0 END), 0) AS on_time_invoices,
			COALESCE(SUM(CASE WHEN invoices.status_invoice = 'Lunas' AND DAY(invoices.paid_at) BETWEEN 2 AND 10 THEN 1 ELSE 0 END), 0) AS grace_invoices,
			COALESCE(SUM(CASE WHEN invoices.status_invoice = 'Lunas' AND DAY(invoices.paid_at) > 10 THEN 1 ELSE 0 END), 0) AS late_invoices,
			COALESCE(AVG(CASE WHEN invoices.status_invoice = 'Lunas' AND invoices.paid_at IS NOT NULL THEN DAY(invoices.paid_at) END), 0) AS avg_payment_day,
			COALESCE(AVG(CASE WHEN invoices.status_invoice = 'Lunas' AND invoices.paid_at IS NOT NULL THEN DATEDIFF(invoices.paid_at, invoices.tgl_invoice) END), 0) AS days_to_pay_avg,
			COALESCE(MAX(invoices.total_harga), 0) AS monthly_bill,
			COALESCE(SUBSTRING_INDEX(GROUP_CONCAT(invoices.status_invoice ORDER BY invoices.id DESC), ',', 1), 'Belum Bayar') AS recent_status
		`).
		Joins("JOIN invoices ON invoices.pelanggan_id = pelanggan.id AND invoices.deleted_at IS NULL").
		Where("pelanggan.deleted_at IS NULL")

	if brand != "" {
		query = query.Where("pelanggan.id_brand = ?", brand)
	}
	if location != "" {
		query = query.Where("pelanggan.alamat = ? OR pelanggan.alamat_2 = ?", location, location)
	}

	var rawStats []rawCustomerStats
	err := query.Group("pelanggan.id, pelanggan.nama, pelanggan.no_telp, pelanggan.id_brand").
		Having("COUNT(invoices.id) > 0").
		Scan(&rawStats).Error

	if err != nil {
		return nil, err
	}

	records := make([]domain.MLCustomerRecord, len(rawStats))
	for i, r := range rawStats {
		onTimeRatio := 0.0
		graceRatio := 0.0
		lateRatio := 0.0
		if r.PaidInvoices > 0 {
			onTimeRatio = math.Round(float64(r.OnTimeInvoices)/float64(r.PaidInvoices)*100) / 100
			graceRatio = math.Round(float64(r.GraceInvoices)/float64(r.PaidInvoices)*100) / 100
			lateRatio = math.Round(float64(r.LateInvoices)/float64(r.PaidInvoices)*100) / 100
		}

		records[i] = domain.MLCustomerRecord{
			CustomerID:           r.CustomerID,
			CustomerName:         r.CustomerName,
			NoTelp:               r.NoTelp,
			Brand:                r.Brand,
			MonthlyBill:          r.MonthlyBill,
			TotalInvoices:        r.TotalInvoices,
			PaidInvoices:         r.PaidInvoices,
			ExpiredInvoices:      r.ExpiredInvoices,
			AvgPaymentDayOfMonth: math.Round(r.AvgPaymentDayOfMonth*10) / 10,
			DaysToPayAvg:         math.Round(r.DaysToPayAvg*10) / 10,
			OnTimeRatio:          onTimeRatio,
			GracePeriodRatio:     graceRatio,
			LateRatio:            lateRatio,
			RecentStatus:         r.RecentStatus,
		}
	}

	return records, nil
}

// Langganan Repository
type langgananRepository struct {
	db *gorm.DB
}

func NewLanggananRepository(db *gorm.DB) domain.LanggananRepository {
	return &langgananRepository{db: db}
}

func (r *langgananRepository) GetAll(ctx context.Context, limit, offset int, filters domain.LanggananFilterParams) ([]domain.Langganan, int64, error) {
	var langganans []domain.Langganan
	var total int64

	dbCount := r.db.WithContext(ctx).Model(&domain.Langganan{}).
		Joins("JOIN pelanggan ON pelanggan.id = langganan.pelanggan_id AND pelanggan.deleted_at IS NULL")

	dbFind := r.db.WithContext(ctx).
		Preload("Pelanggan").
		Preload("PaketLayanan").
		Preload("PaketLayanan.HargaLayanan").
		Joins("JOIN pelanggan ON pelanggan.id = langganan.pelanggan_id AND pelanggan.deleted_at IS NULL")

	if filters.Search != "" {
		dbCount = dbCount.Joins("LEFT JOIN data_teknis ON data_teknis.pelanggan_id = pelanggan.id")
		dbFind = dbFind.Joins("LEFT JOIN data_teknis ON data_teknis.pelanggan_id = pelanggan.id")
	}

	if filters.ForInvoiceSelection {
		dbCount = dbCount.Clauses(dbresolver.Write).Where("langganan.status != ?", "Berhenti")
		dbFind = dbFind.Clauses(dbresolver.Write).Where("langganan.status != ?", "Berhenti")
	}

	if filters.Status != "" && filters.Status != "Semua" {
		dbCount = dbCount.Where("langganan.status = ?", filters.Status)
		dbFind = dbFind.Where("langganan.status = ?", filters.Status)
	}

	if filters.Alamat != "" && filters.Alamat != "Semua" && filters.Alamat != "Semua alamat" {
		dbCount = dbCount.Where("(pelanggan.alamat LIKE ? OR pelanggan.alamat_2 LIKE ?)", "%"+filters.Alamat+"%", "%"+filters.Alamat+"%")
		dbFind = dbFind.Where("(pelanggan.alamat LIKE ? OR pelanggan.alamat_2 LIKE ?)", "%"+filters.Alamat+"%", "%"+filters.Alamat+"%")
	}

	if filters.IDBrand != "" && filters.IDBrand != "Semua" {
		brandCond := "(pelanggan.id_brand = ? OR pelanggan.id_brand IN (SELECT id_brand FROM harga_layanan WHERE brand = ? OR id_brand = ?) OR pelanggan.id_brand IN (SELECT brand FROM harga_layanan WHERE id_brand = ? OR brand = ?))"
		dbCount = dbCount.Where(brandCond, filters.IDBrand, filters.IDBrand, filters.IDBrand, filters.IDBrand, filters.IDBrand)
		dbFind = dbFind.Where(brandCond, filters.IDBrand, filters.IDBrand, filters.IDBrand, filters.IDBrand, filters.IDBrand)
	}

	if filters.Blok != "" && filters.Blok != "Semua" {
		dbCount = dbCount.Where("pelanggan.blok = ?", filters.Blok)
		dbFind = dbFind.Where("pelanggan.blok = ?", filters.Blok)
	}

	if filters.PaketLayananID != "" && filters.PaketLayananID != "0" && filters.PaketLayananID != "Semua" {
		dbCount = dbCount.Where("langganan.paket_layanan_id = ?", filters.PaketLayananID)
		dbFind = dbFind.Where("langganan.paket_layanan_id = ?", filters.PaketLayananID)
	}

	if filters.JatuhTempoStart != "" {
		dbCount = dbCount.Where("langganan.tgl_jatuh_tempo >= ?", filters.JatuhTempoStart)
		dbFind = dbFind.Where("langganan.tgl_jatuh_tempo >= ?", filters.JatuhTempoStart)
	}
	if filters.JatuhTempoEnd != "" {
		dbCount = dbCount.Where("langganan.tgl_jatuh_tempo <= ?", filters.JatuhTempoEnd+" 23:59:59")
		dbFind = dbFind.Where("langganan.tgl_jatuh_tempo <= ?", filters.JatuhTempoEnd+" 23:59:59")
	}

	if filters.CreatedAtStart != "" {
		dbCount = dbCount.Where("langganan.created_at >= ?", filters.CreatedAtStart)
		dbFind = dbFind.Where("langganan.created_at >= ?", filters.CreatedAtStart)
	}
	if filters.CreatedAtEnd != "" {
		dbCount = dbCount.Where("langganan.created_at <= ?", filters.CreatedAtEnd+" 23:59:59")
		dbFind = dbFind.Where("langganan.created_at <= ?", filters.CreatedAtEnd+" 23:59:59")
	}

	if filters.Search != "" {
		searchTerm := "%" + filters.Search + "%"
		searchCond := "(pelanggan.nama LIKE ? OR pelanggan.customer_id LIKE ? OR pelanggan.no_ktp LIKE ? OR data_teknis.id_pelanggan LIKE ? OR pelanggan.no_telp LIKE ? OR pelanggan.email LIKE ? OR pelanggan.alamat LIKE ? OR pelanggan.alamat_2 LIKE ?)"
		dbCount = dbCount.Where(searchCond, searchTerm, searchTerm, searchTerm, searchTerm, searchTerm, searchTerm, searchTerm, searchTerm)
		dbFind = dbFind.Where(searchCond, searchTerm, searchTerm, searchTerm, searchTerm, searchTerm, searchTerm, searchTerm, searchTerm)
	}

	if err := dbCount.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// Build ORDER BY clause from sort parameters with whitelist validation
	orderClause := "langganan.id desc" // default
	allowedSortColumns := map[string]string{
		"pelanggan.nama":     "pelanggan.nama",
		"status":             "langganan.status",
		"harga_final":        "langganan.harga_awal",
		"tgl_jatuh_tempo":    "langganan.tgl_jatuh_tempo",
		"tgl_berhenti":       "langganan.tgl_berhenti",
		"metode_pembayaran":  "langganan.metode_pembayaran",
		"created_at":         "langganan.created_at",
		"id":                 "langganan.id",
	}
	if col, ok := allowedSortColumns[filters.SortBy]; ok {
		direction := "asc"
		if filters.SortOrder == "desc" {
			direction = "desc"
		}
		orderClause = col + " " + direction
	}

	err := dbFind.
		Limit(limit).
		Offset(offset).
		Order(orderClause).
		Find(&langganans).Error
	if err != nil {
		return nil, 0, err
	}

	if filters.ForInvoiceSelection && len(langganans) > 0 {
		var counts []struct {
			LanggananID uint64
			Total       int64
		}
		ids := make([]uint64, len(langganans))
		for i := range langganans {
			ids[i] = langganans[i].ID
		}
		if err := r.db.WithContext(ctx).Model(&domain.Invoice{}).
			Select("langganan_id, COUNT(*) AS total").
			Where("langganan_id IN ?", ids).
			Group("langganan_id").
			Scan(&counts).Error; err != nil {
			return nil, 0, err
		}
		countByLangganan := make(map[uint64]int64, len(counts))
		for _, c := range counts {
			countByLangganan[c.LanggananID] = c.Total
		}
		for i := range langganans {
			langganans[i].JumlahInvoice = countByLangganan[langganans[i].ID]
		}
	}

	return langganans, total, nil
}

func (r *langgananRepository) GetByID(ctx context.Context, id uint64) (*domain.Langganan, error) {
	var lng domain.Langganan
	err := r.db.WithContext(ctx).Preload("Pelanggan").Preload("Pelanggan.DataTeknis").Preload("PaketLayanan").First(&lng, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("langganan not found")
		}
		return nil, err
	}
	return &lng, nil
}

func (r *langgananRepository) GetByPelangganID(ctx context.Context, pelangganID uint64) ([]domain.Langganan, error) {
	var langganans []domain.Langganan
	err := r.db.WithContext(ctx).
		Preload("Pelanggan").
		Preload("PaketLayanan").
		Where("pelanggan_id = ?", pelangganID).
		Find(&langganans).Error
	return langganans, err
}

func (r *langgananRepository) Create(ctx context.Context, langganan *domain.Langganan) error {
	return r.db.WithContext(ctx).Create(langganan).Error
}

func (r *langgananRepository) Update(ctx context.Context, langganan *domain.Langganan) error {
	return r.db.WithContext(ctx).Omit("Pelanggan", "PaketLayanan").Save(langganan).Error
}

func (r *langgananRepository) Delete(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Delete(&domain.Langganan{}, id).Error
}

func (r *langgananRepository) GetActiveByDueDateRange(ctx context.Context, start, end time.Time) ([]domain.Langganan, error) {
	var langganans []domain.Langganan
	err := r.db.WithContext(ctx).
		Preload("Pelanggan").
		Preload("Pelanggan.HargaLayanan").
		Preload("Pelanggan.DataTeknis").
		Preload("PaketLayanan").
		Where("status = ?", "Aktif").
		Where("tgl_jatuh_tempo >= ? AND tgl_jatuh_tempo < ?", start, end).
		Find(&langganans).Error
	return langganans, err
}

func (r *langgananRepository) GetActiveOverdueForSuspend(ctx context.Context, targetDueDate, endOfPrevMonth time.Time) ([]domain.Langganan, error) {
	var langganans []domain.Langganan

	paidSubquery := r.db.Model(&domain.Invoice{}).
		Select("pelanggan_id").
		Where("status_invoice = ?", "Lunas").
		Where("tgl_jatuh_tempo IN ? OR tgl_invoice >= ?", []time.Time{targetDueDate, endOfPrevMonth}, targetDueDate)

	err := r.db.WithContext(ctx).
		Preload("Pelanggan").
		Preload("Pelanggan.DataTeknis").
		Joins("JOIN invoices ON invoices.pelanggan_id = langganan.pelanggan_id").
		Where("langganan.status = ?", "Aktif").
		Where("invoices.tgl_jatuh_tempo IN ?", []time.Time{targetDueDate, endOfPrevMonth}).
		Where("invoices.status_invoice IN ?", []string{"Belum Bayar", "Expired"}).
		Where("langganan.pelanggan_id NOT IN (?)", paidSubquery).
		Group("langganan.id").
		Find(&langganans).Error

	return langganans, err
}

func (r *langgananRepository) GetNewUserLangganans(ctx context.Context) ([]domain.Langganan, error) {
	var langganans []domain.Langganan

	// Subquery to check if customer already has archived invoices
	archivedSubquery := r.db.Model(&domain.InvoiceArchive{}).Select("pelanggan_id")

	err := r.db.WithContext(ctx).
		Preload("Pelanggan").
		Preload("Pelanggan.HargaLayanan").
		Preload("Pelanggan.DataTeknis").
		Preload("PaketLayanan").
		Joins("JOIN pelanggan ON pelanggan.id = langganan.pelanggan_id AND pelanggan.deleted_at IS NULL").
		Joins("LEFT JOIN invoices ON invoices.pelanggan_id = pelanggan.id").
		Where("langganan.status = ?", "Aktif").
		Where("invoices.id IS NULL").
		Where("langganan.pelanggan_id NOT IN (?)", archivedSubquery).
		Order("langganan.id desc").
		Find(&langganans).Error

	return langganans, err
}

func (r *langgananRepository) GetActivePelangganIDs(ctx context.Context) ([]uint64, error) {
	var ids []uint64
	err := r.db.WithContext(ctx).
		Model(&domain.Langganan{}).
		Distinct("pelanggan_id").
		Pluck("pelanggan_id", &ids).Error
	return ids, err
}

