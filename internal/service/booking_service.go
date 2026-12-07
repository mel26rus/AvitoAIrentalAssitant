package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"text/template"
	"time"

	"avito-ai-host/internal/clients/tuya"

	"avito-ai-host/internal/config"
	"avito-ai-host/internal/model"
	"avito-ai-host/internal/userstate"
)

var (
	ErrSessionNotFound  = errors.New("booking session not found")
	ErrEmptyPIN         = errors.New("empty pin code")
	ErrLockNotEnabled   = errors.New("tuya smart lock is not configured")
	ErrNoActivePIN      = errors.New("no active tuya pin for this booking")
	ErrOfflinePINRevoke = errors.New("legacy offline PIN cannot be revoked remotely; it remains valid until its expiration")
)

type SessionStore interface {
	GetSession(chatID string) (model.Session, bool)
	UpsertSession(sess model.Session) error
	ListSessions() []model.Session
	IsProcessed(eventID string) bool
	MarkProcessed(eventID string) error
	BindTelegramMessage(tgMsgID int, chatID string) error
	ResolveChatByTelegramMessage(tgMsgID int) (string, bool)
	UpsertManualPIN(pin model.ManualPIN) error
	GetManualPIN(id string) (model.ManualPIN, bool)
	DeleteManualPIN(id string) error
	ListManualPINs() []model.ManualPIN
}

type AvitoClient interface {
	GetChats(ctx context.Context, limit int) ([]model.AvitoChat, error)
	SendMessage(ctx context.Context, chatID, text string) error
}

type AIClient interface {
	AnalyzeGuestMessage(ctx context.Context, sess model.Session, msg model.AvitoMessage) (model.ScreeningDecision, error)
	ParseOwnerPINRequest(ctx context.Context, now time.Time, text string) (model.OwnerPINRequest, error)
}

type SmartLockClient interface {
	Enabled() bool
	Mode() string
	CreateTempPassword(ctx context.Context, label string, effectiveTime, invalidTime time.Time) (tuya.TempPasswordResult, error)
	DeleteTempPassword(ctx context.Context, passwordID int64) error
}

type OwnerNotifier interface {
	NotifyOwner(chatID, htmlText string, withApprovalButtons bool) (int, error)
}

type BookingService struct {
	cfg       *config.AppConfig
	startedAt time.Time
	store     SessionStore
	avito     AvitoClient
	ai        AIClient
	lock      SmartLockClient
	notifier  OwnerNotifier
}

func NewBookingService(
	cfg *config.AppConfig,
	store SessionStore,
	avito AvitoClient,
	ai AIClient,
	lock SmartLockClient,
	notifier OwnerNotifier,
) *BookingService {
	return &BookingService{
		cfg:       cfg,
		startedAt: time.Now(),
		store:     store,
		avito:     avito,
		ai:        ai,
		lock:      lock,
		notifier:  notifier,
	}
}

// PollAndProcess опрашивает непрочитанные чаты Авито и обрабатывает новые входящие сообщения.
func (s *BookingService) PollAndProcess(ctx context.Context) error {
	chats, err := s.avito.GetChats(ctx, 20)
	if err != nil {
		return fmt.Errorf("poll avito chats: %w", err)
	}

	for _, ch := range chats {
		messages := ch.Messages
		if len(messages) == 0 && ch.LastMessage != nil {
			messages = []model.AvitoMessage{*ch.LastMessage}
		}
		if len(messages) == 0 {
			continue
		}
		start := 0
		sess, hasSession := s.store.GetSession(ch.ID)
		cutoff := s.startedAt.Truncate(time.Second)
		if hasSession && sess.LastMessageID != "" {
			start = len(messages) - 1
			for i := range messages {
				if messages[i].ID == sess.LastMessageID {
					start = i + 1
					break
				}
			}
		} else {
			for i := range messages {
				if !messages[i].CreatedAt.IsZero() && !messages[i].CreatedAt.Before(cutoff) {
					start = i
					break
				}
			}
		}
		for i := start; i < len(messages); i++ {
			msg := messages[i]
			if msg.ID == "" || s.store.IsProcessed(msg.ID) {
				continue
			}
			// Не считаем старые переписки заявками: обрабатываем только сообщения,
			// созданные после запуска сервиса. API Авито отдаёт время с точностью до секунды.
			if msg.CreatedAt.IsZero() || msg.CreatedAt.Before(cutoff) {
				if err := s.store.MarkProcessed(msg.ID); err != nil {
					slog.Error("mark pre-start event processed", "msg_id", msg.ID, "error", err)
				}
				continue
			}
			if msg.AuthorID == s.cfg.Avito.UserID || msg.Direction == "out" {
				if err := s.store.MarkProcessed(msg.ID); err != nil {
					slog.Error("mark own event processed", "msg_id", msg.ID, "error", err)
				}
				continue
			}
			if err := s.handleIncoming(ctx, ch, msg); err != nil {
				slog.Error("handle incoming avito message", "chat_id", ch.ID, "msg_id", msg.ID, "error", err)
				break
			}
			if err := s.store.MarkProcessed(msg.ID); err != nil {
				slog.Error("mark event processed", "msg_id", msg.ID, "error", err)
			}
		}
	}
	return nil
}

