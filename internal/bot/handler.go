package bot

import (
	"context"
	"fmt"
	"html"
	"log/slog"

	"avito-ai-host/internal/flow"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type Handler struct {
	bot         *tgbotapi.BotAPI
	ownerChatID int64
	flow        *flow.MainFlow
}

func NewHandler(bot *tgbotapi.BotAPI, ownerChatID int64, mainFlow *flow.MainFlow) *Handler {
	return &Handler{
		bot:         bot,
		ownerChatID: ownerChatID,
		flow:        mainFlow,
	}
}

func (h *Handler) SetFlow(mainFlow *flow.MainFlow) {
	h.flow = mainFlow
}

// NotifyOwner реализует service.OwnerNotifier и отправляет карточку владельцу в Telegram.
func (h *Handler) NotifyOwner(chatID, htmlText string, withApprovalButtons bool) (int, error) {
	msg := tgbotapi.NewMessage(h.ownerChatID, htmlText)
	msg.ParseMode = tgbotapi.ModeHTML
	if withApprovalButtons {
		msg.ReplyMarkup = flow.BuildApprovalInline(chatID)
	}
	sent, err := h.bot.Send(msg)
	if err != nil {
		return 0, fmt.Errorf("telegram notify owner: %w", err)
	}
	return sent.MessageID, nil
}

func (h *Handler) Start(ctx context.Context) {
	u := tgbotapi.NewUpdate(0)
	u.Timeout = 30

	updates := h.bot.GetUpdatesChan(u)
	for {
		select {
		case <-ctx.Done():
			slog.Info("Stopping telegram handler...")
			h.bot.StopReceivingUpdates()
			return
		case update, ok := <-updates:
			if !ok {
				return
			}
			if update.CallbackQuery != nil {
				h.handleCallback(ctx, update.CallbackQuery)
			} else if update.Message != nil {
				h.handleMessage(ctx, update.Message)
			}
		}
	}
}

func (h *Handler) handleMessage(ctx context.Context, msg *tgbotapi.Message) {
	if msg.Chat == nil || msg.Chat.ID != h.ownerChatID {
		slog.Warn("Ignored message from unauthorized chat", "chat_id", msg.Chat.ID)
		return
	}

	replyToID := 0
	if msg.ReplyToMessage != nil {
		replyToID = msg.ReplyToMessage.MessageID
	}

	resp, err := h.flow.HandleOwnerMessage(ctx, msg.Text, replyToID)
	if err != nil {
		slog.Error("Handler.handleMessage", "error", err)
		resp.Text = fmt.Sprintf("Ошибка: %s", html.EscapeString(err.Error()))
	}
	h.sendResponse(msg.Chat.ID, resp)
}

func (h *Handler) handleCallback(ctx context.Context, cb *tgbotapi.CallbackQuery) {
	if cb.Message == nil || cb.Message.Chat.ID != h.ownerChatID {
		return
	}
	_, _ = h.bot.Request(tgbotapi.NewCallback(cb.ID, ""))

	resp, err := h.flow.HandleCallback(ctx, cb.Data, cb.Message.MessageID)
	if err != nil {
		slog.Error("Handler.handleCallback", "error", err)
		resp.Text = fmt.Sprintf("Ошибка: %s", html.EscapeString(err.Error()))
	}
	h.sendResponse(cb.Message.Chat.ID, resp)
}

func (h *Handler) sendResponse(chatID int64, resp flow.Response) {
	if resp.Text == "" {
		return
	}
	if resp.EditMessageId != 0 {
		edit := tgbotapi.NewEditMessageText(chatID, resp.EditMessageId, resp.Text)
		edit.ParseMode = tgbotapi.ModeHTML
		if resp.Keyboard != nil {
			edit.ReplyMarkup = resp.Keyboard
		}
		if _, err := h.bot.Send(edit); err == nil {
			return
		}
	}

	newMsg := tgbotapi.NewMessage(chatID, resp.Text)
	newMsg.ParseMode = tgbotapi.ModeHTML
	if resp.Keyboard != nil {
		newMsg.ReplyMarkup = resp.Keyboard
	}
	if _, err := h.bot.Send(newMsg); err != nil {
		slog.Error("Handler.sendResponse", "error", err)
	}
}
