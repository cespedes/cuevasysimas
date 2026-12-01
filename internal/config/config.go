// Package config reads the configuration of the server from the environment.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr    string
	DatabaseURL string

	// PublicSiteURL is the address of the public site (https://cuevasysimas.es): the host it answers to, and the
	// base of the addresses in its pages and its sitemap. Empty: the site is off. PublicSiteLegal* are who
	// answers for it (name, address and email), which its legal notice and its privacy policy say; until all
	// three are given the pages say they are pending and ask search engines to stay out.
	PublicSiteURL          string
	PublicSiteLegalName    string
	PublicSiteLegalAddress string
	PublicSiteLegalEmail   string

	// PublicRateLimit/PublicRateWindow throttle the public routes and pages, which answer people who are not
	// signed in, per calling address: how many requests in how long. Not positive: no limit.
	PublicRateLimit  int
	PublicRateWindow time.Duration

	// PlaceFilesRoot is the directory that the photos and documents of the places are written to.
	PlaceFilesRoot string
	// NominatimURL is the instance that proposes the zone of a coordinate ("off" turns it off).
	NominatimURL string

	// The accounts of the people of the site exist when the registration bot is configured (and the site has an
	// address): RegistrationBotToken is the token of the bot that proves phones and RegistrationBotUsername its
	// name, without the @. It is a bot of its own, not the one of TelegramBotToken. RegistrationOpen says
	// whether new people may register now: signing in is for whoever has an account.
	RegistrationBotToken    string
	RegistrationBotUsername string
	RegistrationOpen        bool
	// TelegramAPIURL is the Bot API server, https://api.telegram.org if empty: another one is for a Bot API
	// server of your own, or for trying the registration against a fake.
	TelegramAPIURL string
	// PhoneDefaultCountry is the calling code (digits) of a phone that is typed with no prefix: "34", Spain.
	PhoneDefaultCountry string

	// The SMTP server the emails (the links to confirm an address and to sign in) go through. Without a host
	// they are written to the log instead.
	SMTPHost, SMTPPort, SMTPUsername, SMTPPassword, SMTPFrom string

	// TelegramBotToken and TelegramLogChatID are the project's own bot and channel, which hear of what changes
	// in the catalogue and of errors. Both empty: nothing is sent.
	TelegramBotToken  string
	TelegramLogChatID string
}

// AccountsOn says whether the site has accounts: it has an address and the registration bot is configured.
func (c Config) AccountsOn() bool {
	return c.PublicSiteURL != "" && c.RegistrationBotToken != "" && c.RegistrationBotUsername != ""
}

// parseBool reads a yes/no setting; unset is false.
func parseBool(key string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "", "0", "false", "no", "off":
		return false, nil
	case "1", "true", "yes", "on":
		return true, nil
	}
	return false, fmt.Errorf("%s must be true or false", key)
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:                getEnv("HTTP_ADDR", ":64711"),
		DatabaseURL:             os.Getenv("DATABASE_URL"),
		PublicSiteURL:           os.Getenv("PUBLIC_SITE_URL"),
		PublicSiteLegalName:     os.Getenv("PUBLIC_SITE_LEGAL_NAME"),
		PublicSiteLegalAddress:  os.Getenv("PUBLIC_SITE_LEGAL_ADDRESS"),
		PublicSiteLegalEmail:    os.Getenv("PUBLIC_SITE_LEGAL_EMAIL"),
		PublicRateLimit:         120,
		PublicRateWindow:        time.Minute,
		PlaceFilesRoot:          getEnv("PLACE_FILES_ROOT", "/data/place-files"),
		NominatimURL:            getEnv("NOMINATIM_URL", "https://nominatim.openstreetmap.org/reverse"),
		RegistrationBotToken:    os.Getenv("REGISTRATION_BOT_TOKEN"),
		RegistrationBotUsername: strings.TrimPrefix(strings.TrimSpace(os.Getenv("REGISTRATION_BOT_USERNAME")), "@"),
		TelegramAPIURL:          os.Getenv("TELEGRAM_API_URL"),
		PhoneDefaultCountry:     getEnv("PHONE_DEFAULT_COUNTRY", "34"),
		SMTPHost:                os.Getenv("SMTP_HOST"),
		SMTPPort:                os.Getenv("SMTP_PORT"),
		SMTPUsername:            os.Getenv("SMTP_USERNAME"),
		SMTPPassword:            os.Getenv("SMTP_PASSWORD"),
		SMTPFrom:                os.Getenv("SMTP_FROM"),
		TelegramBotToken:        os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramLogChatID:       os.Getenv("TELEGRAM_LOG_CHAT_ID"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	open, err := parseBool("REGISTRATION_OPEN")
	if err != nil {
		return Config{}, err
	}
	cfg.RegistrationOpen = open
	if (cfg.RegistrationBotToken == "") != (cfg.RegistrationBotUsername == "") {
		return Config{}, errors.New("REGISTRATION_BOT_TOKEN and REGISTRATION_BOT_USERNAME go together")
	}
	if cfg.RegistrationOpen && !cfg.AccountsOn() {
		return Config{}, errors.New("REGISTRATION_OPEN needs the registration bot (REGISTRATION_BOT_TOKEN and REGISTRATION_BOT_USERNAME) and PUBLIC_SITE_URL")
	}
	if cfg.PhoneDefaultCountry != "" {
		if len(cfg.PhoneDefaultCountry) > 3 || strings.Trim(cfg.PhoneDefaultCountry, "0123456789") != "" {
			return Config{}, errors.New("PHONE_DEFAULT_COUNTRY is a calling code: one to three digits, such as 34")
		}
	}
	if cfg.SMTPHost != "" && cfg.SMTPFrom == "" {
		return Config{}, errors.New("SMTP_FROM is required when SMTP_HOST is set")
	}
	cfg.PlaceFilesRoot = filepath.Clean(cfg.PlaceFilesRoot)
	return cfg, nil
}
