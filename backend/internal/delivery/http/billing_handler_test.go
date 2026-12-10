package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"billing-backend/internal/domain"
	"github.com/gin-gonic/gin"
)

type mockBillingUsecase struct {
	domain.BillingUsecase
}

func (m *mockBillingUsecase) FetchLangganan(ctx context.Context, page, pageSize int, filters domain.LanggananFilterParams) ([]domain.Langganan, int64, error) {
	return []domain.Langganan{}, 0, nil
}

func (m *mockBillingUsecase) ExportLangganan(ctx context.Context, format string, filters domain.LanggananFilterParams) ([]byte, string, error) {
	return []byte("csv data"), "text/csv", nil
}

func (m *mockBillingUsecase) FetchInvoices(ctx context.Context, page, pageSize int, search, status string, pelangganID *uint64) ([]domain.Invoice, int64, error) {
	return []domain.Invoice{}, 0, nil
}

func (m *mockBillingUsecase) GetInvoiceSummary(ctx context.Context) (*domain.InvoiceSummaryStats, error) {
	return &domain.InvoiceSummaryStats{}, nil
}

func (m *mockBillingUsecase) ExportInvoices(ctx context.Context, format string, search, status string, pelangganID *uint64) ([]byte, string, error) {
	return []byte("csv data"), "text/csv", nil
}

func (m *mockBillingUsecase) ExportPaymentLinksExcel(ctx context.Context, filters map[string]string) ([]byte, error) {
	return []byte("excel data"), nil
}

func (m *mockBillingUsecase) ExportLanggananMultiSheet(ctx context.Context) ([]byte, string, error) {
	return []byte("excel data"), "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", nil
}

func (m *mockBillingUsecase) GetRevenueReport(ctx context.Context, params *domain.RevenueReportParams) (*domain.RevenueReportResponse, error) {
	return &domain.RevenueReportResponse{}, nil
}

func (m *mockBillingUsecase) GetRevenueReportDetails(ctx context.Context, params *domain.RevenueReportParams) ([]domain.InvoiceReportItem, error) {
	return []domain.InvoiceReportItem{}, nil
}

func (m *mockBillingUsecase) GetMLRevenueInsights(ctx context.Context, brand string, location string) (*domain.MLRevenueInsightResponse, error) {
	return &domain.MLRevenueInsightResponse{Status: "success"}, nil
}

func (m *mockBillingUsecase) MarkInvoiceAsPaid(ctx context.Context, id uint64, paymentMethod string) error {
	return nil
}

func TestBillingHandler_GetRevenueReportDetails(t *testing.T) {
	router := setupRouter()
	mockUsecase := &mockBillingUsecase{}
	authMiddleware := func(c *gin.Context) { c.Next() }
	NewBillingHandler(router.Group("/api/v1"), mockUsecase, authMiddleware)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/reports/revenue/details", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func setupRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.Default()
	return r
}

func TestBillingHandler_FetchInvoices(t *testing.T) {
	router := setupRouter()
	mockUsecase := &mockBillingUsecase{}
	authMiddleware := func(c *gin.Context) { c.Next() }
	NewBillingHandler(router.Group("/api/v1"), mockUsecase, authMiddleware)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/invoices", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestBillingHandler_FetchLangganan(t *testing.T) {
	router := setupRouter()
	mockUsecase := &mockBillingUsecase{}
	authMiddleware := func(c *gin.Context) { c.Next() }
	NewBillingHandler(router.Group("/api/v1"), mockUsecase, authMiddleware)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/langganan", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestBillingHandler_ExportInvoices(t *testing.T) {
	router := setupRouter()
	mockUsecase := &mockBillingUsecase{}
	authMiddleware := func(c *gin.Context) { c.Next() }
	NewBillingHandler(router.Group("/api/v1"), mockUsecase, authMiddleware)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/invoices/export?format=csv", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestBillingHandler_ExportPaymentLinksExcel(t *testing.T) {
	router := setupRouter()
	mockUsecase := &mockBillingUsecase{}
	authMiddleware := func(c *gin.Context) { c.Next() }
	NewBillingHandler(router.Group("/api/v1"), mockUsecase, authMiddleware)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/invoices/export-payment-links-excel", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestBillingHandler_GetInvoiceSummary(t *testing.T) {
	router := setupRouter()
	mockUsecase := &mockBillingUsecase{}
	authMiddleware := func(c *gin.Context) { c.Next() }
	NewBillingHandler(router.Group("/api/v1"), mockUsecase, authMiddleware)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/invoices/summary", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestBillingHandler_GetRevenueReport(t *testing.T) {
	router := setupRouter()
	mockUsecase := &mockBillingUsecase{}
	authMiddleware := func(c *gin.Context) { c.Next() }
	NewBillingHandler(router.Group("/api/v1"), mockUsecase, authMiddleware)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/v1/reports/revenue", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestBillingHandler_MarkInvoiceAsPaid(t *testing.T) {
	router := setupRouter()
	mockUsecase := &mockBillingUsecase{}
	authMiddleware := func(c *gin.Context) { c.Next() }
	NewBillingHandler(router.Group("/api/v1"), mockUsecase, authMiddleware)

	w := httptest.NewRecorder()
	reqBody := strings.NewReader(`{"metode_pembayaran":"Cash"}`)
	req, _ := http.NewRequest("POST", "/api/v1/invoices/123/mark-as-paid", reqBody)
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d, body: %s", w.Code, w.Body.String())
	}
}

func TestDataTeknisUnmarshalIgnoresNumericOdp(t *testing.T) {
	var dt domain.DataTeknis
	raw := `{"id_pelanggan":"user1","odp":0,"odp_id":12,"port_odp":"3","pon":"1"}`
	if err := json.Unmarshal([]byte(raw), &dt); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if dt.Odp != nil {
		t.Errorf("expected odp relation to be nil, got %+v", dt.Odp)
	}
	if dt.OdpID == nil || *dt.OdpID != 12 {
		t.Errorf("expected odp_id 12, got %v", dt.OdpID)
	}
	if dt.PortOdp == nil || *dt.PortOdp != 3 {
		t.Errorf("expected port_odp 3, got %v", dt.PortOdp)
	}
	if dt.Pon == nil || *dt.Pon != 1 {
		t.Errorf("expected pon 1, got %v", dt.Pon)
	}
}
