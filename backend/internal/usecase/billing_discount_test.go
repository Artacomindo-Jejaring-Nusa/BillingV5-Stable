package usecase

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"billing-backend/internal/domain"
)

type invoiceDiscountRepo struct {
	domain.DiskonRepository
	discount *domain.Diskon
	calls    int
}

func (r *invoiceDiscountRepo) GetActiveForCluster(_ context.Context, _ string, _ time.Time) (*domain.Diskon, error) {
	r.calls++
	return r.discount, nil
}

type invoicePriceCaptureRepo struct {
	mockInvoiceRepoForGenerate
	err error
}

func (r *invoicePriceCaptureRepo) Create(_ context.Context, inv *domain.Invoice) error {
	r.created = append(r.created, inv)
	return r.err
}

func TestGenerateManualInvoice_Discount(t *testing.T) {
	for _, tc := range []struct {
		name         string
		method       string
		percent      float64
		fallback     bool
		want         float64
		wantDiscount bool
	}{
		{"monthly discount", "Otomatis", 10, false, 198000, true},
		{"full discount", "Otomatis", 100, false, 0, true},
		{"no active discount", "Otomatis", 0, false, 220000, false},
		{"prorate keeps stored price", "Prorate", 10, false, 220000, false},
		{"package price fallback", "Otomatis", 10, true, 198000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			brandID := "test-brand"
			price := 220000.0
			due := time.Now().AddDate(0, 0, 1)
			lang := &domain.Langganan{ID: 1, PelangganID: 1, PaketLayananID: 1, HargaAwal: &price, MetodePembayaran: tc.method, TglJatuhTempo: &due}
			if tc.fallback {
				lang.HargaAwal = nil
			}
			discounts := &invoiceDiscountRepo{}
			if tc.percent > 0 {
				discounts.discount = &domain.Diskon{ID: 7, PersentaseDiskon: tc.percent}
			}
			// Stop at persistence so this test cannot contact the payment gateway.
			stop := errors.New("stop after capturing invoice")
			invoices := &invoicePriceCaptureRepo{err: stop}
			u := NewBillingUsecase(invoices,
				&mockLanggananRepo{data: map[uint64]*domain.Langganan{1: lang}},
				&mockPelangganRepo{data: map[uint64]*domain.Pelanggan{1: {ID: 1, Nama: "Discount test", Alamat: "Test cluster", IDBrand: &brandID}}},
				&mockPaketRepo{data: map[uint64]*domain.PaketLayanan{1: {ID: 1, Harga: 200000}}},
				&mockBrandRepo{data: map[string]*domain.HargaLayanan{brandID: {IDBrand: brandID, Brand: "Test", Pajak: 10}}},
				nil, nil, discounts, nil, nil)
			_, err := u.GenerateManualInvoice(context.Background(), 1)
			if !errors.Is(err, stop) || len(invoices.created) != 1 {
				t.Fatalf("expected capture at persistence, got %v and %d invoices", err, len(invoices.created))
			}
			inv := invoices.created[0]
			if inv.TotalHarga != tc.want {
				t.Errorf("total = %v, want %v", inv.TotalHarga, tc.want)
			}
			if tc.wantDiscount {
				if inv.DiskonID == nil || *inv.DiskonID != 7 || inv.DiskonPersen == nil || *inv.DiskonPersen != tc.percent || inv.DiskonAmount == nil || *inv.DiskonAmount != 220000-tc.want || inv.HargaSebelumDiskon == nil || *inv.HargaSebelumDiskon != 220000 {
					t.Errorf("discount breakdown does not match total: %+v", inv)
				}
			} else if inv.DiskonID != nil || inv.DiskonPersen != nil || inv.DiskonAmount != nil || inv.HargaSebelumDiskon != nil {
				t.Error("undiscounted invoice must not contain discount metadata")
			}
			if tc.method == "Prorate" && discounts.calls != 0 {
				t.Error("prorate must not look up an additional discount")
			}
			if price != 220000 || !inv.TglJatuhTempo.Equal(due) || !lang.TglJatuhTempo.Equal(due) || (tc.fallback && lang.HargaAwal != nil) {
				t.Error("base subscription price or due date changed")
			}
			invoices.created = nil
			u.(*billingUsecase).langgananRepo = &mockLanggananRepoForGenerate{data: []domain.Langganan{*lang}}
			if err := u.GenerateInvoices(context.Background()); err != nil || len(invoices.created) != 1 {
				t.Fatalf("automatic generation: %v, invoices: %d", err, len(invoices.created))
			}
			auto := invoices.created[0]
			if auto.TotalHarga != inv.TotalHarga || !reflect.DeepEqual(auto.DiskonID, inv.DiskonID) || !reflect.DeepEqual(auto.DiskonPersen, inv.DiskonPersen) || !reflect.DeepEqual(auto.DiskonAmount, inv.DiskonAmount) || !reflect.DeepEqual(auto.HargaSebelumDiskon, inv.HargaSebelumDiskon) {
				t.Error("manual and automatic invoices have different discount calculations")
			}
		})
	}
}

func TestApplyInvoiceDiscount_Rounding(t *testing.T) {
	u := &billingUsecase{diskonRepo: &invoiceDiscountRepo{discount: &domain.Diskon{ID: 7, PersentaseDiskon: 10}}}
	inv := &domain.Invoice{TotalHarga: 100.5}
	u.applyInvoiceDiscount(context.Background(), inv, "Otomatis", "Test cluster", time.Now())
	if inv.TotalHarga != 91 || inv.DiskonAmount == nil || *inv.DiskonAmount != 10 || inv.HargaSebelumDiskon == nil || *inv.HargaSebelumDiskon != 100.5 {
		t.Errorf("existing rounding rule changed: %+v", inv)
	}
}
