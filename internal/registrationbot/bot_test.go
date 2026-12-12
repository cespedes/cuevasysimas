package registrationbot

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cespedes/cuevasysimas/internal/people"
	"github.com/cespedes/cuevasysimas/internal/telegram"
)

type reply struct {
	chat   int64
	text   string
	markup telegram.Markup
}

type fakeAPI struct {
	updates [][]telegram.Update
	calls   int
	offsets []int64
	replies []reply
	cancel  context.CancelFunc
	failing bool
}

func (f *fakeAPI) GetUpdates(_ context.Context, offset int64) ([]telegram.Update, error) {
	f.offsets = append(f.offsets, offset)
	if f.failing {
		f.failing = false
		return nil, errors.New("telegram down")
	}
	if f.calls >= len(f.updates) {
		f.cancel()
		return nil, nil
	}
	f.calls++
	return f.updates[f.calls-1], nil
}

func (f *fakeAPI) SendMessage(_ context.Context, chat int64, text string, markup telegram.Markup) error {
	f.replies = append(f.replies, reply{chat, text, markup})
	return nil
}

type fakePeople struct {
	result    people.PhoneResult
	verifyErr error
	verified  [][3]any
}

func (f *fakePeople) VerifyPhone(_ context.Context, sender, contactUser int64, phone string) (people.PhoneResult, error) {
	f.verified = append(f.verified, [3]any{sender, contactUser, phone})
	return f.result, f.verifyErr
}

func msg(text string, contact *telegram.Contact) telegram.Update {
	return telegram.Update{UpdateID: 1, Message: &telegram.Message{
		From: &telegram.User{ID: 5, FirstName: "Ana"}, Chat: telegram.Chat{ID: 5, Type: "private"}, Text: text, Contact: contact,
	}}
}

func newBot(p *fakePeople) (*Bot, *fakeAPI) {
	api := &fakeAPI{}
	b := New(api, p, "https://example.test/")
	b.retry = time.Millisecond
	return b, api
}

// Whatever a person writes (the start of the bot with the link of the site, with no link, or anything else) the
// bot asks for their contact with a button that stays shown, and says where the registration begins.
func TestAnyMessageAsksForTheContact(t *testing.T) {
	p := &fakePeople{}
	b, api := newBot(p)
	texts := []string{"/start", "/start tok_123", "hola", "/ayuda"}
	for _, text := range texts {
		b.Handle(context.Background(), msg(text, nil))
	}
	if len(api.replies) != len(texts) || len(p.verified) != 0 {
		t.Fatalf("replies %d, verified %v", len(api.replies), p.verified)
	}
	for _, r := range api.replies {
		if !strings.Contains(r.text, "https://example.test/registro") || !strings.Contains(r.text, "Compartir mi teléfono") {
			t.Errorf("it says where to start and what to press: %q", r.text)
		}
		if r.markup["keyboard"] == nil || r.markup["is_persistent"] != true {
			t.Errorf("it shows the button of the contact, and keeps it shown: %+v", r.markup)
		}
	}
}

func TestContactResults(t *testing.T) {
	cases := []struct {
		result people.PhoneResult
		want   string
	}{
		{people.PhoneVerified, "Teléfono comprobado"},
		{people.PhoneNotYours, "no es el tuyo"},
		{people.PhoneTaken, "Ya hay una cuenta"},
		{people.PhoneNoRegistration, "No hay ningún registro"},
	}
	for _, c := range cases {
		p := &fakePeople{result: c.result}
		b, api := newBot(p)
		b.Handle(context.Background(), msg("", &telegram.Contact{PhoneNumber: "+34600000000", UserID: 9}))
		if len(api.replies) != 1 || !strings.Contains(api.replies[0].text, c.want) {
			t.Errorf("%v: %+v", c.result, api.replies)
		}
		// The bot passes on who wrote and whose the contact says it is: the service decides.
		if got := p.verified[0]; got != [3]any{int64(5), int64(9), "+34600000000"} {
			t.Errorf("verify called with %v", got)
		}
	}
	p := &fakePeople{verifyErr: errors.New("smtp down")}
	b, api := newBot(p)
	b.Handle(context.Background(), msg("", &telegram.Contact{PhoneNumber: "1", UserID: 5}))
	if !strings.Contains(api.replies[0].text, "No he podido") {
		t.Errorf("a failure: %q", api.replies[0].text)
	}
}

// Only a person writing in a private chat is answered.
func TestIgnoresWhatIsNotAPersonInAPrivateChat(t *testing.T) {
	p := &fakePeople{}
	b, api := newBot(p)
	group := msg("/start x", nil)
	group.Message.Chat.Type = "group"
	bot := msg("/start x", nil)
	bot.Message.From.IsBot = true
	anonymous := msg("/start x", nil)
	anonymous.Message.From = nil
	for _, u := range []telegram.Update{group, bot, anonymous, {UpdateID: 4}} {
		b.Handle(context.Background(), u)
	}
	if len(api.replies) != 0 || len(p.verified) != 0 {
		t.Errorf("answered: %+v %v", api.replies, p.verified)
	}
}

func TestRunConfirmsWhatItHandledAndRecovers(t *testing.T) {
	p := &fakePeople{}
	b, api := newBot(p)
	ctx, cancel := context.WithCancel(context.Background())
	api.cancel = cancel
	api.failing = true
	first, second := msg("/start a", nil), msg("hola", nil)
	first.UpdateID, second.UpdateID = 10, 11
	api.updates = [][]telegram.Update{{first, second}}
	done := make(chan struct{})
	go func() { b.Run(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not stop with its context")
	}
	if len(api.replies) != 2 {
		t.Fatalf("replies: %d", len(api.replies))
	}
	// After the failure it asked again from the start, and then from after the last update it handled.
	if len(api.offsets) < 3 || api.offsets[0] != 0 || api.offsets[1] != 0 || api.offsets[2] != 12 {
		t.Errorf("offsets: %v", api.offsets)
	}
}
