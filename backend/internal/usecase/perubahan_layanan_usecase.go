package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"billing-backend/internal/domain"
	"billing-backend/pkg/logger"
)

type perubahanLayananUsecase struct {
	repo              domain.PerubahanLayananRepository
	langgananRepo     domain.LanggananRepository
	paketRepo         domain.PaketLayananRepository
	dataTeknisRepo    domain.DataTeknisRepository
	pelangganRepo     domain.PelangganRepository
	dataTeknisUsecase domain.DataTeknisUsecase
}

func NewPerubahanLayananUsecase(
	repo domain.PerubahanLayananRepository,
	langgananRepo domain.LanggananRepository,
	paketRepo domain.PaketLayananRepository,
	dataTeknisRepo domain.DataTeknisRepository,
	pelangganRepo domain.PelangganRepository,
	dataTeknisUsecase domain.DataTeknisUsecase,
) domain.PerubahanLayananUsecase {
	return &perubahanLayananUsecase{
		repo:              repo,
		langgananRepo:     langgananRepo,
		paketRepo:         paketRepo,
		dataTeknisRepo:    dataTeknisRepo,
		pelangganRepo:     pelangganRepo,
		dataTeknisUsecase: dataTeknisUsecase,
	}
}

func (u *perubahanLayananUsecase) syncPelangganLayanan(ctx context.Context, pelangganID uint64, namaPaket string) {
	if u.pelangganRepo == nil || namaPaket == "" {
		return
	}
	pel, err := u.pelangganRepo.GetByID(ctx, pelangganID)
	if err != nil || pel == nil {
		return
	}
	pel.Layanan = &namaPaket
	if err := u.pelangganRepo.Update(ctx, pel); err != nil {
		logger.Warn("Gagal update layanan pelanggan %d: %v", pelangganID, err)
	}
}

func (u *perubahanLayananUsecase) syncTechnicalProfile(ctx context.Context, pelangganID uint64, paket *domain.PaketLayanan) {
	if u.dataTeknisUsecase != nil && paket != nil {
		if newProf, err := u.dataTeknisUsecase.AutoSyncProfileForPelanggan(ctx, pelangganID, paket); err == nil {
			if newProf != "" {
				logger.Info("[PerubahanLayanan] Profile PPPoE pelanggan %d otomatis disesuaikan ke %s", pelangganID, newProf)
			}
			return
		} else {
			logger.Warn("Gagal auto-sync profile PPPoE pelanggan %d: %v", pelangganID, err)
		}
	}

	if u.dataTeknisRepo != nil {
		if dt, err := u.dataTeknisRepo.GetByPelangganID(ctx, pelangganID); err == nil && dt != nil {
			dt.MikrotikSyncPending = true
			if err := u.dataTeknisRepo.Update(ctx, dt); err != nil {
				logger.Warn("Gagal menandai sinkronisasi Mikrotik pelanggan %d: %v", pelangganID, err)
			}
		}
	}
}

// parseTanggal menerima format YYYY-MM-DD atau RFC3339.
func parseTanggal(val string) (time.Time, error) {
	val = strings.TrimSpace(val)
	if val == "" {
		return time.Time{}, errors.New("tanggal kosong")
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, val); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local), nil
		}
	}
	return time.Time{}, fmt.Errorf("format tanggal tidak valid: %s", val)
}

func tentukanJenis(lama, baru *domain.PaketLayanan) (string, error) {
	switch {
	case baru.Harga > lama.Harga:
		return "upgrade", nil
	case baru.Harga < lama.Harga:
		return "downgrade", nil
	case baru.Kecepatan > lama.Kecepatan:
		return "upgrade", nil
	case baru.Kecepatan < lama.Kecepatan:
		return "downgrade", nil
	default:
		return "", errors.New("paket baru sama dengan paket saat ini")
	}
}

