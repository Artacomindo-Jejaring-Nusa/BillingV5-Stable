package http

import (
	"context"
	"testing"

	"billing-backend/internal/domain"
)

type discountDisplayUsecase struct {
	domain.BillingUsecase
	calls int
}

func (u *discountDisplayUsecase) GetDiscountedPrice(_ context.Context, _ string, price float64) float64 {
	u.calls++
	return price * 0.9
}

func TestMapToLanggananResponse_Discount(t *testing.T) {
	for _, tc := range []struct {
		name     string
		method   string
		fallback bool
		want     float64
		calls    int
	}{
		{"monthly", "Otomatis", false, 198000, 1},
		{"prorate", "Prorate", false, 220000, 0},
		{"monthly package fallback", "Otomatis", true, 198000, 1},
		{"prorate package fallback", "Prorate", true, 220000, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			price := 220000.0
			lang := domain.Langganan{
				HargaAwal: &price, MetodePembayaran: tc.method,
				Pelanggan:    &domain.Pelanggan{Alamat: "Test cluster"},
				PaketLayanan: &domain.PaketLayanan{Harga: 200000, HargaLayanan: &domain.HargaLayanan{Pajak: 10}},
			}
			if tc.fallback {
				lang.HargaAwal = nil
			}
			u := &discountDisplayUsecase{}
			h := &BillingHandler{billingUsecase: u}
			response := h.mapToLanggananResponse(context.Background(), lang)
			if response.HargaFinal != tc.want || u.calls != tc.calls {
				t.Errorf("price = %v, calls = %d; want %v, %d", response.HargaFinal, u.calls, tc.want, tc.calls)
			}
			if !tc.fallback && (response.HargaAwal == nil || *response.HargaAwal != price) {
				t.Error("display must preserve the base price")
			}
		})
	}
}