func (s *BookingService) handleIncoming(ctx context.Context, ch model.AvitoChat, msg model.AvitoMessage) error {
	sess, exists := s.store.GetSession(ch.ID)
	if !exists {
		sess = model.Session{
			ChatID:    ch.ID,
			GuestName: ch.GuestName,
			State:     userstate.StateNew,
		}
	}
	sess.LastMessageID = msg.ID
	if sess.State == userstate.StateWaitingDepositRefund {
		return s.handleDepositRefund(ch, msg, sess)
	}
	if msg.Type == "image" {
		sess.GuestRating = ch.GuestRating
		sess.GuestReviewCount = ch.GuestReviewCount
		sess.GuestRatingsKnown = ch.GuestRatingsKnown
		sess.GuestHasRatings = ch.GuestRatingsKnown && (ch.GuestReviewCount > 0 || ch.GuestRating != "")
		sess.State = userstate.StateWaitingPIN
		card := fmt.Sprintf("<b>Получено изображение от гостя</b>\nИмя гостя: <b>%s</b>\nОценка Авито: %s\nПодпись: %s\n\nПроверьте изображение и при необходимости подтвердите оплату перед выдачей PIN.",
			html.EscapeString(sess.GuestName), ratingSummary(ch), html.EscapeString(msg.Text))
		if tgMsgID, err := s.notifier.NotifyOwner(ch.ID, card, true); err == nil && tgMsgID > 0 {
			sess.OwnerMessageID = tgMsgID
			_ = s.store.BindTelegramMessage(tgMsgID, ch.ID)
		}
		return s.store.UpsertSession(sess)
	}

	// Первое касание: отправляем приветственный шаблон и уведомляем владельца
	if sess.State == userstate.StateNew {
		sess.GuestRating = ch.GuestRating
		sess.GuestReviewCount = ch.GuestReviewCount
		sess.GuestRatingsKnown = ch.GuestRatingsKnown
		sess.GuestHasRatings = ch.GuestRatingsKnown && (ch.GuestReviewCount > 0 || ch.GuestRating != "")
		if err := s.sendAvitoText(ctx, ch.ID, s.cfg.Templates.BeforeAccept); err != nil {
			return err
		}
		sess.State = userstate.StateWaitingGuestData
		card := fmt.Sprintf("<b>Новая заявка / сообщение на Авито</b>\nГость: <b>%s</b>\nОценка Авито: %s\nТекст: %s\n\n<i>Отправлен первый шаблон с вопросами.</i>",
			html.EscapeString(ch.GuestName), ratingSummary(ch), html.EscapeString(msg.Text))
		if tgMsgID, err := s.notifier.NotifyOwner(ch.ID, card, true); err == nil && tgMsgID > 0 {
			sess.OwnerMessageID = tgMsgID
			_ = s.store.BindTelegramMessage(tgMsgID, ch.ID)
		}
		return s.store.UpsertSession(sess)
	}

	// Анализ входящего сообщения через Gemini
	decision, err := s.ai.AnalyzeGuestMessage(ctx, sess, msg)
	if err != nil {
		return fmt.Errorf("analyze guest message: %w", err)
	}

	if decision.GuestName != "" {
		sess.GuestName = decision.GuestName
	}
	if ch.GuestRatingsKnown {
		sess.GuestRating = ch.GuestRating
		sess.GuestReviewCount = ch.GuestReviewCount
		sess.GuestRatingsKnown = true
		sess.GuestHasRatings = ch.GuestReviewCount > 0 || ch.GuestRating != ""
	}
	if decision.Age > 0 {
		sess.GuestAge = decision.Age
	}
	if decision.ArrivalTime != "" {
		sess.ArrivalTime = decision.ArrivalTime
	}

	// Сценарий: гость прислал чек об оплате -> уведомляем владельца и ждём PIN-код
	if decision.IsPaymentReceipt {
		sess.State = userstate.StateWaitingPIN
		card := fmt.Sprintf(
			"<b>Получен чек / фото от гостя</b>\nИмя гостя: <b>%s</b>\nОценка Авито: %s\nСообщение: %s\n\nПроверьте банк и нажмите <b>«Выдать PIN через Tuya»</b> (или ответьте на это сообщение вручную PIN-кодом, например <code>1234567#</code>).",
			html.EscapeString(sess.GuestName), ratingSummary(ch), html.EscapeString(msg.Text),
		)
		if tgMsgID, err := s.notifier.NotifyOwner(ch.ID, card, true); err == nil && tgMsgID > 0 {
			sess.OwnerMessageID = tgMsgID
			_ = s.store.BindTelegramMessage(tgMsgID, ch.ID)
		}
		return s.store.UpsertSession(sess)
	}

	// Сценарий: красные флаги -> эскалация владельцу с кнопками
	if decision.HasRedFlags || (sess.GuestRatingsKnown && !sess.GuestHasRatings) {
		sess.State = userstate.StateWaitingOwnerApproval
		reason := decision.RedFlagReason
		if reason == "" && sess.GuestRatingsKnown && !sess.GuestHasRatings {
			reason = "У клиента не подтверждено наличие оценок на Авито"
		}
		card := fmt.Sprintf(
			"<b>Требуется ваше решение</b>\nГость: <b>%s</b> (возраст: %d, заезд: %s)\nОценка Авито: %s\nПричина: %s\nТекст гостя: %s\n\nЧерновик ответа:\n<code>%s</code>",
			html.EscapeString(sess.GuestName), sess.GuestAge, html.EscapeString(sess.ArrivalTime), ratingSummary(ch), html.EscapeString(reason), html.EscapeString(msg.Text), html.EscapeString(decision.SuggestedReply),
		)
		if tgMsgID, err := s.notifier.NotifyOwner(ch.ID, card, true); err == nil && tgMsgID > 0 {
			sess.OwnerMessageID = tgMsgID
			_ = s.store.BindTelegramMessage(tgMsgID, ch.ID)
		}
		return s.store.UpsertSession(sess)
	}

	// Штатный ответ гостю
	if decision.SuggestedReply != "" {
		if err := s.sendAvitoText(ctx, ch.ID, decision.SuggestedReply); err != nil {
			return err
		}
	}
	return s.store.UpsertSession(sess)
}

