package flow

import (
	"context"
	"fmt"
	"html"
	"strings"
	"time"

	"avito-ai-host/internal/service"
	"avito-ai-host/internal/userstate"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type Response struct {
	Text          string
	EditMessageId int
	Keyboard      *tgbotapi.InlineKeyboardMarkup
}

type MainFlow struct {
	bookingService *service.BookingService
}

func NewMainFlow(bookingService *service.BookingService) *MainFlow {
	return &MainFlow{bookingService: bookingService}
}

// HandleOwnerMessage обрабатывает команды, свободные запросы на выдачу PIN и ответы (Reply) владельца.
func (f *MainFlow) HandleOwnerMessage(ctx context.Context, text string, replyToMsgID int) (Response, error) {
	text = strings.TrimSpace(text)

	// Ответ (Reply) на карточку гостя -> ручной PIN или произвольное сообщение на Авито
	if replyToMsgID != 0 {
		sess, ok := f.bookingService.ResolveChatByReply(replyToMsgID)
		if !ok {
			return Response{Text: "Не удалось найти чат Авито для этого сообщения."}, nil
		}
		if sess.State == userstate.StateWaitingPIN {
			if err := f.bookingService.SendPINToGuest(ctx, sess.ChatID, text); err != nil {
				return Response{}, fmt.Errorf("send pin: %w", err)
			}
			return Response{Text: fmt.Sprintf("Инструкция с PIN-кодом отправлена гостю <b>%s</b>.", html.EscapeString(sess.GuestName))}, nil
		}
		if err := f.bookingService.SendManualReply(ctx, sess.ChatID, text); err != nil {
			return Response{}, fmt.Errorf("send manual reply: %w", err)
		}
		return Response{Text: fmt.Sprintf("Сообщение отправлено гостю <b>%s</b>.", html.EscapeString(sess.GuestName))}, nil
	}

	switch {
	case text == "/start" || text == "/help":
		return Response{
			Text: "<b>Avito AI Host запущен</b>\n• <code>/status</code> — активные брони Авито\n• <code>/pins</code> — все активные PIN-коды\n• Напишите текстом, например: <i>«выдай ключ на завтра с 12:00 до 12:00 следующего дня для сантехника»</i>\n• Ответьте (Reply) на карточку гостя, чтобы отправить ручное сообщение или PIN.",
		}, nil

	case text == "/status":
		sessions := f.bookingService.ListActiveSessions()
		if len(sessions) == 0 {
			return Response{Text: "Активных сессий бронирования сейчас нет."}, nil
		}
		var sb strings.Builder
		sb.WriteString("<b>Активные сессии Авито:</b>\n")
		for _, s := range sessions {
			sb.WriteString(fmt.Sprintf("• <b>%s</b> — статус: <code>%s</code> (чат: <code>%s</code>)\n", html.EscapeString(s.GuestName), html.EscapeString(s.State), html.EscapeString(s.ChatID)))
		}
		return Response{Text: sb.String()}, nil

	case text == "/pins":
		sessions := f.bookingService.ListActiveSessions()
		manuals := f.bookingService.ListActiveManualPINs()
		var sb strings.Builder
		sb.WriteString("<b>Активные PIN-коды:</b>\n")
		count := 0
		for _, s := range sessions {
			if s.ActivePIN != "" && (s.CheckOutAt.IsZero() || s.CheckOutAt.After(time.Now())) {
				count++
				sb.WriteString(fmt.Sprintf("• [Авито] <b>%s</b>: <code>%s</code>\n", html.EscapeString(s.GuestName), html.EscapeString(s.ActivePIN)))
			}
		}
		for _, m := range manuals {
			count++
			sb.WriteString(fmt.Sprintf("• [Личный] <b>%s</b>: <code>%s</code> (%s — %s)\n",
				html.EscapeString(m.Label), html.EscapeString(m.PIN), m.EffectiveTime.Format("02.01 15:04"), m.InvalidTime.Format("02.01 15:04")))
		}
		if count == 0 {
			return Response{Text: "Активных PIN-кодов сейчас нет."}, nil
		}
		return Response{Text: sb.String()}, nil

	default:
		// Пробуем разобрать свободный запрос владельца на выдачу временного ключа
		pin, clarification, err := f.bookingService.IssueManualPIN(ctx, text)
		if err != nil {
			return Response{}, err
		}
		if clarification != "" {
			return Response{Text: clarification}, nil
		}
		if pin.PIN != "" {
			msg := fmt.Sprintf(
				"<b>Временный PIN-код создан (%s)</b>\nМетка: <b>%s</b>\nКод: <code>%s</code>\nДействует: %s — %s (МСК)",
				pin.Mode,
				html.EscapeString(pin.Label),
				html.EscapeString(pin.PIN),
				pin.EffectiveTime.Format("02.01.2006 15:04"),
				pin.InvalidTime.Format("02.01.2006 15:04"),
			)
			return Response{Text: msg, Keyboard: BuildRevokeManualPINInline(pin.ID)}, nil
		}
		return Response{Text: "Используйте <code>/status</code>, <code>/pins</code>, напишите запрос на выдачу ключа или ответьте (Reply) на карточку гостя."}, nil
	}
}

// HandleCallback обрабатывает нажатия inline-кнопок владельцем в Telegram.
func (f *MainFlow) HandleCallback(ctx context.Context, data string, msgID int) (Response, error) {
	switch {
	case strings.HasPrefix(data, PrefixApprove):
		chatID := strings.TrimPrefix(data, PrefixApprove)
		if err := f.bookingService.ApproveBooking(ctx, chatID); err != nil {
			return Response{}, err
		}
		return Response{Text: "Отправлено подтверждение и напоминание об оплате на Авито.", EditMessageId: msgID}, nil

	case strings.HasPrefix(data, PrefixReject):
		chatID := strings.TrimPrefix(data, PrefixReject)
		if err := f.bookingService.RejectBooking(ctx, chatID); err != nil {
			return Response{}, err
		}
		return Response{Text: "Заявка отклонена, гостю отправлен ответ.", EditMessageId: msgID}, nil

	case strings.HasPrefix(data, PrefixPayment):
		chatID := strings.TrimPrefix(data, PrefixPayment)
		if err := f.bookingService.SendPaymentDetails(ctx, chatID); err != nil {
			return Response{}, err
		}
		return Response{Text: "Реквизиты доплаты и залога отправлены гостю. Ждём чек.", EditMessageId: msgID}, nil

	case strings.HasPrefix(data, PrefixIssuePIN):
		chatID := strings.TrimPrefix(data, PrefixIssuePIN)
		pin, err := f.bookingService.IssueAutoPIN(ctx, chatID)
		if err != nil {
			return Response{}, err
		}
		return Response{Text: fmt.Sprintf("PIN-код <code>%s</code> создан в Tuya Cloud и отправлен гостю на Авито.", pin), EditMessageId: msgID}, nil

	case strings.HasPrefix(data, PrefixRevokePIN):
		chatID := strings.TrimPrefix(data, PrefixRevokePIN)
		if err := f.bookingService.RevokePIN(ctx, chatID); err != nil {
			return Response{}, err
		}
		return Response{Text: "Временный PIN-код удалён с замка Tuya, сессия закрыта.", EditMessageId: msgID}, nil

	case strings.HasPrefix(data, PrefixRevokeManual):
		manualID := strings.TrimPrefix(data, PrefixRevokeManual)
		if err := f.bookingService.RevokeManualPIN(ctx, manualID); err != nil {
			return Response{}, err
		}
		return Response{Text: "Личный PIN-код отозван и удалён.", EditMessageId: msgID}, nil

	case strings.HasPrefix(data, PrefixRefund):
		chatID := strings.TrimPrefix(data, PrefixRefund)
		if err := f.bookingService.RequestDepositRefund(ctx, chatID); err != nil {
			return Response{}, err
		}
		return Response{Text: "Гостю отправлен запрос реквизитов для возврата залога.", EditMessageId: msgID}, nil

	case strings.HasPrefix(data, PrefixReview):
		chatID := strings.TrimPrefix(data, PrefixReview)
		if err := f.bookingService.SendReviewRequest(ctx, chatID); err != nil {
			return Response{}, err
		}
		return Response{Text: "Просьба об отзыве отправлена, сессия закрыта.", EditMessageId: msgID}, nil

	default:
		return Response{Text: "Неизвестное действие."}, nil
	}
}
