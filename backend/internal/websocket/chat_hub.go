package websocket

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"billing-backend/internal/domain"
	"billing-backend/internal/service"
	"billing-backend/pkg/database"
	"billing-backend/pkg/fcm"

	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	maxMessageSize = 512 * 1024 // 512 KB
)

type ChatClient struct {
	ID          string // Unique client session ID for deduplication
	Hub         *ChatHub
	Conn        *websocket.Conn
	Send        chan []byte
	RoomID      uint64
	Role        string // 'customer' or 'admin'
	SenderID    uint64 // PelangganID or UserID
	SenderName  string
	IsListening bool // if true, admin is listening to all rooms
}

type ChatHub struct {
	chatUsecase    domain.ChatUsecase
	aiService      service.AIService
	rooms          map[uint64]map[*ChatClient]bool
	adminListeners map[*ChatClient]bool
	handoverRooms  map[uint64]time.Time
	register       chan *ChatClient
	unregister     chan *ChatClient
	mu             sync.RWMutex
}

var GlobalChatHub *ChatHub

func NewChatHub(chatUsecase domain.ChatUsecase, aiService service.AIService) *ChatHub {
	return &ChatHub{
		chatUsecase:    chatUsecase,
		aiService:      aiService,
		rooms:          make(map[uint64]map[*ChatClient]bool),
		adminListeners: make(map[*ChatClient]bool),
		handoverRooms:  make(map[uint64]time.Time),
		register:       make(chan *ChatClient),
		unregister:     make(chan *ChatClient),
	}
}

// MarkRoomHandedOver marks a room as handed over to human agents so the bot stops replying.
func (h *ChatHub) MarkRoomHandedOver(roomID uint64) {
	if roomID == 0 {
		return
	}
	h.mu.Lock()
	if h.handoverRooms == nil {
		h.handoverRooms = make(map[uint64]time.Time)
	}
	h.handoverRooms[roomID] = time.Now()
	h.mu.Unlock()
}

// IsRoomHandedOver reports whether the room is currently waiting for or handled by a human agent.
func (h *ChatHub) IsRoomHandedOver(roomID uint64) bool {
	if roomID == 0 {
		return false
	}
	h.mu.RLock()
	at, ok := h.handoverRooms[roomID]
	h.mu.RUnlock()
	if !ok {
		return false
	}
	if time.Since(at) > 2*time.Hour {
		h.ClearRoomHandover(roomID)
		return false
	}
	return true
}

// ClearRoomHandover clears the handover state (e.g. when a room is closed).
func (h *ChatHub) ClearRoomHandover(roomID uint64) {
	if roomID == 0 {
		return
	}
	h.mu.Lock()
	delete(h.handoverRooms, roomID)
	h.mu.Unlock()
}

func hasRecentHandoverInHistory(history []domain.ChatMessage) bool {
	for _, hMsg := range history {
		if hMsg.SenderType == "admin" && time.Since(hMsg.CreatedAt) < 15*time.Minute {
			return true
		}
		if hMsg.SenderType == "system" && time.Since(hMsg.CreatedAt) < 30*time.Minute {
			lower := strings.ToLower(hMsg.Message)
			if strings.Contains(lower, "antrean agen manusia") ||
				strings.Contains(lower, "masuk dalam antrian") ||
				strings.Contains(lower, "diteruskan ke antrean agen cs") ||
				strings.Contains(lower, "dialihkan ke antrean customer support") {
				return true
			}
		}
	}
	return false
}

func (h *ChatHub) Run() {
	log.Println("[WebSocket ChatHub] Running...")
	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			if client.RoomID > 0 {
				if h.rooms[client.RoomID] == nil {
					h.rooms[client.RoomID] = make(map[*ChatClient]bool)
				}
				h.rooms[client.RoomID][client] = true
			}
			if client.Role == "admin" && client.IsListening {
				h.adminListeners[client] = true
			}
			h.mu.Unlock()

			// Saat customer atau admin connect ke room, tandai pesan yang belum terkirim sebagai 'delivered'
			if client.RoomID > 0 {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = h.chatUsecase.MarkDelivered(ctx, client.RoomID, client.Role)
				cancel()

				// Beritahu pihak lawan bicara bahwa pesan sudah sampai (delivered - ceklis 2 abu-abu)
				h.BroadcastToRoomExcept(client.RoomID, client, "message_status_update", map[string]interface{}{
					"room_id":      client.RoomID,
					"status":       domain.ChatStatusDelivered,
					"delivered_at": time.Now(),
				})
			}

		case client := <-h.unregister:
			h.mu.Lock()
			if client.RoomID > 0 && h.rooms[client.RoomID] != nil {
				delete(h.rooms[client.RoomID], client)
				if len(h.rooms[client.RoomID]) == 0 {
					delete(h.rooms, client.RoomID)
				}
			}
			delete(h.adminListeners, client)
			close(client.Send)
			h.mu.Unlock()
		}
	}
}

