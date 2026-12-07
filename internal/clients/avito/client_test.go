package avito

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGetChatsAndSendMessage(t *testing.T) {
	var sentBody string
	httpClient := &http.Client{
		Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			switch {
			case r.URL.Path == "/token":
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"access_token":"tok-123","expires_in":3600}`)),
				}, nil
			case strings.HasSuffix(r.URL.Path, "/chats"):
				payload := `{"chats":[{"id":"chat-1","users":[{"id":1,"name":"Хозяин"},{"id":2,"name":"Артём"}],"last_message":{"id":"m-1","author_id":2,"direction":"in","type":"text","created":1796000000,"content":{"text":"Здравствуйте!"}}}]}`
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(payload)),
				}, nil
			case strings.HasSuffix(r.URL.Path, "/messages/"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"messages":[{"id":"m-1","author_id":2,"direction":"in","type":"text","created":1796000000,"content":{"text":"Здравствуйте!"}}]}`)),
				}, nil
			case strings.HasSuffix(r.URL.Path, "/messages"):
				b, _ := io.ReadAll(r.Body)
				sentBody = string(b)
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"id":"m-2"}`)),
				}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
		}),
	}

	client := NewClient("https://api.avito.ru", "cid", "csec", 1, httpClient)
	chats, err := client.GetChats(context.Background(), 10)
	if err != nil {
		t.Fatalf("GetChats error: %v", err)
	}
	if len(chats) != 1 || chats[0].GuestName != "Артём" || chats[0].LastMessage.Text != "Здравствуйте!" {
		t.Fatalf("unexpected chats: %+v", chats)
	}

	if err := client.SendMessage(context.Background(), "chat-1", "Добрый день!"); err != nil {
		t.Fatalf("SendMessage error: %v", err)
	}
	if !strings.Contains(sentBody, "Добрый день!") {
		t.Fatalf("unexpected sent body: %s", sentBody)
	}
}
