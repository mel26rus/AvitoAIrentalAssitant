package tuya

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const emptyBodySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// Client работает с Tuya Cloud Smart Lock OpenAPI (онлайн и оффлайн временные PIN-коды + отзыв).
type Client struct {
	baseURL      string
	clientID     string
	clientSecret string
	deviceID     string
	passwordMode string // "online" | "offline"
	httpClient   *http.Client

	mu          sync.Mutex
	accessToken string
	tokenExpiry time.Time
}

type TempPasswordResult struct {
	PasswordID int64
	PIN        string // Цифры без '#', для ввода на замке добавляется '#'
	Mode       string // "online" | "offline"
}

func NewClient(baseURL, clientID, clientSecret, deviceID, passwordMode string, httpClient *http.Client) *Client {
	if baseURL == "" {
		baseURL = "https://openapi.tuyaeu.com"
	}
	if passwordMode != "offline" {
		passwordMode = "online"
	}
	return &Client{
		baseURL:      strings.TrimRight(baseURL, "/"),
		clientID:     clientID,
		clientSecret: clientSecret,
		deviceID:     deviceID,
		passwordMode: passwordMode,
		httpClient:   httpClient,
	}
}

func (c *Client) Enabled() bool {
	return c.clientID != "" && c.clientSecret != "" && c.deviceID != ""
}

func (c *Client) Mode() string {
	return c.passwordMode
}

// GenerateRandomPIN генерирует криптостойкий 7-значный числовой PIN-код.
func GenerateRandomPIN() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(9000000))
	if err != nil {
		return "", fmt.Errorf("generate random pin: %w", err)
	}
	return fmt.Sprintf("%07d", 1000000+n.Int64()), nil
}

// CreateTempPassword создаёт временный PIN-код в режиме online или offline согласно конфигу.
func (c *Client) CreateTempPassword(ctx context.Context, label string, effectiveTime, invalidTime time.Time) (TempPasswordResult, error) {
	if c.passwordMode == "offline" {
		return c.createOfflineTempPassword(ctx, label, effectiveTime, invalidTime)
	}
	return c.createOnlineTempPassword(ctx, label, effectiveTime, invalidTime)
}

func (c *Client) createOnlineTempPassword(ctx context.Context, label string, effectiveTime, invalidTime time.Time) (TempPasswordResult, error) {
	pin, err := GenerateRandomPIN()
	if err != nil {
		return TempPasswordResult{}, err
	}

	ticketID, ticketKeyHex, err := c.getPasswordTicket(ctx)
	if err != nil {
		return TempPasswordResult{}, err
	}

	decryptedKey, err := decryptAESECBHex(ticketKeyHex, []byte(c.clientSecret))
	if err != nil {
		return TempPasswordResult{}, fmt.Errorf("decrypt tuya ticket_key: %w", err)
	}

	encryptedPINHex, err := encryptAESECBHex([]byte(pin), decryptedKey)
	if err != nil {
		return TempPasswordResult{}, fmt.Errorf("encrypt pin for tuya: %w", err)
	}

	name := strings.TrimSpace(label)
	if name == "" {
		name = "Guest"
	}

	payload := map[string]any{
		"password":       encryptedPINHex,
		"password_type":  "ticket",
		"ticket_id":      ticketID,
		"effective_time": effectiveTime.Unix(),
		"invalid_time":   invalidTime.Unix(),
		"name":           name,
	}

	path := fmt.Sprintf("/v1.0/devices/%s/door-lock/temp-password", c.deviceID)
	var resp struct {
		Success bool   `json:"success"`
		Msg     string `json:"msg"`
		Result  struct {
			ID int64 `json:"id"`
		} `json:"result"`
	}
	if err := c.doSignedJSON(ctx, http.MethodPost, path, payload, &resp); err != nil {
		return TempPasswordResult{}, err
	}
	if !resp.Success {
		return TempPasswordResult{}, fmt.Errorf("tuya create online temp password failed: %s", resp.Msg)
	}

	return TempPasswordResult{
		PasswordID: resp.Result.ID,
		PIN:        pin,
		Mode:       "online",
	}, nil
}

func (c *Client) createOfflineTempPassword(ctx context.Context, label string, effectiveTime, invalidTime time.Time) (TempPasswordResult, error) {
	name := strings.TrimSpace(label)
	if name == "" {
		name = "Guest"
	}
	payload := map[string]any{
		"name":           name,
		"effective_time": effectiveTime.Unix(),
		"invalid_time":   invalidTime.Unix(),
		"type":           "0", // 0 = многоразовый на период действия
	}

	path := fmt.Sprintf("/v1.0/devices/%s/door-lock/offline-temp-password", c.deviceID)
	var resp struct {
		Success bool   `json:"success"`
		Msg     string `json:"msg"`
		Result  struct {
			OfflineTempPassword string `json:"offline_temp_password"`
			ID                  int64  `json:"id"`
		} `json:"result"`
	}
	if err := c.doSignedJSON(ctx, http.MethodPost, path, payload, &resp); err != nil {
		return TempPasswordResult{}, err
	}
	if !resp.Success || resp.Result.OfflineTempPassword == "" {
		return TempPasswordResult{}, fmt.Errorf("tuya create offline temp password failed: %s", resp.Msg)
	}

	return TempPasswordResult{
		PasswordID: resp.Result.ID,
		PIN:        resp.Result.OfflineTempPassword,
		Mode:       "offline",
	}, nil
}