func (h *ChatHub) RegisterClient(client *ChatClient) {
	h.register <- client
}

func (h *ChatHub) UnregisterClient(client *ChatClient) {
	h.unregister <- client
}

// BroadcastToRoom mengirim pesan ke seluruh peserta di dalam room tertentu dan publish ke Redis
func (h *ChatHub) BroadcastToRoom(roomID uint64, event string, data interface{}) {
	h.broadcastLocalInternal(roomID, event, data, "")
	PublishChatToRedis(roomID, event, data, "")
}

// BroadcastToRoomExcept mengirim pesan ke seluruh peserta di room kecuali pengirim dan publish ke Redis
func (h *ChatHub) BroadcastToRoomExcept(roomID uint64, except *ChatClient, event string, data interface{}) {
	var excID string
	if except != nil {
		excID = except.ID
	}
	h.broadcastLocalInternal(roomID, event, data, excID)
	PublishChatToRedis(roomID, event, data, excID)
}

// BroadcastLocal menyiarkan pesan ke klien lokal di node ini (digunakan saat menerima event dari Redis Pub/Sub)
func (h *ChatHub) BroadcastLocal(roomID uint64, event string, data interface{}, exceptClientID string) {
	h.broadcastLocalInternal(roomID, event, data, exceptClientID)
}