func (u *perubahanLayananUsecase) Create(ctx context.Context, req *domain.PerubahanLayananRequest, createdBy string) (*domain.PerubahanLayanan, error) {
	langganan, err := u.langgananRepo.GetByID(ctx, req.LanggananID)
	if err != nil {
		return nil, errors.New("langganan tidak ditemukan")
	}
	if strings.EqualFold(langganan.Status, "Berhenti") {
		return nil, errors.New("langganan sudah berhenti")
	}
	if langganan.PaketLayananID == req.PaketBaruID {
		return nil, errors.New("paket baru sama dengan paket saat ini")
	}

	paketLama, err := u.paketRepo.GetByID(ctx, langganan.PaketLayananID)
	if err != nil {
		return nil, errors.New("paket lama tidak ditemukan")
	}
	paketBaru, err := u.paketRepo.GetByID(ctx, req.PaketBaruID)
	if err != nil {
		return nil, errors.New("paket baru tidak ditemukan")
	}

	jenis, err := tentukanJenis(paketLama, paketBaru)
	if err != nil {
		return nil, err
	}

	tglEfektif := time.Now()
	if strings.TrimSpace(req.TglEfektif) != "" {
		tglEfektif, err = parseTanggal(req.TglEfektif)
		if err != nil {
			return nil, errors.New("tanggal efektif tidak valid")
		}
	}

	var tglKembali *time.Time
	if req.TglKembali != nil && strings.TrimSpace(*req.TglKembali) != "" {
		t, err := parseTanggal(*req.TglKembali)
		if err != nil {
			return nil, errors.New("tanggal kembali tidak valid")
		}
		if t.Before(tglEfektif) {
			return nil, errors.New("tanggal kembali tidak boleh sebelum tanggal efektif")
		}
		tglKembali = &t
	}

	item := &domain.PerubahanLayanan{
		LanggananID: langganan.ID,
		PelangganID: langganan.PelangganID,
		PaketLamaID: paketLama.ID,
		PaketBaruID: paketBaru.ID,
		Jenis:       jenis,
		TglEfektif:  tglEfektif,
		TglKembali:  tglKembali,
		Status:      domain.PerubahanStatusPending,
		Catatan:     req.Catatan,
	}
	if createdBy != "" {
		item.CreatedBy = &createdBy
	}

	if err := u.repo.Create(ctx, item); err != nil {
		return nil, err
	}

	if !tglEfektif.After(time.Now()) {
		return u.Apply(ctx, item.ID)
	}

	return u.repo.GetByID(ctx, item.ID)
}

func (u *perubahanLayananUsecase) Fetch(ctx context.Context, page, pageSize int, filters domain.PerubahanLayananFilterParams) ([]domain.PerubahanLayanan, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 25
	}
	return u.repo.GetAll(ctx, pageSize, (page-1)*pageSize, filters)
}

func (u *perubahanLayananUsecase) GetByID(ctx context.Context, id uint64) (*domain.PerubahanLayanan, error) {
	return u.repo.GetByID(ctx, id)
}

// Apply menerapkan paket baru ke langganan. statusAfter menentukan status akhir record.
func (u *perubahanLayananUsecase) apply(ctx context.Context, item *domain.PerubahanLayanan, statusAfter string) (*domain.PerubahanLayanan, error) {
	langganan, err := u.langgananRepo.GetByID(ctx, item.LanggananID)
	if err != nil {
		return nil, errors.New("langganan tidak ditemukan")
	}
	paketBaru, err := u.paketRepo.GetByID(ctx, item.PaketBaruID)
	if err != nil {
		return nil, errors.New("paket baru tidak ditemukan")
	}

	langganan.PaketLayananID = paketBaru.ID
	harga := paketBaru.Harga
	langganan.HargaAwal = &harga
	if err := u.langgananRepo.Update(ctx, langganan); err != nil {
		return nil, err
	}
	u.syncPelangganLayanan(ctx, item.PelangganID, paketBaru.NamaPaket)
	u.syncTechnicalProfile(ctx, item.PelangganID, paketBaru)

	now := time.Now()
	item.Status = statusAfter
	item.AppliedAt = &now
	if err := u.repo.Update(ctx, item); err != nil {
		return nil, err
	}

	return u.repo.GetByID(ctx, item.ID)
}

