package websocket

import (
	"testing"
	"time"

	"billing-backend/internal/domain"
)

func TestChatHub_HandoverLifecycle(t *testing.T) {
	hub := NewChatHub(nil, nil)
	const roomID uint64 = 42

	if hub.IsRoomHandedOver(roomID) {
		t.Fatal("expected room not to be handed over initially")
	}

	hub.MarkRoomHandedOver(roomID)
	if !hub.IsRoomHandedOver(roomID) {
		t.Fatal("expected room to be handed over after MarkRoomHandedOver")
	}

	hub.ClearRoomHandover(roomID)
	if hub.IsRoomHandedOver(roomID) {
		t.Fatal("expected room handover to be cleared after ClearRoomHandover")
	}
}

func TestHasRecentHandoverInHistory(t *testing.T) {
	now := time.Now()

	tests := []struct {
		name    string
		history []domain.ChatMessage
		want    bool
	}{
		{
			name:    "empty history",
			history: nil,
			want:    false,
		},
		{
			name: "recent system handover confirmation",
			history: []domain.ChatMessage{
				{
					SenderType: "system",
					Message:    "Pesan Anda masuk dalam antrian dan sudah dihubungkan ke Agent kami.\n\n---\n👤 Sesi dialihkan ke Antrean Agen Manusia",
					CreatedAt:  now.Add(-2 * time.Minute),
				},
			},
			want: true,
		},
		{
			name: "old system handover confirmation (> 30m)",
			history: []domain.ChatMessage{
				{
					SenderType: "system",
					Message:    "Pesan Anda masuk dalam antrian dan sudah dihubungkan ke Agent kami.",
					CreatedAt:  now.Add(-45 * time.Minute),
				},
			},
			want: false,
		},
		{
			name: "recent admin message",
			history: []domain.ChatMessage{
				{
					SenderType: "admin",
					Message:    "Halo kak, saya cek dulu ya.",
					CreatedAt:  now.Add(-5 * time.Minute),
				},
			},
			want: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasRecentHandoverInHistory(tc.history); got != tc.want {
				t.Errorf("hasRecentHandoverInHistory() = %v, want %v", got, tc.want)
			}
		})
	}
}
