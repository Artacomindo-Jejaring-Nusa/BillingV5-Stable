package repository

import (
	"context"
	"time"

	"billing-backend/internal/domain"

	"gorm.io/gorm"
)

type perubahanLayananRepository struct {
	db *gorm.DB
}

func NewPerubahanLayananRepository(db *gorm.DB) domain.PerubahanLayananRepository {
	return &perubahanLayananRepository{db: db}
}

func (r *perubahanLayananRepository) baseQuery(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).
		Model(&domain.PerubahanLayanan{}).
		Preload("PaketLama").
		Preload("PaketBaru").
		Preload("Langganan.PaketLayanan").
		Joins("LEFT JOIN pelanggan ON pelanggan.id = perubahan_layanan.pelanggan_id AND pelanggan.deleted_at IS NULL")
}

func (r *perubahanLayananRepository) Create(ctx context.Context, p *domain.PerubahanLayanan) error {
	return r.db.WithContext(ctx).Create(p).Error
}

func (r *perubahanLayananRepository) GetAll(ctx context.Context, limit, offset int, filters domain.PerubahanLayananFilterParams) ([]domain.PerubahanLayanan, int64, error) {
	var items []domain.PerubahanLayanan
	var total int64

	dbCount := r.baseQuery(ctx)
	dbFind := r.baseQuery(ctx).Preload("Pelanggan")

	if filters.Status != "" && filters.Status != "Semua" {
		dbCount = dbCount.Where("perubahan_layanan.status = ?", filters.Status)
		dbFind = dbFind.Where("perubahan_layanan.status = ?", filters.Status)
	}

	if filters.Search != "" {
		searchTerm := "%" + filters.Search + "%"
		cond := "(pelanggan.nama LIKE ? OR pelanggan.customer_id LIKE ? OR pelanggan.no_telp LIKE ?)"
		dbCount = dbCount.Where(cond, searchTerm, searchTerm, searchTerm)
		dbFind = dbFind.Where(cond, searchTerm, searchTerm, searchTerm)
	}

	if err := dbCount.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	order := "CASE perubahan_layanan.status WHEN 'pending' THEN 0 WHEN 'diterapkan' THEN 1 ELSE 2 END, perubahan_layanan.tgl_efektif asc"

	if err := dbFind.Order(order).Limit(limit).Offset(offset).Find(&items).Error; err != nil {
		return nil, 0, err
	}

	return items, total, nil
}

func (r *perubahanLayananRepository) GetByID(ctx context.Context, id uint64) (*domain.PerubahanLayanan, error) {
	var item domain.PerubahanLayanan
	if err := r.baseQuery(ctx).Preload("Pelanggan").First(&item, id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *perubahanLayananRepository) Update(ctx context.Context, p *domain.PerubahanLayanan) error {
	return r.db.WithContext(ctx).Save(p).Error
}

func (r *perubahanLayananRepository) Delete(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Delete(&domain.PerubahanLayanan{}, id).Error
}

func (r *perubahanLayananRepository) GetDueToApply(ctx context.Context) ([]domain.PerubahanLayanan, error) {
	var items []domain.PerubahanLayanan
	today := time.Now().Format("2006-01-02")
	err := r.db.WithContext(ctx).
		Where("status = ? AND tgl_efektif <= ?", domain.PerubahanStatusPending, today).
		Find(&items).Error
	return items, err
}

func (r *perubahanLayananRepository) GetDueToReturn(ctx context.Context) ([]domain.PerubahanLayanan, error) {
	var items []domain.PerubahanLayanan
	today := time.Now().Format("2006-01-02")
	err := r.db.WithContext(ctx).
		Where("status = ? AND tgl_kembali IS NOT NULL AND tgl_kembali <= ?", domain.PerubahanStatusDiterapkan, today).
		Find(&items).Error
	return items, err
}

func (r *perubahanLayananRepository) CountPending(ctx context.Context) (int64, error) {
	var total int64
	err := r.db.WithContext(ctx).Model(&domain.PerubahanLayanan{}).
		Where("status IN ?", []string{domain.PerubahanStatusPending, domain.PerubahanStatusDiterapkan}).
		Count(&total).Error
	return total, err
}