// DeleteTempPassword принудительно удаляет онлайн-пароль с замка (при отмене брони).
func (c *Client) DeleteTempPassword(ctx context.Context, passwordID int64) error {
	path := fmt.Sprintf("/v1.0/devices/%s/door-lock/temp-passwords/%d", c.deviceID, passwordID)
	var resp struct {
		Success bool   `json:"success"`
		Msg     string `json:"msg"`
		Result  bool   `json:"result"`
	}
	if err := c.doSignedJSON(ctx, http.MethodDelete, path, nil, &resp); err != nil {
		return err
	}
	if !resp.Success {
		return fmt.Errorf("tuya delete temp password failed: %s", resp.Msg)
	}
	return nil
}

func (c *Client) getPasswordTicket(ctx context.Context) (string, string, error) {
	path := fmt.Sprintf("/v1.0/devices/%s/door-lock/password-ticket", c.deviceID)
	var resp struct {
		Success bool   `json:"success"`
		Msg     string `json:"msg"`
		Result  struct {
			TicketID  string `json:"ticket_id"`
			TicketKey string `json:"ticket_key"`
		} `json:"result"`
	}
	if err := c.doSignedJSON(ctx, http.MethodPost, path, map[string]any{}, &resp); err != nil {
		return "", "", err
	}
	if !resp.Success || resp.Result.TicketID == "" || resp.Result.TicketKey == "" {
		return "", "", fmt.Errorf("tuya password-ticket failed: %s", resp.Msg)
	}
	return resp.Result.TicketID, resp.Result.TicketKey, nil
}

func (c *Client) getToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.accessToken != "" && time.Now().Before(c.tokenExpiry.Add(-time.Minute)) {
		return c.accessToken, nil
	}

	path := "/v1.0/token?grant_type=1"
	t := strconv.FormatInt(time.Now().UnixMilli(), 10)
	sign := c.signRequest(http.MethodGet, path, nil, t, "")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return "", fmt.Errorf("tuya build token request: %w", err)
	}
	req.Header.Set("client_id", c.clientID)
	req.Header.Set("sign", sign)
	req.Header.Set("t", t)
	req.Header.Set("sign_method", "HMAC-SHA256")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("tuya token request: %w", err)
	}
	defer resp.Body.Close()

	var out struct {
		Success bool   `json:"success"`
		Msg     string `json:"msg"`
		Result  struct {
			AccessToken string `json:"access_token"`
			ExpireTime  int    `json:"expire_time"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("tuya decode token: %w", err)
	}
	if !out.Success || out.Result.AccessToken == "" {
		return "", fmt.Errorf("tuya token error: %s", out.Msg)
	}

	c.accessToken = out.Result.AccessToken
	c.tokenExpiry = time.Now().Add(time.Duration(out.Result.ExpireTime) * time.Second)
	return c.accessToken, nil
}

func (c *Client) doSignedJSON(ctx context.Context, method, path string, body any, dst any) error {
	token, err := c.getToken(ctx)
	if err != nil {
		return err
	}

	var bodyBytes []byte
	if body != nil {
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("tuya marshal body: %w", err)
		}
	}

	t := strconv.FormatInt(time.Now().UnixMilli(), 10)
	sign := c.signRequest(method, path, bodyBytes, t, token)

	var reader io.Reader
	if len(bodyBytes) > 0 {
		reader = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("tuya build request %s: %w", path, err)
	}
	req.Header.Set("client_id", c.clientID)
	req.Header.Set("access_token", token)
	req.Header.Set("sign", sign)
	req.Header.Set("t", t)
	req.Header.Set("sign_method", "HMAC-SHA256")
	if len(bodyBytes) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("tuya request %s: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("tuya status %d on %s: %s", resp.StatusCode, path, string(raw))
	}
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		return fmt.Errorf("tuya decode %s: %w", path, err)
	}
	return nil
}

func (c *Client) signRequest(method, path string, body []byte, ts, accessToken string) string {
	contentHash := emptyBodySHA256
	if len(body) > 0 {
		sum := sha256.Sum256(body)
		contentHash = hex.EncodeToString(sum[:])
	}
	stringToSign := method + "\n" + contentHash + "\n" + "" + "\n" + path
	signPayload := c.clientID + accessToken + ts + stringToSign

	mac := hmac.New(sha256.New, []byte(c.clientSecret))
	_, _ = mac.Write([]byte(signPayload))
	return strings.ToUpper(hex.EncodeToString(mac.Sum(nil)))
}

func encryptAESECBHex(plain, key []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	bs := block.BlockSize()
	pad := bs - (len(plain) % bs)
	padded := append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)

	out := make([]byte, len(padded))
	for i := 0; i < len(padded); i += bs {
		block.Encrypt(out[i:i+bs], padded[i:i+bs])
	}
	return hex.EncodeToString(out), nil
}

func decryptAESECBHex(cipherHex string, key []byte) ([]byte, error) {
	cipherBytes, err := hex.DecodeString(strings.TrimSpace(cipherHex))
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	if len(cipherBytes) == 0 || len(cipherBytes)%bs != 0 {
		return nil, errors.New("invalid ciphertext block length")
	}

	plain := make([]byte, len(cipherBytes))
	for i := 0; i < len(cipherBytes); i += bs {
		block.Decrypt(plain[i:i+bs], cipherBytes[i:i+bs])
	}
	pad := int(plain[len(plain)-1])
	if pad == 0 || pad > bs || pad > len(plain) {
		return nil, errors.New("invalid pkcs7 padding")
	}
	return plain[:len(plain)-pad], nil
}
