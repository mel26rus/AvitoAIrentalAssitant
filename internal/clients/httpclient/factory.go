package httpclient

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

// NewDirectClient создаёт HTTP-клиент, который гарантированно идёт напрямую (Proxy: nil).
// Используется для Avito API, чтобы трафик шёл с белого российского IP.
func NewDirectClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}
}

// NewProxyClient создаёт HTTP-клиент, маршрутизирующий трафик через SOCKS5/HTTP прокси (AmneziaVPN).
// Используется для Telegram Bot API и Gemini API.
func NewProxyClient(rawProxyURL string, timeout time.Duration) (*http.Client, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if rawProxyURL == "" {
		return NewDirectClient(timeout), nil
	}
	proxyURL, err := url.Parse(rawProxyURL)
	if err != nil {
		return nil, fmt.Errorf("parse proxy url %q: %w", rawProxyURL, err)
	}
	transport := &http.Transport{
		Proxy:               http.ProxyURL(proxyURL),
		TLSHandshakeTimeout: 15 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}, nil
}