func (s *BookingService) handleDepositRefund(ch model.AvitoChat, msg model.AvitoMessage, sess model.Session) error {
	card := fmt.Sprintf("<b>Реквизиты для возврата залога</b>\nГость: <b>%s</b>\nДанные: %s", html.EscapeString(sess.GuestName), html.EscapeString(msg.Text))
	if tgMsgID, err := s.notifier.NotifyOwner(ch.ID, card, false); err == nil && tgMsgID > 0 {
		_ = s.store.BindTelegramMessage(tgMsgID, ch.ID)
	}
	sess.State = userstate.StateClosed
	return s.store.UpsertSession(sess)
}

// SendPINToGuest подставляет PIN-код от владельца в шаблон заселения и отправляет гостю.
func (s *BookingService) SendPINToGuest(ctx context.Context, chatID, pin string) error {
	pin = strings.TrimSpace(pin)
	if pin == "" {
		return ErrEmptyPIN
	}
	if !strings.HasSuffix(pin, "#") {
		pin += "#"
	}

	sess, ok := s.store.GetSession(chatID)
	if !ok {
		return ErrSessionNotFound
	}

	text, err := renderTemplate(s.cfg.Templates.CheckinWithPIN, map[string]any{
		"Address":      s.cfg.Apartment.Address,
		"IntercomCode": s.cfg.Apartment.IntercomCode,
		"PIN":          pin,
		"CheckIn":      s.cfg.Apartment.CheckIn,
		"CheckOut":     s.cfg.Apartment.CheckOut,
	})
	if err != nil {
		return fmt.Errorf("render checkin template: %w", err)
	}

	if err := s.sendAvitoText(ctx, chatID, text); err != nil {
		return err
	}

	sess.State = userstate.StateCheckedIn
	return s.store.UpsertSession(sess)
}