func (h *ChatHub) broadcastLocalInternal(roomID uint64, event string, data interface{}, exceptClientID string) {
	payload, err := json.Marshal(domain.ChatEvent{
		Event: event,
		Data:  data,
	})
	if err != nil {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	// Kirim ke peserta di dalam room
	if roomID > 0 {
		if clients, ok := h.rooms[roomID]; ok {
			for c := range clients {
				if exceptClientID != "" && c.ID == exceptClientID {
					continue
				}
				select {
				case c.Send <- payload:
				default:
				}
			}
		}
	}

	// Kirim juga ke admin listener global
	for admin := range h.adminListeners {
		if exceptClientID != "" && admin.ID == exceptClientID {
			continue
		}
		select {
		case admin.Send <- payload:
		default:
		}
	}
}

// SendDirectToClient mengirim langsung ke satu client spesifik
func (c *ChatClient) SendDirect(event string, data interface{}) {
	payload, err := json.Marshal(domain.ChatEvent{
		Event: event,
		Data:  data,
	})
	if err != nil {
		return
	}
	select {
	case c.Send <- payload:
	default:
	}
}

// ReadPump membaca pesan yang masuk dari socket client
func (c *ChatClient) ReadPump() {
	defer func() {
		c.Hub.UnregisterClient(c)
		c.Conn.Close()
	}()

	c.Conn.SetReadLimit(maxMessageSize)
	_ = c.Conn.SetReadDeadline(time.Now().Add(pongWait))
	c.Conn.SetPongHandler(func(string) error {
		_ = c.Conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, messageBytes, err := c.Conn.ReadMessage()
		if err != nil {
			break
		}

		var raw map[string]interface{}
		if err := json.Unmarshal(messageBytes, &raw); err != nil {
			continue
		}

		event, _ := raw["event"].(string)
		data, _ := raw["data"].(map[string]interface{})

		switch event {
		case "send_message":
			// Pelanggan atau Admin mengirim pesan
			targetRoomID := c.RoomID
			if rID, ok := data["room_id"].(float64); ok && rID > 0 {
				targetRoomID = uint64(rID)
			}
			if targetRoomID == 0 {
				continue
			}

			msgText, _ := data["message"].(string)
			tempID, _ := data["temp_id"].(string)
			msgType, _ := data["message_type"].(string)
			if msgType == "" {
				msgType = "text"
			}
			var attachURL *string
			if urlStr, ok := data["attachment_url"].(string); ok && urlStr != "" {
				attachURL = &urlStr
			}

			if msgText == "" && attachURL == nil {
				continue
			}

			chatMsg := &domain.ChatMessage{
				RoomID:        targetRoomID,
				SenderType:    c.Role,
				SenderID:      c.SenderID,
				SenderName:    c.SenderName,
				Message:       msgText,
				MessageType:   msgType,
				AttachmentURL: attachURL,
				TempID:        tempID,
			}

			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			savedMsg, err := c.Hub.chatUsecase.SendMessage(ctx, chatMsg)
			cancel()

			if err != nil {
				c.SendDirect("message_error", map[string]interface{}{
					"temp_id": tempID,
					"error":   err.Error(),
				})
				continue
			}

			// 1. Balas ke Pengirim: ACK SENT (Ceklis 1 Abu-abu)
			c.SendDirect("ack_sent", map[string]interface{}{
				"id":         savedMsg.ID,
				"temp_id":    tempID,
				"room_id":    savedMsg.RoomID,
				"status":     domain.ChatStatusSent,
				"created_at": savedMsg.CreatedAt,
			})

			// 2. Cek apakah lawan bicara sedang online di dalam room
			hasActivePeer := false
			c.Hub.mu.RLock()
			if clients, ok := c.Hub.rooms[targetRoomID]; ok {
				for peer := range clients {
					if peer != c {
						hasActivePeer = true
						break
					}
				}
			}
			c.Hub.mu.RUnlock()

			// Jika ada lawan bicara online, status otomatis naik ke 'delivered'
			if hasActivePeer {
				ctxDelivered, cancelDelivered := context.WithTimeout(context.Background(), 2*time.Second)
				_ = c.Hub.chatUsecase.MarkDelivered(ctxDelivered, targetRoomID, c.Role)
				cancelDelivered()

				savedMsg.Status = domain.ChatStatusDelivered
				now := time.Now()
				savedMsg.DeliveredAt = &now

				// Update pengirim ke Ceklis 2 Abu-abu
				c.SendDirect("message_status_update", map[string]interface{}{
					"id":           savedMsg.ID,
					"temp_id":      tempID,
					"status":       domain.ChatStatusDelivered,
					"delivered_at": savedMsg.DeliveredAt,
				})
			}

			// 3. Broadcast ke lawan bicara: NEW MESSAGE
			c.Hub.BroadcastToRoomExcept(targetRoomID, c, "new_message", savedMsg)

			// 3b. Jika pesan dikirim oleh ADMIN / CS, kirim Push Notification FCM ke pelanggan
			if c.Role == "admin" {
				go c.Hub.sendFCMToCustomer(targetRoomID, savedMsg)
			}

			// 4. Jika pesan dikirim oleh ADMIN / HUMAN CS:
			// Otomatis ambil alih (assign) room ke admin ini jika belum ditugaskan!
			if c.Role == "admin" && c.SenderID > 0 {
				go func(roomID uint64, adminID uint64) {
					ctxRoom, cancelRoom := context.WithTimeout(context.Background(), 2*time.Second)
					rCheck, _ := c.Hub.chatUsecase.GetRoomByID(ctxRoom, roomID)
					cancelRoom()
					if rCheck != nil && (rCheck.AssignedAdminID == nil || *rCheck.AssignedAdminID == 0) {
						ctxAssign, cancelAssign := context.WithTimeout(context.Background(), 2*time.Second)
						_ = c.Hub.chatUsecase.AssignRoom(ctxAssign, roomID, adminID)
						cancelAssign()

						ctxReload, cancelReload := context.WithTimeout(context.Background(), 2*time.Second)
						updatedRoom, _ := c.Hub.chatUsecase.GetRoomByID(ctxReload, roomID)
						cancelReload()

						c.Hub.BroadcastToRoom(roomID, "room_assigned", map[string]interface{}{
							"room_id":  roomID,
							"admin_id": adminID,
							"room":     updatedRoom,
						})
					}
				}(targetRoomID, c.SenderID)
			}

			// 5. Jika pesan dikirim oleh PELANGGAN (Mobile / Web Portal), proses via AI Assistant
			if c.Role == "customer" && c.Hub.aiService != nil && msgText != "" {
				// A. Periksa apakah pelanggan meminta CS/agen manusia
				if c.Hub.aiService.IsHumanHandoverRequested(msgText) {
					// Jika sesi ini sudah dialihkan ke agen, bot tidak boleh mengirim pesan konfirmasi berulang kali
					if c.Hub.IsRoomHandedOver(targetRoomID) {
						log.Printf("[ChatHub] Handover already active for room %d, skipping duplicate bot confirmation", targetRoomID)
						continue
					}

					c.Hub.MarkRoomHandedOver(targetRoomID)

					// Beritahu admin/CS via broadcast bahwa ada pelanggan di antrean CS (Unassigned)
					c.Hub.BroadcastToRoom(targetRoomID, "human_handover_requested", map[string]interface{}{
						"room_id":        targetRoomID,
						"pelanggan_id":   c.SenderID,
						"pelanggan_name": c.SenderName,
						"message":        "Pelanggan meminta terhubung dengan Customer Support (Unassigned)",
					})

					// Kirim konfirmasi pengalihan sesi ke pelanggan hanya 1 kali
					go func(roomID uint64, custName string) {
						time.Sleep(300 * time.Millisecond)
						greetingName := custName
						if greetingName == "" {
							greetingName = "Kakak"
						}
						confirmText := fmt.Sprintf("Pesan Anda masuk dalam antrian dan sudah dihubungkan ke Agent kami. Staf kami akan segera bergabung dan melayani Anda dalam obrolan ini, Kak %s.\n\n---\n👤 Sesi dialihkan ke Antrean Agen Manusia", greetingName)

						sysMsg := &domain.ChatMessage{
							RoomID:      roomID,
							SenderType:  "system",
							SenderName:  "Asisten Virtual",
							Message:     confirmText,
							MessageType: "text",
							Status:      domain.ChatStatusDelivered,
							TempID:      fmt.Sprintf("sys_%d", time.Now().UnixNano()),
						}
						ctxSys, cancelSys := context.WithTimeout(context.Background(), 3*time.Second)
						savedSysMsg, errSys := c.Hub.chatUsecase.SendMessage(ctxSys, sysMsg)
						cancelSys()
						if errSys == nil {
							c.Hub.BroadcastToRoom(roomID, "new_message", savedSysMsg)
						}
					}(targetRoomID, c.SenderName)

					continue
				}

				// B. Jika bukan permintaan CS manusia, proses otomatis dengan AI Agent
				go func(roomID uint64, userText string, client *ChatClient) {
					// 1. Dapatkan info room & data pelanggan
					ctxRoom, cancelRoom := context.WithTimeout(context.Background(), 4*time.Second)
					room, errRoom := client.Hub.chatUsecase.GetRoomByID(ctxRoom, roomID)
					cancelRoom()
					if errRoom != nil || room == nil {
						return
					}

					// Jika room sudah dialihkan ke antrean agen atau sudah ditugaskan ke admin, hentikan bot
					if client.Hub.IsRoomHandedOver(roomID) {
						log.Printf("[ChatHub] AI skipped: Room %d is already in human agent queue", roomID)
						return
					}
					if room.AssignedAdminID != nil && *room.AssignedAdminID > 0 {
						log.Printf("[ChatHub] AI skipped: Room %d is assigned to admin #%d", roomID, *room.AssignedAdminID)
						return
					}

					// Cek apakah ada admin/CS yang sedang aktif berada di room WebSocket saat ini
					hasActiveAdminPeer := false
					client.Hub.mu.RLock()
					if clients, ok := client.Hub.rooms[roomID]; ok {
						for peer := range clients {
							if peer.Role == "admin" {
								hasActiveAdminPeer = true
								break
							}
						}
					}
					client.Hub.mu.RUnlock()
					if hasActiveAdminPeer {
						log.Printf("[ChatHub] AI skipped: Room %d has active human admin peer in websocket", roomID)
						return
					}

					// 2. Ambil riwayat percakapan untuk mengecek apakah obrolan sedang aktif ditangani CS manusia atau sudah dialihkan ke antrean
					ctxHist, cancelHist := context.WithTimeout(context.Background(), 4*time.Second)
					history, _ := client.Hub.chatUsecase.GetRoomMessages(ctxHist, roomID, 40, 0)
					cancelHist()

					if hasRecentHandoverInHistory(history) {
						client.Hub.MarkRoomHandedOver(roomID)
						log.Printf("[ChatHub] AI skipped: Room %d has recent admin reply or active handover in history", roomID)
						return
					}

					// 3. Tampilkan indikator "sedang mengetik..." ke pelanggan
					client.Hub.BroadcastToRoom(roomID, "typing", map[string]interface{}{
						"room_id":   roomID,
						"is_typing": true,
						"sender":    "Asisten Virtual AI",
					})

					// 4. Panggil AI Service (9Router atau ML Local)
					ctxAI, cancelAI := context.WithTimeout(context.Background(), 25*time.Second)
					aiReply, needsHandover, errAI := client.Hub.aiService.GenerateReplyWithHandover(ctxAI, room, history, userText)
					cancelAI()

					// Matikan indikator mengetik
					client.Hub.BroadcastToRoom(roomID, "typing", map[string]interface{}{
						"room_id":   roomID,
						"is_typing": false,
						"sender":    "Asisten Virtual AI",
					})

					if errAI != nil {
						log.Printf("[ChatHub] AI GenerateReply error for room %d: %v. Menggunakan balasan darurat...", roomID, errAI)
						greetingName := "Kakak"
						if room != nil && room.Pelanggan != nil && room.Pelanggan.Nama != "" {
							greetingName = room.Pelanggan.Nama
						}
						aiReply = fmt.Sprintf("Halo Kak %s! Terima kasih sudah menghubungi kami. Pesan Kakak sudah kami terima dan staf Customer Care kami akan segera melayani Kakak. Mohon tunggu sebentar ya Kak. 🙏\n\n---\n🤖 Diteruskan ke Antrean Agen CS", greetingName)
						needsHandover = true
					}

					// 5. Simpan balasan AI ke database
					aiMsg := &domain.ChatMessage{
						RoomID:      roomID,
						SenderType:  "system",
						SenderName:  "Asisten Virtual",
						Message:     aiReply,
						MessageType: "text",
						Status:      domain.ChatStatusDelivered,
						TempID:      fmt.Sprintf("ai_%d", time.Now().UnixNano()),
					}

					ctxSave, cancelSave := context.WithTimeout(context.Background(), 3*time.Second)
					savedAIMsg, errSave := client.Hub.chatUsecase.SendMessage(ctxSave, aiMsg)
					cancelSave()

					if errSave == nil {
						// 6. Broadcast balasan AI ke room (pelanggan & admin)
						client.Hub.BroadcastToRoom(roomID, "new_message", savedAIMsg)
						// Kirim FCM Push Notification ke aplikasi mobile pelanggan jika sedang tidak di room / background
						go client.Hub.sendFCMToCustomer(roomID, savedAIMsg)
					}

					// 7. Jika pertanyaan tidak terselesaikan oleh ML (fallback, komplain, kata kasar, atau butuh CS),
					// siarkan notifikasi ke antrean Customer Support (status tetap Unassigned sampai diambil alih oleh admin)
					if needsHandover {
						client.Hub.MarkRoomHandedOver(roomID)
						log.Printf("[ChatHub] Handover to human CS queue triggered for room %d (Unassigned)", roomID)

						client.Hub.BroadcastToRoom(roomID, "human_handover_requested", map[string]interface{}{
							"room_id":        roomID,
							"pelanggan_id":   client.SenderID,
							"pelanggan_name": client.SenderName,
							"message":        "Pertanyaan dialihkan oleh sistem AI ke antrean Customer Support (Unassigned)",
						})
					}
				}(targetRoomID, msgText, c)
			}

		case "ack_delivered":
			// Device lawan bicara mengonfirmasi telah menerima pesan (Ceklis 2 Abu-abu)
			targetRoomID := c.RoomID
			if rID, ok := data["room_id"].(float64); ok && rID > 0 {
				targetRoomID = uint64(rID)
			}
			msgIDFloat, ok := data["message_id"].(float64)
			if ok && targetRoomID > 0 {
				msgID := uint64(msgIDFloat)
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = c.Hub.chatUsecase.MarkDelivered(ctx, targetRoomID, c.Role)
				cancel()

				c.Hub.BroadcastToRoom(targetRoomID, "message_status_update", map[string]interface{}{
					"id":           msgID,
					"status":       domain.ChatStatusDelivered,
					"delivered_at": time.Now(),
				})
			}

		case "read_room":
			// Pengguna sedang aktif membuka layar chatroom (Ceklis 2 Biru)
			targetRoomID := c.RoomID
			if rID, ok := data["room_id"].(float64); ok && rID > 0 {
				targetRoomID = uint64(rID)
			}
			if targetRoomID > 0 {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = c.Hub.chatUsecase.MarkRead(ctx, targetRoomID, c.Role)
				cancel()

				// Beritahu seluruh peserta bahwa semua pesan di room ini sudah DIBACA
				c.Hub.BroadcastToRoom(targetRoomID, "room_read", map[string]interface{}{
					"room_id": targetRoomID,
					"read_by": c.Role,
					"read_at": time.Now(),
				})
			}

		case "typing":
			// Live typing indicator
			targetRoomID := c.RoomID
			if rID, ok := data["room_id"].(float64); ok && rID > 0 {
				targetRoomID = uint64(rID)
			}
			if targetRoomID > 0 {
				isTyping, _ := data["is_typing"].(bool)
				c.Hub.BroadcastToRoomExcept(targetRoomID, c, "typing_indicator", map[string]interface{}{
					"room_id":   targetRoomID,
					"sender":    c.SenderName,
					"is_typing": isTyping,
				})
			}

		case "close_room":
			targetRoomID := c.RoomID
			if rID, ok := data["room_id"].(float64); ok && rID > 0 {
				targetRoomID = uint64(rID)
			}
			if targetRoomID > 0 {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = c.Hub.chatUsecase.UpdateRoomStatus(ctx, targetRoomID, "closed")
				cancel()

				c.Hub.BroadcastToRoom(targetRoomID, "room_status_update", map[string]interface{}{
					"room_id": targetRoomID,
					"status":  "closed",
				})
			}

		case "reopen_room":
			targetRoomID := c.RoomID
			if rID, ok := data["room_id"].(float64); ok && rID > 0 {
				targetRoomID = uint64(rID)
			}
			if targetRoomID > 0 {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = c.Hub.chatUsecase.UpdateRoomStatus(ctx, targetRoomID, "open")
				cancel()

				c.Hub.BroadcastToRoom(targetRoomID, "room_status_update", map[string]interface{}{
					"room_id": targetRoomID,
					"status":  "open",
				})
			}
		}
	}
}

// WritePump menulis pesan ke websocket connection
func (c *ChatClient) WritePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.Conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.Send:
			_ = c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = c.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			w, err := c.Conn.NextWriter(websocket.TextMessage)
			if err != nil {
				return
			}
			_, _ = w.Write(message)

			// Drain queued messages
			n := len(c.Send)
			for i := 0; i < n; i++ {
				_, _ = w.Write([]byte{'\n'})
				_, _ = w.Write(<-c.Send)
			}

			if err := w.Close(); err != nil {
				return
			}

		case <-ticker.C:
			_ = c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// sendFCMToCustomer sends an FCM Push Notification to customer's mobile app when CS replies
func (h *ChatHub) sendFCMToCustomer(roomID uint64, msg *domain.ChatMessage) {
	if roomID == 0 || msg == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	room, err := h.chatUsecase.GetRoomByID(ctx, roomID)
	cancel()
	if err != nil || room == nil || room.PelangganID == 0 {
		return
	}

	db := database.GetDB()
	if db == nil {
		return
	}

	var tokens []domain.PelangganFcmToken
	if err := db.Where("pelanggan_id = ?", room.PelangganID).Find(&tokens).Error; err != nil || len(tokens) == 0 {
		log.Printf("[ChatHub] sendFCMToCustomer: room %d, pelanggan %d has no registered FCM tokens", roomID, room.PelangganID)
		return
	}

	tokenStrings := make([]string, 0, len(tokens))
	for _, t := range tokens {
		if t.Token != "" {
			tokenStrings = append(tokenStrings, t.Token)
		}
	}

	if len(tokenStrings) == 0 {
		return
	}
	log.Printf("[ChatHub] sendFCMToCustomer: room %d, pelanggan %d, dispatching push to %d FCM device(s)", roomID, room.PelangganID, len(tokenStrings))

	senderTitle := msg.SenderName
	if senderTitle == "" || senderTitle == "admin" {
		senderTitle = "Customer Support"
	}

	bodyText := msg.Message
	if msg.MessageType == "image" {
		bodyText = "📷 Mengirim foto"
	}

	data := map[string]string{
		"type":        "chat",
		"room_id":     fmt.Sprintf("%d", roomID),
		"sender_name": senderTitle,
	}

	sendCtx, sendCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer sendCancel()

	fcm.SendToCustomerTokens(sendCtx, tokenStrings, senderTitle, bodyText, data)
}