func (u *perubahanLayananUsecase) Apply(ctx context.Context, id uint64) (*domain.PerubahanLayanan, error) {
	item, err := u.repo.GetByID(ctx, id)
	if err != nil {
		return nil, errors.New("perubahan layanan tidak ditemukan")
	}
	if item.Status != domain.PerubahanStatusPending {
		return nil, errors.New("hanya perubahan berstatus pending yang bisa diterapkan")
	}
	statusAfter := domain.PerubahanStatusDiterapkan
	if item.TglKembali == nil {
		statusAfter = domain.PerubahanStatusSelesai
	}
	return u.apply(ctx, item, statusAfter)
}

func (u *perubahanLayananUsecase) Cancel(ctx context.Context, id uint64) error {
	item, err := u.repo.GetByID(ctx, id)
	if err != nil {
		return errors.New("perubahan layanan tidak ditemukan")
	}
	if item.Status != domain.PerubahanStatusPending {
		return errors.New("hanya perubahan berstatus pending yang bisa dibatalkan")
	}
	item.Status = domain.PerubahanStatusDibatalkan
	return u.repo.Update(ctx, item)
}

func (u *perubahanLayananUsecase) Delete(ctx context.Context, id uint64) error {
	item, err := u.repo.GetByID(ctx, id)
	if err != nil {
		return errors.New("perubahan layanan tidak ditemukan")
	}
	if item.Status == domain.PerubahanStatusDiterapkan {
		return errors.New("perubahan yang sudah diterapkan tidak bisa dihapus, gunakan perubahan balik")
	}
	return u.repo.Delete(ctx, id)
}

// ApplyDue menjalankan perubahan yang tanggal efektifnya sudah tiba.
func (u *perubahanLayananUsecase) ApplyDue(ctx context.Context) (int, error) {
	items, err := u.repo.GetDueToApply(ctx)
	if err != nil {
		return 0, err
	}
	applied := 0
	for _, item := range items {
		statusAfter := domain.PerubahanStatusDiterapkan
		if item.TglKembali == nil {
			statusAfter = domain.PerubahanStatusSelesai
		}
		if _, err := u.apply(ctx, &item, statusAfter); err != nil {
			logger.Warn("Gagal menerapkan perubahan layanan %d: %v", item.ID, err)
			continue
		}
		applied++
	}
	return applied, nil
}

// ReturnDue mengembalikan paket ke paket semula untuk perubahan sementara yang sudah jatuh tempo.
func (u *perubahanLayananUsecase) ReturnDue(ctx context.Context) (int, error) {
	items, err := u.repo.GetDueToReturn(ctx)
	if err != nil {
		return 0, err
	}
	returned := 0
	for _, item := range items {
		langganan, err := u.langgananRepo.GetByID(ctx, item.LanggananID)
		if err != nil {
			logger.Warn("Gagal mengembalikan paket langganan %d: %v", item.LanggananID, err)
			continue
		}
		paketLama, err := u.paketRepo.GetByID(ctx, item.PaketLamaID)
		if err != nil {
			logger.Warn("Paket lama %d tidak ditemukan: %v", item.PaketLamaID, err)
			continue
		}

		langganan.PaketLayananID = paketLama.ID
		harga := paketLama.Harga
		langganan.HargaAwal = &harga
		if err := u.langgananRepo.Update(ctx, langganan); err != nil {
			logger.Warn("Gagal update langganan %d: %v", langganan.ID, err)
			continue
		}
		u.syncPelangganLayanan(ctx, item.PelangganID, paketLama.NamaPaket)
		u.syncTechnicalProfile(ctx, item.PelangganID, paketLama)

		item.Status = domain.PerubahanStatusSelesai
		if err := u.repo.Update(ctx, &item); err != nil {
			logger.Warn("Gagal menandai perubahan layanan %d selesai: %v", item.ID, err)
			continue
		}
		returned++
	}
	return returned, nil
}

func (u *perubahanLayananUsecase) CountPending(ctx context.Context) (int64, error) {
	return u.repo.CountPending(ctx)
}
