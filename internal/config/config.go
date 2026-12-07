package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"avito-ai-host/internal/filesystem"

	"gopkg.in/yaml.v3"
)

type LogConfig struct {
	Folder  string `yaml:"folder"`
	Level   string `yaml:"level"`
	Console bool   `yaml:"console"`
	File    bool   `yaml:"file"`
}

type AvitoConfig struct {
	BaseURL      string `yaml:"base_url"`
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
	UserID       int64  `yaml:"user_id"`
	PollInterval string `yaml:"poll_interval"`
	DryRun       bool   `yaml:"dry_run"`
}

func (c AvitoConfig) PollDuration() time.Duration {
	d, err := time.ParseDuration(c.PollInterval)
	if err != nil || d <= 0 {
		return 15 * time.Second
	}
	return d
}

type TuyaConfig struct {
	BaseURL      string `yaml:"base_url"`
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
	DeviceID     string `yaml:"device_id"`
	PasswordMode string `yaml:"password_mode"` // legacy config field; issuance is always online
	AutoIssue    bool   `yaml:"auto_issue"`    // false: только по кнопке владельца
	UseProxy     bool   `yaml:"use_proxy"`
}

type GeminiConfig struct {
	APIKey string `yaml:"api_key"`
	Model  string `yaml:"model"`
}

type StorageConfig struct {
	StateFile string `yaml:"state_file"`
	DedupTTL  string `yaml:"dedup_ttl"`
}

func (c StorageConfig) DedupDuration() time.Duration {
	d, err := time.ParseDuration(c.DedupTTL)
	if err != nil || d <= 0 {
		return 7 * 24 * time.Hour
	}
	return d
}

type ApartmentConfig struct {
	Title          string `yaml:"title"`
	Address        string `yaml:"address"`
	IntercomCode   string `yaml:"intercom_code"`
	PaymentDetails string `yaml:"payment_details"`
	DepositRub     int    `yaml:"deposit_rub"`
	MinAge         int    `yaml:"min_age"`
	MaxAdults      int    `yaml:"max_adults"`
	MaxChildren    int    `yaml:"max_children"`
	CheckIn        string `yaml:"check_in"`
	CheckOut       string `yaml:"check_out"`
	SameDayCutoff  string `yaml:"same_day_cutoff"`
	PetsAllowed    bool   `yaml:"pets_allowed"`
	SmokingPolicy  string `yaml:"smoking_policy"`
	PartiesAllowed bool   `yaml:"parties_allowed"`
	ReportingDocs  bool   `yaml:"reporting_docs"`
}

type TemplatesConfig struct {
	BeforeAccept         string `yaml:"before_accept"`
	AfterAccept          string `yaml:"after_accept"`
	AfterAvitoPayment    string `yaml:"after_avito_payment"`
	CheckinWithPIN       string `yaml:"checkin_with_pin"`
	DepositRefundRequest string `yaml:"deposit_refund_request"`
	ReviewRequest        string `yaml:"review_request"`
}

type AppConfig struct {
	AppName     string          `yaml:"app_name"`
	BotKey      string          `yaml:"bot_key"`
	BotProxy    string          `yaml:"bot_proxy"`
	OwnerChatID int64           `yaml:"owner_chat_id"`
	LogConfig   LogConfig       `yaml:"log_config"`
	Avito       AvitoConfig     `yaml:"avito"`
	Gemini      GeminiConfig    `yaml:"gemini"`
	Tuya        TuyaConfig      `yaml:"tuya"`
	Storage     StorageConfig   `yaml:"storage"`
	Apartment   ApartmentConfig `yaml:"apartment"`
	Templates   TemplatesConfig `yaml:"templates"`
}

func resolveConfigPath(fileName string) string {
	if fileName == "" {
		fileName = "config.yaml"
	}
	if filepath.IsAbs(fileName) {
		return fileName
	}
	return filepath.Join(filesystem.BaseDir(fileName), fileName)
}

