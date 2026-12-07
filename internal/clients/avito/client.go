package avito

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"avito-ai-host/internal/model"
)

// Client реализует работу с официальным Avito Messenger API (прямое соединение без прокси).
type Client struct {
	baseURL      string
	clientID     string
	clientSecret string
	userID       int64
	httpClient   *http.Client

	mu          sync.Mutex
	accessToken string
	tokenExpiry time.Time
}

func NewClient(baseURL, clientID, clientSecret string, userID int64, directHTTP *http.Client) *Client {
	if baseURL == "" {
		baseURL = "https://api.avito.ru"
	}
	return &Client{
		baseURL:      strings.TrimRight(baseURL, "/"),
		clientID:     clientID,
		clientSecret: clientSecret,
		userID:       userID,
		httpClient:   directHTTP,
	}
}

func (c *Client) getToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.accessToken != "" && time.Now().Before(c.tokenExpiry.Add(-time.Minute)) {
		return c.accessToken, nil
	}

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", c.clientID)
	form.Set("client_secret", c.clientSecret)

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.baseURL+"/token",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return "", fmt.Errorf("avito build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("avito token request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("avito token status %d: %s", resp.StatusCode, string(body))
	}

	var payload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", fmt.Errorf("avito decode token: %w", err)
	}

	c.accessToken = payload.AccessToken
	c.tokenExpiry = time.Now().Add(time.Duration(payload.ExpiresIn) * time.Second)
	return c.accessToken, nil
}

// GetChats возвращает список последних непрочитанных/активных чатов пользователя.
func (c *Client) GetChats(ctx context.Context, limit int) ([]model.AvitoChat, error) {
	token, err := c.getToken(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}

	endpoint := fmt.Sprintf("%s/messenger/v2/accounts/%d/chats?limit=%d&offset=0", c.baseURL, c.userID, limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("avito build chats request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("avito get chats: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("avito get chats status %d: %s", resp.StatusCode, string(body))
	}

	var raw struct {
		Chats []struct {
			ID    string `json:"id"`
			Users []struct {
				ID           int64           `json:"id"`
				Name         string          `json:"name"`
				Rating       json.RawMessage `json:"rating"`
				Ratings      json.RawMessage `json:"ratings"`
				ReviewsCount int             `json:"reviews_count"`
				RatingCount  int             `json:"rating_count"`
			} `json:"users"`
			LastMessage *struct {
				ID        string `json:"id"`
				AuthorID  int64  `json:"author_id"`
				Direction string `json:"direction"`
				Type      string `json:"type"`
				Created   int64  `json:"created"`
				Content   struct {
					Text  string `json:"text"`
					Image struct {
						Sizes map[string]string `json:"sizes"`
					} `json:"image"`
				} `json:"content"`
			} `json:"last_message"`
		} `json:"chats"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, fmt.Errorf("avito decode chats: %w", err)
	}

	chats := make([]model.AvitoChat, 0, len(raw.Chats))
	for _, ch := range raw.Chats {
		item := model.AvitoChat{ID: ch.ID}
		for _, u := range ch.Users {
			if u.ID != c.userID {
				item.GuestID = u.ID
				item.GuestName = u.Name
				item.GuestReviewCount = u.ReviewsCount
				if item.GuestReviewCount == 0 {
					item.GuestReviewCount = u.RatingCount
				}
				if len(u.Rating) > 0 && string(u.Rating) != "null" {
					item.GuestRating = strings.Trim(string(u.Rating), `"`)
					item.GuestRatingsKnown = true
				} else if len(u.Ratings) > 0 && string(u.Ratings) != "null" {
					item.GuestRating = strings.Trim(string(u.Ratings), `"`)
					item.GuestRatingsKnown = true
				}
				if item.GuestReviewCount > 0 {
					item.GuestRatingsKnown = true
				}
				break
			}
		}
		if ch.LastMessage != nil {
			imgURL := ""
			for _, v := range ch.LastMessage.Content.Image.Sizes {
				imgURL = v
				break
			}
			item.LastMessage = &model.AvitoMessage{
				ID:        ch.LastMessage.ID,
				ChatID:    ch.ID,
				AuthorID:  ch.LastMessage.AuthorID,
				Direction: ch.LastMessage.Direction,
				Type:      ch.LastMessage.Type,
				Text:      ch.LastMessage.Content.Text,
				ImageURL:  imgURL,
				CreatedAt: time.Unix(ch.LastMessage.Created, 0),
			}
		}
		messages, err := c.GetMessages(ctx, item.ID, 100)
		if err != nil {
			return nil, fmt.Errorf("avito list messages for chat %s: %w", item.ID, err)
		}
		item.Messages = messages
		chats = append(chats, item)
	}
	return chats, nil
}

// GetMessages returns up to limit chat messages in chronological order.
func (c *Client) GetMessages(ctx context.Context, chatID string, limit int) ([]model.AvitoMessage, error) {
	token, err := c.getToken(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	endpoint := fmt.Sprintf("%s/messenger/v3/accounts/%d/chats/%s/messages/?limit=%d&offset=0", c.baseURL, c.userID, url.PathEscape(chatID), limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("avito build messages request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("avito list messages: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("avito list messages status %d: %s", resp.StatusCode, string(body))
	}
	var raw struct {
		Messages []struct {
			ID        string `json:"id"`
			AuthorID  int64  `json:"author_id"`
			Direction string `json:"direction"`
			Type      string `json:"type"`
			Created   int64  `json:"created"`
			Content   struct {
				Text  string `json:"text"`
				Image struct {
					Sizes map[string]string `json:"sizes"`
				} `json:"image"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, fmt.Errorf("avito decode messages: %w", err)
	}
	messages := make([]model.AvitoMessage, 0, len(raw.Messages))
	for _, m := range raw.Messages {
		direction := m.Direction
		if direction == "" {
			if m.AuthorID == c.userID {
				direction = "out"
			} else {
				direction = "in"
			}
		}
		imgURL := ""
		for _, imageURL := range m.Content.Image.Sizes {
			imgURL = imageURL
			break
		}
		messages = append(messages, model.AvitoMessage{
			ID: m.ID, ChatID: chatID, AuthorID: m.AuthorID, Direction: direction,
			Type: m.Type, Text: m.Content.Text, ImageURL: imgURL, CreatedAt: time.Unix(m.Created, 0),
		})
	}
	sort.SliceStable(messages, func(i, j int) bool { return messages[i].CreatedAt.Before(messages[j].CreatedAt) })
	return messages, nil
}

// SendMessage отправляет текстовое сообщение гостю в указанный чат Авито.
func (c *Client) SendMessage(ctx context.Context, chatID, text string) error {
	token, err := c.getToken(ctx)
	if err != nil {
		return err
	}

	bodyBytes, err := json.Marshal(map[string]any{
		"type": "text",
		"message": map[string]string{
			"text": text,
		},
	})
	if err != nil {
		return fmt.Errorf("avito marshal message: %w", err)
	}

	endpoint := fmt.Sprintf("%s/messenger/v1/accounts/%d/chats/%s/messages", c.baseURL, c.userID, chatID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return fmt.Errorf("avito build send request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("avito send message: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("avito send message status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}
