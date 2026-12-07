package model

import "time"

// Session хранит состояние активного диалога по бронированию в state.json.
type Session struct {
	ChatID            string    `json:"chat_id"`
	GuestName         string    `json:"guest_name"`
	GuestHasRatings   bool      `json:"guest_has_ratings"`
	GuestRating       string    `json:"guest_rating,omitempty"`
	GuestReviewCount  int       `json:"guest_review_count,omitempty"`
	GuestRatingsKnown bool      `json:"guest_ratings_known,omitempty"`
	GuestAge          int       `json:"guest_age,omitempty"`
	ArrivalTime       string    `json:"arrival_time,omitempty"`
	CheckInAt         time.Time `json:"check_in_at,omitempty"`
	CheckOutAt        time.Time `json:"check_out_at,omitempty"`
	TuyaPasswordID    int64     `json:"tuya_password_id,omitempty"`
	TuyaPasswordMode  string    `json:"tuya_password_mode,omitempty"`
	ActivePIN         string    `json:"active_pin,omitempty"`
	State             string    `json:"state"`
	LastMessageID     string    `json:"last_message_id,omitempty"`
	OwnerMessageID    int       `json:"owner_message_id,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// AvitoChat представляет чат из Avito Messenger API.
type AvitoChat struct {
	ID                string
	GuestName         string
	GuestID           int64
	GuestRating       string
	GuestReviewCount  int
	GuestRatingsKnown bool
	LastMessage       *AvitoMessage
	Messages          []AvitoMessage
}

// AvitoMessage представляет отдельное сообщение в чате Авито.
type AvitoMessage struct {
	ID        string
	ChatID    string
	AuthorID  int64
	Direction string // "in" или "out"
	Type      string // "text", "image", "system"
	Text      string
	ImageURL  string
	CreatedAt time.Time
}

// ScreeningDecision — структурированный результат анализа переписки от Gemini.
type ScreeningDecision struct {
	GuestName        string `json:"guest_name"`
	Age              int    `json:"age"`
	ArrivalTime      string `json:"arrival_time"`
	HasRedFlags      bool   `json:"has_red_flags"`
	RedFlagReason    string `json:"red_flag_reason"`
	IsPaymentReceipt bool   `json:"is_payment_receipt"`
	ReadyToAccept    bool   `json:"ready_to_accept"`
	SuggestedReply   string `json:"suggested_reply"`
}

// ManualPIN хранит личный временный PIN-код, выданный по запросу владельца (друзья, сантехник, уборка).
type ManualPIN struct {
	ID            string    `json:"id"`
	PasswordID    int64     `json:"password_id,omitempty"`
	Label         string    `json:"label"`
	PIN           string    `json:"pin"`
	Mode          string    `json:"mode"`
	EffectiveTime time.Time `json:"effective_time"`
	InvalidTime   time.Time `json:"invalid_time"`
	CreatedAt     time.Time `json:"created_at"`
}

// OwnerPINRequest — результат разбора свободного запроса владельца в Telegram через Gemini.
type OwnerPINRequest struct {
	IsPINRequest  bool   `json:"is_pin_request"`
	Label         string `json:"label"`
	EffectiveTime string `json:"effective_time"` // RFC3339 в Europe/Moscow
	InvalidTime   string `json:"invalid_time"`   // RFC3339 в Europe/Moscow
	Clarification string `json:"clarification"`
}

// StateSnapshot — корневая структура файла data/state.json.
type StateSnapshot struct {
	Sessions        map[string]Session   `json:"sessions"`
	ProcessedEvents map[string]time.Time `json:"processed_events"`
	TelegramMap     map[int]string       `json:"telegram_map"`
	ManualPINs      map[string]ManualPIN `json:"manual_pins"`
}