func defaultConfig() *AppConfig {
	return &AppConfig{
		AppName:  "AvitoAIHost",
		BotKey:   "${TELEGRAM_BOT_TOKEN}",
		BotProxy: "socks5://vpn:1080",
		LogConfig: LogConfig{
			Folder:  "logs",
			Level:   "info",
			Console: true,
			File:    true,
		},
		Avito: AvitoConfig{
			BaseURL:      "https://api.avito.ru",
			ClientID:     "${AVITO_CLIENT_ID}",
			ClientSecret: "${AVITO_CLIENT_SECRET}",
			PollInterval: "15s",
			DryRun:       true,
		},
		Gemini: GeminiConfig{
			APIKey: "${GEMINI_API_KEY}",
			Model:  "gemini-2.5-flash",
		},
		Tuya: TuyaConfig{
			BaseURL:      "https://openapi.tuyaeu.com",
			ClientID:     "${TUYA_CLIENT_ID}",
			ClientSecret: "${TUYA_CLIENT_SECRET}",
			DeviceID:     "${TUYA_DEVICE_ID}",
			PasswordMode: "online",
			AutoIssue:    false,
			UseProxy:     false,
		},
		Storage: StorageConfig{
			StateFile: "data/state.json",
			DedupTTL:  "168h",
		},
		Apartment: ApartmentConfig{
			Title:          "1-к. квартира, 36 м², 1 кровать",
			Address:        "[Укажите точный адрес]",
			IntercomCode:   "[Укажите код домофона]",
			PaymentDetails: "[Укажите реквизиты для оплаты]",
			DepositRub:     1000,
			MinAge:         23,
			MaxAdults:      2,
			MaxChildren:    1,
			CheckIn:        "14:00",
			CheckOut:       "12:00",
			SameDayCutoff:  "20:00",
			PetsAllowed:    true,
			SmokingPolicy:  "В квартире строго запрещено, можно только на балконе",
			PartiesAllowed: false,
			ReportingDocs:  false,
		},
		Templates: TemplatesConfig{
			BeforeAccept:         "Здравствуйте! Спасибо за интерес к нашей квартире. Заезд с 14:00, выезд до 12:00, заселение бесконтактное. Для согласования, пожалуйста, напишите ФИО, возраст и время заезда.",
			AfterAccept:          "Заявку принял. Пожалуйста, оплатите бронирование на Авито, после этого сможем продолжить общение.",
			AfterAvitoPayment:    "Спасибо за оплату на Авито! Пожалуйста, пришлите фото разворота паспорта (можно закрыть часть данных) и переведите остаток оплаты + залог {{.DepositRub}} ₽ по реквизитам:\n{{.PaymentDetails}}\nПосле перевода пришлите чек.",
			CheckinWithPIN:       "Всё готово к заселению!\nАдрес: {{.Address}}\nКод домофона: {{.IntercomCode}}\nВаш PIN-код: {{.PIN}}\nКод действует с {{.CheckIn}} дня заезда до {{.CheckOut}} дня выезда. При выезде оставьте ключи внутри квартиры и захлопните дверь.",
			DepositRefundRequest: "Добрый день. Напишите, куда вернуть залог: номер телефона и банк.",
			ReviewRequest:        "Спасибо Вам, хорошего дня. Если не сложно, напишите честный отзыв.",
		},
	}
}

func Load(fileName string) (*AppConfig, error) {
	configFile := resolveConfigPath(fileName)

	data, err := os.ReadFile(configFile)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("read config %s: %w", configFile, err)
		}
		defCfg := defaultConfig()
		if saveErr := Save(configFile, defCfg); saveErr != nil {
			return nil, fmt.Errorf("create default config %s: %w", configFile, saveErr)
		}
		resolveEnvReferences(defCfg)
		applyEnvOverrides(defCfg)
		return defCfg, nil
	}

	cfg := defaultConfig()
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse yaml %s: %w", configFile, err)
	}
	if addErr := addMissingEnvReferences(configFile, cfg); addErr != nil {
		return nil, fmt.Errorf("add environment references to config %s: %w", configFile, addErr)
	}

	resolveEnvReferences(cfg)
	applyEnvOverrides(cfg)
	return cfg, nil
}