// IssueAutoPIN создаёт временный 7-значный PIN через Tuya Cloud API и отправляет инструкцию гостю.
func (s *BookingService) IssueAutoPIN(ctx context.Context, chatID string) (string, error) {
	if s.lock == nil || !s.lock.Enabled() {
		return "", ErrLockNotEnabled
	}
	sess, ok := s.store.GetSession(chatID)
	if !ok {
		return "", ErrSessionNotFound
	}

	effective := sess.CheckInAt
	if effective.IsZero() {
		effective = time.Now()
	}
	invalid := sess.CheckOutAt
	if invalid.IsZero() || !invalid.After(effective) {
		// По умолчанию: до 12:00 следующего дня
		nextDay := effective.AddDate(0, 0, 1)
		invalid = time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day(), 12, 0, 0, 0, effective.Location())
	}

	var res tuya.TempPasswordResult
	if s.cfg.Avito.DryRun {
		pin, err := tuya.GenerateRandomPIN()
		if err != nil {
			return "", err
		}
		res = tuya.TempPasswordResult{PasswordID: 0, PIN: pin}
		slog.Info("DRY_RUN: skipped Tuya CreateTempPassword", "chat_id", chatID, "pin", pin)
	} else {
		var err error
		res, err = s.lock.CreateTempPassword(ctx, sess.GuestName, effective, invalid)
		if err != nil {
			return "", fmt.Errorf("tuya create temp password: %w", err)
		}
	}

	pinWithHash := res.PIN + "#"
	sess.TuyaPasswordID = res.PasswordID
	sess.TuyaPasswordMode = res.Mode
	sess.ActivePIN = pinWithHash
	sess.CheckInAt = effective
	sess.CheckOutAt = invalid
	if err := s.store.UpsertSession(sess); err != nil {
		return "", err
	}

	if err := s.SendPINToGuest(ctx, chatID, pinWithHash); err != nil {
		return "", err
	}
	return pinWithHash, nil
}

// RevokePIN принудительно удаляет временный PIN-код с замка Tuya (например, при отмене брони).
func (s *BookingService) RevokePIN(ctx context.Context, chatID string) error {
	if s.lock == nil || !s.lock.Enabled() {
		return ErrLockNotEnabled
	}
	sess, ok := s.store.GetSession(chatID)
	if !ok {
		return ErrSessionNotFound
	}
	if sess.TuyaPasswordID == 0 {
		return ErrNoActivePIN
	}
	if sess.TuyaPasswordMode == "offline" || (sess.TuyaPasswordMode == "" && s.cfg.Tuya.PasswordMode == "offline") {
		return ErrOfflinePINRevoke
	}
	if !s.cfg.Avito.DryRun {
		if err := s.lock.DeleteTempPassword(ctx, sess.TuyaPasswordID); err != nil {
			return fmt.Errorf("tuya delete temp password: %w", err)
		}
	}
	sess.TuyaPasswordID = 0
	sess.ActivePIN = ""
	sess.State = userstate.StateClosed
	return s.store.UpsertSession(sess)
}

