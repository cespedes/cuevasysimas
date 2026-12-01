package config

import (
	"strings"
	"testing"
)

// env sets what a configuration reads, and nothing else.
func env(t *testing.T, kv map[string]string) {
	t.Helper()
	for _, k := range []string{
		"PUBLIC_SITE_URL", "REGISTRATION_BOT_TOKEN", "REGISTRATION_BOT_USERNAME", "REGISTRATION_OPEN",
		"PHONE_DEFAULT_COUNTRY", "SMTP_HOST", "SMTP_FROM",
	} {
		t.Setenv(k, "")
	}
	t.Setenv("DATABASE_URL", "postgres://x")
	for k, v := range kv {
		t.Setenv(k, v)
	}
}

func TestAccountsNeedTheBotAndTheSite(t *testing.T) {
	env(t, map[string]string{})
	cfg, err := Load()
	if err != nil || cfg.AccountsOn() || cfg.RegistrationOpen || cfg.PhoneDefaultCountry != "34" {
		t.Fatalf("by default there are no accounts: %+v %v", cfg, err)
	}
	env(t, map[string]string{"PUBLIC_SITE_URL": "https://x.test", "REGISTRATION_BOT_TOKEN": "1:a", "REGISTRATION_BOT_USERNAME": "@my_bot"})
	cfg, err = Load()
	if err != nil || !cfg.AccountsOn() || cfg.RegistrationOpen || cfg.RegistrationBotUsername != "my_bot" {
		t.Fatalf("the bot and the site make accounts, closed until it is opened: %+v %v", cfg, err)
	}
	env(t, map[string]string{"PUBLIC_SITE_URL": "https://x.test", "REGISTRATION_BOT_TOKEN": "1:a", "REGISTRATION_BOT_USERNAME": "my_bot", "REGISTRATION_OPEN": "true"})
	if cfg, err = Load(); err != nil || !cfg.RegistrationOpen {
		t.Fatalf("open: %+v %v", cfg, err)
	}
}

func TestRefusesWhatCannotWork(t *testing.T) {
	cases := map[string]map[string]string{
		"a token and no name":           {"REGISTRATION_BOT_TOKEN": "1:a"},
		"a name and no token":           {"REGISTRATION_BOT_USERNAME": "my_bot"},
		"open with no bot":              {"REGISTRATION_OPEN": "true", "PUBLIC_SITE_URL": "https://x.test"},
		"open with no site":             {"REGISTRATION_OPEN": "true", "REGISTRATION_BOT_TOKEN": "1:a", "REGISTRATION_BOT_USERNAME": "my_bot"},
		"a boolean that is not":         {"REGISTRATION_OPEN": "maybe"},
		"a calling code with a plus":    {"PHONE_DEFAULT_COUNTRY": "+34"},
		"a calling code that is long":   {"PHONE_DEFAULT_COUNTRY": "3412"},
		"a mail server with no address": {"SMTP_HOST": "smtp.example.com"},
	}
	for name, kv := range cases {
		env(t, kv)
		if _, err := Load(); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.TrimSpace(err.Error()) == "" {
			t.Errorf("%s: no message", name)
		}
	}
}
