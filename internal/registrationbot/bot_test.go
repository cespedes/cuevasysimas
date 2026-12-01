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
	began     []string
	name      string
	beginErr  error
	result    people.PhoneResult
	verifyErr error
	verified  [][4]any
}

func (f *fakePeople) BeginPhoneCheck(_ context.Context, token string, chat int64) (string, error) {
	f.began = append(f.began, token)
	return f.name, f.beginErr
}

func (f *fakePeople) VerifyPhone(_ context.Context, chat, sender, contactUser int64, phone string) (people.PhoneResult, error) {
	f.verified = append(f.verified, [4]any{chat, sender, contactUser, phone})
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

func TestStartAsksForTheContact(t *testing.T) {
	p := &fakePeople{name: "Ana"}
	b, api := newBot(p)
	b.Handle(context.Background(), msg("/start tok_123", nil))
	if len(p.began) != 1 || p.began[0] != "tok_123" {
		t.Fatalf("begun: %v", p.began)
	}
	r := api.replies[0]
	if !strings.Contains(r.text, "Ana") || r.markup == nil || r.markup["keyboard"] == nil {
		t.Errorf("it asks for the contact: %+v", r)
	}

	p.beginErr = people.ErrNotFound
	b.Handle(context.Background(), msg("/start tok_old", nil))
	if got := api.replies[1].text; !strings.Contains(got, "ya no sirve") || !strings.Contains(got, "https://example.test/registro") {
		t.Errorf("an old link: %q", got)
	}

	p.beginErr = errors.New("database down")
	b.Handle(context.Background(), msg("/start tok", nil))
	if got := api.replies[2].text; !strings.Contains(got, "problema") {
		t.Errorf("an error: %q", got)
	}
}

func TestOtherTextOnlyExplains(t *testing.T) {
	p := &fakePeople{}
	b, api := newBot(p)
	for _, text := range []string{"/start", "hola", "/ayuda"} {
		b.Handle(context.Background(), msg(text, nil))
	}
	if len(api.replies) != 3 || len(p.began) != 0 {
		t.Fatalf("replies %d, begun %v", len(api.replies), p.began)
	}
	if !strings.Contains(api.replies[0].text, "https://example.test/registro") {
		t.Errorf("it says where to start: %q", api.replies[0].text)
	}
}

func TestContactResults(t *testing.T) {
	cases := []struct {
		result people.PhoneResult
		want   string
	}{
		{people.PhoneVerified, "Teléfono comprobado"},
		{people.PhoneNotYours, "no es el tuyo"},
		{people.PhoneMismatch, "no coincide"},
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
		if got := p.verified[0]; got != [4]any{int64(5), int64(5), int64(9), "+34600000000"} {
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
	if len(api.replies) != 0 || len(p.began) != 0 {
		t.Errorf("answered: %+v %v", api.replies, p.began)
	}
}

func TestRunConfirmsWhatItHandledAndRecovers(t *testing.T) {
	p := &fakePeople{name: "Ana"}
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