// ApproveBooking переводит бронь в статус принятой и отправляет гостю напоминание об оплате.
func (s *BookingService) ApproveBooking(ctx context.Context, chatID string) error {
	sess, ok := s.store.GetSession(chatID)
	if !ok {
		return ErrSessionNotFound
	}
	if err := s.sendAvitoText(ctx, chatID, s.cfg.Templates.AfterAccept); err != nil {
		return err
	}
	sess.State = userstate.StateWaitingPayment
	return s.store.UpsertSession(sess)
}

// RejectBooking закрывает заявку и сообщает гостю об отказе.
func (s *BookingService) RejectBooking(ctx context.Context, chatID string) error {
	sess, ok := s.store.GetSession(chatID)
	if !ok {
		return ErrSessionNotFound
	}
	if err := s.sendAvitoText(ctx, chatID, "Спасибо за обращение. К сожалению, мы не сможем принять вашу заявку."); err != nil {
		return err
	}
	sess.State = userstate.StateClosed
	return s.store.UpsertSession(sess)
}

// SendPaymentDetails отправляет реквизиты доплаты и залога после предоплаты на Авито.
func (s *BookingService) SendPaymentDetails(ctx context.Context, chatID string) error {
	sess, ok := s.store.GetSession(chatID)
	if !ok {
		return ErrSessionNotFound
	}
	text, err := renderTemplate(s.cfg.Templates.AfterAvitoPayment, map[string]any{
		"DepositRub":     s.cfg.Apartment.DepositRub,
		"PaymentDetails": s.cfg.Apartment.PaymentDetails,
	})
	if err != nil {
		return fmt.Errorf("render payment template: %w", err)
	}
	if err := s.sendAvitoText(ctx, chatID, text); err != nil {
		return err
	}
	sess.State = userstate.StateWaitingPIN
	return s.store.UpsertSession(sess)
}

// RequestDepositRefund отправляет съехавшему гостю запрос номера телефона и банка для возврата залога.
func (s *BookingService) RequestDepositRefund(ctx context.Context, chatID string) error {
	sess, ok := s.store.GetSession(chatID)
	if !ok {
		return ErrSessionNotFound
	}
	if err := s.sendAvitoText(ctx, chatID, s.cfg.Templates.DepositRefundRequest); err != nil {
		return err
	}
	sess.State = userstate.StateWaitingDepositRefund
	return s.store.UpsertSession(sess)
}

// SendReviewRequest благодарит гостя и закрывает активную сессию.
func (s *BookingService) SendReviewRequest(ctx context.Context, chatID string) error {
	sess, ok := s.store.GetSession(chatID)
	if !ok {
		return ErrSessionNotFound
	}
	if err := s.sendAvitoText(ctx, chatID, s.cfg.Templates.ReviewRequest); err != nil {
		return err
	}
	sess.State = userstate.StateClosed
	return s.store.UpsertSession(sess)
}

// SendManualReply отправляет произвольный ответ владельца в чат Авито.
func (s *BookingService) SendManualReply(ctx context.Context, chatID, text string) error {
	return s.sendAvitoText(ctx, chatID, text)
}

func (s *BookingService) ListActiveSessions() []model.Session {
	all := s.store.ListSessions()
	active := make([]model.Session, 0, len(all))
	for _, sess := range all {
		if sess.State != userstate.StateClosed {
			active = append(active, sess)
		}
	}
	return active
}

func (s *BookingService) ResolveChatByReply(tgMsgID int) (model.Session, bool) {
	chatID, ok := s.store.ResolveChatByTelegramMessage(tgMsgID)
	if !ok {
		return model.Session{}, false
	}
	return s.store.GetSession(chatID)
}

func (s *BookingService) sendAvitoText(ctx context.Context, chatID, text string) error {
	if s.cfg.Avito.DryRun {
		slog.Info("DRY_RUN: message NOT sent to Avito", "chat_id", chatID, "text", text)
		return nil
	}
	return s.avito.SendMessage(ctx, chatID, text)
}

