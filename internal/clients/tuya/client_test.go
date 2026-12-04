package tuya

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAESECBRoundTrip(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	ticketKeyPlain := []byte("1234567890abcdef")

	encTicket, err := encryptAESECBHex(ticketKeyPlain, secret)
	if err != nil {
		t.Fatalf("encrypt ticket failed: %v", err)
	}
	decTicket, err := decryptAESECBHex(encTicket, secret)
	if err != nil {
		t.Fatalf("decrypt ticket failed: %v", err)
	}
	if string(decTicket) != string(ticketKeyPlain) {
		t.Fatalf("got %q, want %q", decTicket, ticketKeyPlain)
	}
}

func TestOnlineAndOfflineTempPassword(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	encTicketKey, err := encryptAESECBHex([]byte("1234567890abcdef"), []byte(secret))
	if err != nil {
		t.Fatalf("prep ticket: %v", err)
	}

	httpClient := &http.Client{
		Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			switch {
			case r.URL.Path == "/v1.0/token":
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":{"access_token":"tuya-tok","expire_time":7200}}`))}, nil
			case strings.HasSuffix(r.URL.Path, "/password-ticket"):
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":{"ticket_id":"tkt-1","ticket_key":"` + encTicketKey + `"}}`))}, nil
			case strings.HasSuffix(r.URL.Path, "/temp-password"):
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":{"id":98765}}`))}, nil
			case strings.HasSuffix(r.URL.Path, "/offline-temp-password"):
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":{"id":555,"offline_temp_password":"7654321"}}`))}, nil
			case strings.Contains(r.URL.Path, "/temp-passwords/98765") && r.Method == http.MethodDelete:
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":true}`))}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
		}),
	}

	now := time.Now()
	online := NewClient("https://openapi.tuyaeu.com", "cid", secret, "dev-1", "online", httpClient)
	res, err := online.CreateTempPassword(context.Background(), "Маргарита", now, now.Add(24*time.Hour))
	if err != nil || res.PasswordID != 98765 || len(res.PIN) != 7 || res.Mode != "online" {
		t.Fatalf("online failed: %+v, err=%v", res, err)
	}
	if err := online.DeleteTempPassword(context.Background(), res.PasswordID); err != nil {
		t.Fatalf("delete failed: %v", err)
	}

	offline := NewClient("https://openapi.tuyaeu.com", "cid", secret, "dev-1", "offline", httpClient)
	offRes, err := offline.CreateTempPassword(context.Background(), "Сантехник", now, now.Add(3*time.Hour))
	if err != nil || offRes.PIN != "7654321" || offRes.Mode != "offline" {
		t.Fatalf("offline failed: %+v, err=%v", offRes, err)
	}
}