// addMissingEnvReferences migrates older generated configs that stored credentials as empty strings.
func addMissingEnvReferences(configFile string, cfg *AppConfig) error {
	changed := false
	if cfg.BotKey == "" {
		cfg.BotKey = "${TELEGRAM_BOT_TOKEN}"
		changed = true
	}
	if cfg.Avito.ClientID == "" {
		cfg.Avito.ClientID = "${AVITO_CLIENT_ID}"
		changed = true
	}
	if cfg.Avito.ClientSecret == "" {
		cfg.Avito.ClientSecret = "${AVITO_CLIENT_SECRET}"
		changed = true
	}
	if cfg.Gemini.APIKey == "" {
		cfg.Gemini.APIKey = "${GEMINI_API_KEY}"
		changed = true
	}
	if cfg.Tuya.ClientID == "" {
		cfg.Tuya.ClientID = "${TUYA_CLIENT_ID}"
		changed = true
	}
	if cfg.Tuya.ClientSecret == "" {
		cfg.Tuya.ClientSecret = "${TUYA_CLIENT_SECRET}"
		changed = true
	}
	if cfg.Tuya.DeviceID == "" {
		cfg.Tuya.DeviceID = "${TUYA_DEVICE_ID}"
		changed = true
	}
	if changed {
		return Save(configFile, cfg)
	}
	return nil
}

// resolveEnvReferences expands environment placeholders in credential fields only.
func resolveEnvReferences(cfg *AppConfig) {
	cfg.BotKey = os.ExpandEnv(cfg.BotKey)
	cfg.Avito.ClientID = os.ExpandEnv(cfg.Avito.ClientID)
	cfg.Avito.ClientSecret = os.ExpandEnv(cfg.Avito.ClientSecret)
	cfg.Gemini.APIKey = os.ExpandEnv(cfg.Gemini.APIKey)
	cfg.Tuya.ClientID = os.ExpandEnv(cfg.Tuya.ClientID)
	cfg.Tuya.ClientSecret = os.ExpandEnv(cfg.Tuya.ClientSecret)
	cfg.Tuya.DeviceID = os.ExpandEnv(cfg.Tuya.DeviceID)
}

func Save(filePath string, cfg *AppConfig) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	return os.WriteFile(filePath, data, 0o600)
}

func applyEnvOverrides(cfg *AppConfig) {
	if v := os.Getenv("TELEGRAM_BOT_TOKEN"); v != "" {
		cfg.BotKey = v
	}
	if v := os.Getenv("BOT_PROXY"); v != "" {
		cfg.BotProxy = v
	} else if v := os.Getenv("TELEGRAM_PROXY"); v != "" {
		cfg.BotProxy = v
	}
	if v := os.Getenv("TELEGRAM_OWNER_CHAT_ID"); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			cfg.OwnerChatID = id
		}
	}
	if v := os.Getenv("AVITO_CLIENT_ID"); v != "" {
		cfg.Avito.ClientID = v
	}
	if v := os.Getenv("AVITO_CLIENT_SECRET"); v != "" {
		cfg.Avito.ClientSecret = v
	}
	if v := os.Getenv("AVITO_USER_ID"); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			cfg.Avito.UserID = id
		}
	}
	if v := os.Getenv("GEMINI_API_KEY"); v != "" {
		cfg.Gemini.APIKey = v
	}
	if v := os.Getenv("TUYA_CLIENT_ID"); v != "" {
		cfg.Tuya.ClientID = v
	}
	if v := os.Getenv("TUYA_CLIENT_SECRET"); v != "" {
		cfg.Tuya.ClientSecret = v
	}
	if v := os.Getenv("TUYA_DEVICE_ID"); v != "" {
		cfg.Tuya.DeviceID = v
	}
}