func renderTemplate(tplText string, data map[string]any) (string, error) {
	tpl, err := template.New("msg").Parse(tplText)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func ratingSummary(ch model.AvitoChat) string {
	if !ch.GuestRatingsKnown {
		return "не указана"
	}
	if ch.GuestRating == "" {
		return fmt.Sprintf("отзывов: %d", ch.GuestReviewCount)
	}
	if ch.GuestReviewCount > 0 {
		return fmt.Sprintf("%s (%d отзывов)", html.EscapeString(ch.GuestRating), ch.GuestReviewCount)
	}
	return html.EscapeString(ch.GuestRating)
}

// IssueManualPIN разбирает свободный запрос владельца ("выдай ключ на завтра с 12:00 до 12:00...") и создаёт PIN в Tuya.
func (s *BookingService) IssueManualPIN(ctx context.Context, text string) (model.ManualPIN, string, error) {
	moscowLoc, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		moscowLoc = time.FixedZone("MSK", 3*3600)
	}
	now := time.Now().In(moscowLoc)

	parsed, err := s.ai.ParseOwnerPINRequest(ctx, now, text)
	if err != nil {
		return model.ManualPIN{}, "", err
	}
	if !parsed.IsPINRequest {
		return model.ManualPIN{}, "", nil
	}
	if parsed.Clarification != "" || parsed.EffectiveTime == "" || parsed.InvalidTime == "" {
		clar := parsed.Clarification
		if clar == "" {
			clar = "Уточните, пожалуйста, точное время начала и окончания действия ключа."
		}
		return model.ManualPIN{}, clar, nil
	}

	effective, err := time.Parse(time.RFC3339, parsed.EffectiveTime)
	if err != nil {
		return model.ManualPIN{}, "Не удалось распознать дату начала. Пример: «выдай ключ на завтра с 12:00 до 12:00 следующего дня».", nil
	}
	invalid, err := time.Parse(time.RFC3339, parsed.InvalidTime)
	if err != nil || !invalid.After(effective) {
		return model.ManualPIN{}, "Дата окончания должна быть позже даты начала. Уточните интервал, пожалуйста.", nil
	}

	if s.lock == nil || !s.lock.Enabled() {
		return model.ManualPIN{}, "", ErrLockNotEnabled
	}

	var res tuya.TempPasswordResult
	if s.cfg.Avito.DryRun {
		pin, err := tuya.GenerateRandomPIN()
		if err != nil {
			return model.ManualPIN{}, "", err
		}
		res = tuya.TempPasswordResult{PasswordID: 0, PIN: pin, Mode: s.lock.Mode()}
		slog.Info("DRY_RUN: skipped Tuya manual PIN creation", "label", parsed.Label, "pin", pin)
	} else {
		res, err = s.lock.CreateTempPassword(ctx, parsed.Label, effective, invalid)
		if err != nil {
			return model.ManualPIN{}, "", fmt.Errorf("tuya create manual pin: %w", err)
		}
	}

	manual := model.ManualPIN{
		ID:            fmt.Sprintf("m-%d", time.Now().UnixNano()),
		PasswordID:    res.PasswordID,
		Label:         parsed.Label,
		PIN:           res.PIN + "#",
		Mode:          res.Mode,
		EffectiveTime: effective,
		InvalidTime:   invalid,
		CreatedAt:     time.Now(),
	}
	if err := s.store.UpsertManualPIN(manual); err != nil {
		return model.ManualPIN{}, "", err
	}
	return manual, "", nil
}

// RevokeManualPIN удаляет личный временный PIN-код с замка Tuya и из state.json.
func (s *BookingService) RevokeManualPIN(ctx context.Context, manualID string) error {
	pin, ok := s.store.GetManualPIN(manualID)
	if !ok {
		return ErrNoActivePIN
	}
	if pin.PasswordID != 0 && s.lock != nil && s.lock.Enabled() && !s.cfg.Avito.DryRun && pin.Mode == "offline" {
		return ErrOfflinePINRevoke
	}
	if pin.PasswordID != 0 && s.lock != nil && s.lock.Enabled() && !s.cfg.Avito.DryRun && pin.Mode == "online" {
		if err := s.lock.DeleteTempPassword(ctx, pin.PasswordID); err != nil {
			return fmt.Errorf("tuya delete manual pin: %w", err)
		}
	}
	return s.store.DeleteManualPIN(manualID)
}

func (s *BookingService) ListActiveManualPINs() []model.ManualPIN {
	return s.store.ListManualPINs()
}
