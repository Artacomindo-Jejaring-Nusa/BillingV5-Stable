package domain

import (
	"context"
)

// PerubahanLayananRepository defines DB contracts for scheduled package changes
type PerubahanLayananRepository interface {
	Create(ctx context.Context, p *PerubahanLayanan) error
	GetAll(ctx context.Context, limit, offset int, filters PerubahanLayananFilterParams) ([]PerubahanLayanan, int64, error)
	GetByID(ctx context.Context, id uint64) (*PerubahanLayanan, error)
	Update(ctx context.Context, p *PerubahanLayanan) error
	Delete(ctx context.Context, id uint64) error
	GetDueToApply(ctx context.Context) ([]PerubahanLayanan, error)
	GetDueToReturn(ctx context.Context) ([]PerubahanLayanan, error)
	CountPending(ctx context.Context) (int64, error)
}

// PerubahanLayananRequest is the payload to create a scheduled change
type PerubahanLayananRequest struct {
	LanggananID uint64  `json:"langganan_id" binding:"required"`
	PaketBaruID uint64  `json:"paket_baru_id" binding:"required"`
	TglEfektif  string  `json:"tgl_efektif"`
	TglKembali  *string `json:"tgl_kembali"`
	Catatan     *string `json:"catatan"`
}

// PerubahanLayananUsecase defines business logic for scheduled package changes
type PerubahanLayananUsecase interface {
	Create(ctx context.Context, req *PerubahanLayananRequest, createdBy string) (*PerubahanLayanan, error)
	Fetch(ctx context.Context, page, pageSize int, filters PerubahanLayananFilterParams) ([]PerubahanLayanan, int64, error)
	GetByID(ctx context.Context, id uint64) (*PerubahanLayanan, error)
	Apply(ctx context.Context, id uint64) (*PerubahanLayanan, error)
	Cancel(ctx context.Context, id uint64) error
	Delete(ctx context.Context, id uint64) error
	ApplyDue(ctx context.Context) (int, error)
	ReturnDue(ctx context.Context) (int, error)
	CountPending(ctx context.Context) (int64, error)
}
