package telegram

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBotGetUpdatesAndSend(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.URL.Path+" "+string(body))
		switch r.URL.Path {
		case "/botTOKEN/getUpdates":
			_, _ = io.WriteString(w, `{"ok":true,"result":[{"update_id":7,"message":{"message_id":1,"from":{"id":5,"is_bot":false,"first_name":"Ana"},"chat":{"id":5,"type":"private"},"text":"/start abc"}},{"update_id":8,"message":{"message_id":2,"from":{"id":5},"chat":{"id":5,"type":"private"},"contact":{"phone_number":"+34600000000","user_id":5}}}]}`)
		case "/botTOKEN/sendMessage":
			_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":9}}`)
		default:
			_, _ = io.WriteString(w, `{"ok":false,"description":"Bad Request: chat not found"}`)
		}
	}))
	defer srv.Close()
	bot := NewBot("TOKEN").WithBaseURL(srv.URL)

	updates, err := bot.GetUpdates(context.Background(), 7)
	if err != nil || len(updates) != 2 {
		t.Fatalf("updates: %v %v", updates, err)
	}
	if updates[0].Message.Text != "/start abc" || updates[0].Message.From.ID != 5 || updates[0].Message.Chat.Type != "private" {
		t.Errorf("the first: %+v", updates[0].Message)
	}
	if c := updates[1].Message.Contact; c == nil || c.PhoneNumber != "+34600000000" || c.UserID != 5 {
		t.Errorf("the contact: %+v", updates[1].Message.Contact)
	}
	if !strings.Contains(seen[0], `"offset":7`) || !strings.Contains(seen[0], `"timeout":50`) {
		t.Errorf("the call: %s", seen[0])
	}

	if err := bot.SendMessage(context.Background(), 5, "Hola", ContactKeyboard("Compartir")); err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(strings.TrimPrefix(seen[1], "/botTOKEN/sendMessage ")), &sent); err != nil {
		t.Fatal(err)
	}
	markup := sent["reply_markup"].(map[string]any)
	button := markup["keyboard"].([]any)[0].([]any)[0].(map[string]any)
	if sent["chat_id"] != "5" || sent["text"] != "Hola" || button["request_contact"] != true {
		t.Errorf("the message: %v", sent)
	}
	if err := bot.SendText(context.Background(), 5, "x"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(seen[2], "reply_markup") {
		t.Error("a text has no keyboard")
	}
}

func TestBotErrorsDoNotLeakTheToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":false,"description":"Forbidden: bot was blocked by the user"}`)
	}))
	bot := NewBot("SECRET:TOKEN").WithBaseURL(srv.URL)
	err := bot.SendText(context.Background(), 5, "x")
	if err == nil || !strings.Contains(err.Error(), "blocked by the user") || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("the answer of Telegram: %v", err)
	}
	srv.Close()
	err = bot.SendText(context.Background(), 5, "x")
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("a failure to connect says the token: %v", err)
	}
}
