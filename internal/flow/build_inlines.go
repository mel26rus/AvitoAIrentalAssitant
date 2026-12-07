package flow

import (
	"fmt"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

const (
	PrefixApprove      = "booking:approve:"
	PrefixReject       = "booking:reject:"
	PrefixPayment      = "booking:payment:"
	PrefixIssuePIN     = "booking:issuepin:"
	PrefixRevokePIN    = "booking:revokepin:"
	PrefixRevokeManual = "pin:revoke:"
	PrefixRefund       = "booking:refund:"
	PrefixReview       = "booking:review:"
)

func BuildApprovalInline(chatID string) *tgbotapi.InlineKeyboardMarkup {
	ikb := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("Принять (напомнить оплату)", fmt.Sprintf("%s%s", PrefixApprove, chatID)),
			tgbotapi.NewInlineKeyboardButtonData("Отклонить заявку", fmt.Sprintf("%s%s", PrefixReject, chatID)),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("Выслать реквизиты + залог", fmt.Sprintf("%s%s", PrefixPayment, chatID)),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("Выдать PIN через Tuya", fmt.Sprintf("%s%s", PrefixIssuePIN, chatID)),
			tgbotapi.NewInlineKeyboardButtonData("Отозвать PIN (отмена)", fmt.Sprintf("%s%s", PrefixRevokePIN, chatID)),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("Запросить возврат залога", fmt.Sprintf("%s%s", PrefixRefund, chatID)),
			tgbotapi.NewInlineKeyboardButtonData("Попросить отзыв", fmt.Sprintf("%s%s", PrefixReview, chatID)),
		),
	)
	return &ikb
}

func BuildRevokeManualPINInline(manualID string) *tgbotapi.InlineKeyboardMarkup {
	ikb := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("Отозвать PIN", fmt.Sprintf("%s%s", PrefixRevokeManual, manualID)),
		),
	)
	return &ikb
}
