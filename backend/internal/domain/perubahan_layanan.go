package domain

import (
	"time"
)

// Status perubahan layanan
const (
	PerubahanStatusPending     = "pending"
	PerubahanStatusDiterapkan  = "diterapkan"
	PerubahanStatusSelesai     = "selesai"
	PerubahanStatusDibatalkan  = "dibatalkan"
)

// PerubahanLayanan records a scheduled package upgrade/downgrade for a subscription.
// The change is applied to the langganan when TglEfektif arrives (manually or by the scheduler).
type PerubahanLayanan struct {
	ID          uint64 `gorm:"primaryKey;autoIncrement" json:"id"`
	LanggananID uint64 `gorm:"index;not null" json:"langganan_id"`
	PelangganID uint64 `gorm:"index" json:"pelanggan_id"`
	PaketLamaID uint64 `gorm:"not null" json:"paket_lama_id"`
	PaketBaruID uint64 `gorm:"not null" json:"paket_baru_id"`
	Jenis       string `gorm:"type:varchar(20);not null;index" json:"jenis"` // upgrade | downgrade
	TglEfektif  time.Time      `gorm:"type:date;index;not null" json:"tgl_efektif"`
	TglKembali  *time.Time     `gorm:"type:date;index" json:"tgl_kembali"` // null = permanen
	Status      string         `gorm:"type:varchar(30);index;not null;default:'pending'" json:"status"`
	Catatan     *string        `gorm:"type:varchar(1000)" json:"catatan"`
	CreatedBy   *string        `gorm:"type:varchar(191)" json:"created_by"`
	AppliedAt   *time.Time     `gorm:"type:datetime" json:"applied_at"`
	CreatedAt   *time.Time     `gorm:"type:datetime;default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt   *time.Time     `gorm:"type:datetime;default:CURRENT_TIMESTAMP;autoUpdateTime" json:"updated_at"`

	Langganan  *Langganan    `gorm:"foreignKey:LanggananID" json:"langganan,omitempty"`
	PaketLama  *PaketLayanan `gorm:"foreignKey:PaketLamaID" json:"paket_lama,omitempty"`
	PaketBaru  *PaketLayanan `gorm:"foreignKey:PaketBaruID" json:"paket_baru,omitempty"`
	Pelanggan  *Pelanggan    `gorm:"foreignKey:PelangganID" json:"pelanggan,omitempty"`
}

// TableName overrides the default table name for PerubahanLayanan
func (PerubahanLayanan) TableName() string {
	return "perubahan_layanan"
}

// PerubahanLayananFilterParams holds list filters
type PerubahanLayananFilterParams struct {
	Search string
	Status string
}
