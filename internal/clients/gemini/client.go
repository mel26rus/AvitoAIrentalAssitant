package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"avito-ai-host/internal/config"
	"avito-ai-host/internal/model"

	"google.golang.org/genai"
)

// Client взаимодействует с Gemini API через проксированный HTTP-клиент (AmneziaVPN).
type Client struct {
	client *genai.Client
	model  string
	apt    config.ApartmentConfig
}

func NewClient(ctx context.Context, cfg config.GeminiConfig, apt config.ApartmentConfig, proxyHTTP *http.Client) (*Client, error) {
	gc, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:     cfg.APIKey,
		Backend:    genai.BackendGeminiAPI,
		HTTPClient: proxyHTTP,
	})
	if err != nil {
		return nil, fmt.Errorf("init genai client: %w", err)
	}
	modelName := cfg.Model
	if modelName == "" {
		modelName = "gemini-2.5-flash"
	}
	return &Client{
		client: gc,
		model:  modelName,
		apt:    apt,
	}, nil
}

// AnalyzeGuestMessage анализирует сообщение гостя по правилам квартиры и возвращает решение в JSON.
func (c *Client) AnalyzeGuestMessage(ctx context.Context, sess model.Session, msg model.AvitoMessage) (model.ScreeningDecision, error) {
	systemPrompt := fmt.Sprintf(`Ты — вежливый и спокойный помощник владельца посуточной квартиры на Авито (%s).
Общайся на «вы», дружелюбно, коротко, без канцеляризмов.

Правила квартиры:
- Заезд с %s, выезд до %s, бесконтактное заселение через умный замок.
- Возраст гостей: строго от %d лет.
- Максимум гостей: %d взрослых и %d ребёнок; одно спальное место (диван не для сна без согласования).
- Залог: %d ₽.
- Курение: %s.
- Вечеринки запрещены, отчётные документы не предоставляются.

Верни СТРОГО JSON без markdown-обёртки с полями:
{
  "guest_name": "имя гостя",
  "age": 0,
  "arrival_time": "время заезда если указано",
  "has_red_flags": true/false,
  "red_flag_reason": "причина если есть (нет возраста/младше 23/неадекватность/ранний заезд/поздний выезд/второе спальное место)",
  "is_payment_receipt": true/false,
  "ready_to_accept": true/false,
  "suggested_reply": "вежливый ответ гостю на русском"
}`,
		c.apt.Title, c.apt.CheckIn, c.apt.CheckOut,
		c.apt.MinAge, c.apt.MaxAdults, c.apt.MaxChildren,
		c.apt.DepositRub, c.apt.SmokingPolicy,
	)

	userContent := fmt.Sprintf(
		"Текущий статус сессии: %s\nИмя гостя в Авито: %s\nТип сообщения: %s\nТекст: %s\nЕсть картинка: %v",
		sess.State, sess.GuestName, msg.Type, msg.Text, msg.ImageURL != "",
	)

	resp, err := c.client.Models.GenerateContent(ctx, c.model, genai.Text(userContent), &genai.GenerateContentConfig{
		SystemInstruction: &genai.Content{
			Parts: []*genai.Part{genai.NewPartFromText(systemPrompt)},
		},
		ResponseMIMEType: "application/json",
	})
	if err != nil {
		return model.ScreeningDecision{}, fmt.Errorf("gemini generate content: %w", err)
	}

	raw := strings.TrimSpace(resp.Text())
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)

	var decision model.ScreeningDecision
	if err := json.Unmarshal([]byte(raw), &decision); err != nil {
		return model.ScreeningDecision{}, fmt.Errorf("parse gemini json: %w", err)
	}
	return decision, nil
}

// ParseOwnerPINRequest разбирает свободный запрос владельца на русском ("выдай ключ на завтра с 12:00 до 12:00 следующего дня").
func (c *Client) ParseOwnerPINRequest(ctx context.Context, now time.Time, text string) (model.OwnerPINRequest, error) {
	systemPrompt := fmt.Sprintf(`Ты парсер запросов владельца квартиры на выдачу временного PIN-кода от умного замка.
Текущее время в часовом поясе Europe/Moscow: %s

Если сообщение пользователя — это просьба выдать ключ / пин-код / доступ на определённое время:
- установи is_pin_request: true
- извлеки label (например: "Друзья", "Сантехник", "Уборка", или "Личный доступ" если не указано)
- вычисли точные даты effective_time и invalid_time в формате RFC3339 с часовым поясом +03:00 (Europe/Moscow).
Если времени не хватает или запрос непонятен, укажи clarification на русском.
Если это НЕ запрос на выдачу ключа — верни is_pin_request: false.

Верни СТРОГО JSON без markdown-обёртки:
{
  "is_pin_request": true/false,
  "label": "метка",
  "effective_time": "2026-12-05T12:00:00+03:00",
  "invalid_time": "2026-12-06T12:00:00+03:00",
  "clarification": ""
}`, now.Format(time.RFC3339))

	resp, err := c.client.Models.GenerateContent(ctx, c.model, genai.Text(text), &genai.GenerateContentConfig{
		SystemInstruction: &genai.Content{
			Parts: []*genai.Part{genai.NewPartFromText(systemPrompt)},
		},
		ResponseMIMEType: "application/json",
	})
	if err != nil {
		return model.OwnerPINRequest{}, fmt.Errorf("gemini parse owner pin request: %w", err)
	}

	raw := strings.TrimSpace(resp.Text())
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)

	var parsed model.OwnerPINRequest
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return model.OwnerPINRequest{}, fmt.Errorf("unmarshal owner pin request: %w", err)
	}
	return parsed, nil
}
