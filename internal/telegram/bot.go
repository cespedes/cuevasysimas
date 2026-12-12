package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Bot is the part of the Bot API that a bot that talks to people needs: to ask for what they wrote
// (getUpdates, by long polling) and to answer (sendMessage). Plain net/http and encoding/json, like Sender.
type Bot struct {
	token string
	// base is the address of the API, https://api.telegram.org unless a test points it elsewhere.
	base string
	// short answers the calls that return at once, and long the one that waits for something to come.
	short, long *http.Client
}

// pollSeconds is how long a call to getUpdates waits for news.
const pollSeconds = 50

// NewBot makes a client of the bot with that token.
func NewBot(token string) *Bot {
	return &Bot{
		token: token, base: "https://api.telegram.org",
		short: &http.Client{Timeout: 15 * time.Second},
		long:  &http.Client{Timeout: (pollSeconds + 20) * time.Second},
	}
}

// WithBaseURL points the client at another server: for the tests, which fake Telegram.
func (b *Bot) WithBaseURL(base string) *Bot {
	b.base = base
	return b
}

// User, Chat, Contact, Message and Update are what Telegram says, with only the fields that are read.
type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
}

type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

// Contact is a phone that somebody shared. UserID is the Telegram user it belongs to, which is what tells a
// person's own contact from one that they forwarded.
type Contact struct {
	PhoneNumber string `json:"phone_number"`
	FirstName   string `json:"first_name"`
	UserID      int64  `json:"user_id"`
}

type Message struct {
	MessageID int64    `json:"message_id"`
	From      *User    `json:"from"`
	Chat      Chat     `json:"chat"`
	Text      string   `json:"text"`
	Contact   *Contact `json:"contact"`
}

type Update struct {
	UpdateID int64    `json:"update_id"`
	Message  *Message `json:"message"`
}

type apiResponse struct {
	OK          bool            `json:"ok"`
	Description string          `json:"description"`
	Result      json.RawMessage `json:"result"`
}

func (b *Bot) call(ctx context.Context, client *http.Client, method string, params any, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.base+"/bot"+b.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		// The error of net/http carries the address, which has the token in it: say only what failed.
		var uerr *url.Error
		if asURLError(err, &uerr) {
			return fmt.Errorf("telegram %s: %w", method, uerr.Err)
		}
		return fmt.Errorf("telegram %s: %w", method, err)
	}
	defer resp.Body.Close()
	var parsed apiResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return fmt.Errorf("telegram %s: decode the answer: %w", method, err)
	}
	if !parsed.OK {
		return fmt.Errorf("telegram %s: %s", method, parsed.Description)
	}
	if out != nil {
		return json.Unmarshal(parsed.Result, out)
	}
	return nil
}

func asURLError(err error, target **url.Error) bool {
	for err != nil {
		if u, ok := err.(*url.Error); ok {
			*target = u
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}

// GetUpdates waits for what people wrote to the bot since the update with id offset (0: everything that
// has not been answered yet), for up to pollSeconds.
func (b *Bot) GetUpdates(ctx context.Context, offset int64) ([]Update, error) {
	var updates []Update
	err := b.call(ctx, b.long, "getUpdates", map[string]any{
		"offset": offset, "timeout": pollSeconds, "allowed_updates": []string{"message"},
	}, &updates)
	return updates, err
}

// Markup is the keyboard that goes with a message: a button that shares the contact of whoever presses it,
// or the removal of one that was shown.
type Markup map[string]any

// ContactKeyboard is a keyboard with one button that shares the phone of whoever presses it. It is persistent
// (is_persistent, Bot API 6.6): the client shows it open instead of behind the small keyboard icon, where
// somebody who has not used the bot before would not look for it.
func ContactKeyboard(label string) Markup {
	return Markup{
		"keyboard":          [][]map[string]any{{{"text": label, "request_contact": true}}},
		"resize_keyboard":   true,
		"one_time_keyboard": true,
		"is_persistent":     true,
	}
}

// RemoveKeyboard takes a keyboard away.
func RemoveKeyboard() Markup { return Markup{"remove_keyboard": true} }

// SendMessage answers a chat, with a keyboard if markup is not nil.
func (b *Bot) SendMessage(ctx context.Context, chatID int64, text string, markup Markup) error {
	params := map[string]any{"chat_id": strconv.FormatInt(chatID, 10), "text": text, "disable_web_page_preview": true}
	if markup != nil {
		params["reply_markup"] = markup
	}
	return b.call(ctx, b.short, "sendMessage", params, nil)
}

// SendText answers a chat with a text and no keyboard.
func (b *Bot) SendText(ctx context.Context, chatID int64, text string) error {
	return b.SendMessage(ctx, chatID, text, nil)
}
