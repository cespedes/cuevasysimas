// Package registrationbot is the Telegram bot that proves a phone: a person who is registering opens it
// from the link that the site gave them, and shares their own contact. The phone that Telegram gives for
// that contact is the proof, so it is accepted only if the contact is the sender's (the user of the contact is
// the user who wrote) and it is the one that was typed in the registration. The bot answers in Spanish,
// takes nothing else, and keeps nothing: what it learns goes to the people service.
package registrationbot

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/cespedes/cuevasysimas/internal/people"
	"github.com/cespedes/cuevasysimas/internal/telegram"
)

// API is the part of the Telegram client that the bot uses.
type API interface {
	GetUpdates(ctx context.Context, offset int64) ([]telegram.Update, error)
	SendMessage(ctx context.Context, chatID int64, text string, markup telegram.Markup) error
}

// People is what the bot asks of the service of the people.
type People interface {
	BeginPhoneCheck(ctx context.Context, telegramToken string, chatID int64) (string, error)
	VerifyPhone(ctx context.Context, chatID, senderID, contactUserID int64, contactPhone string) (people.PhoneResult, error)
}

type Bot struct {
	api     API
	people  People
	siteURL string
	// retry is how long to wait after a failed call to Telegram.
	retry time.Duration
}

// New makes the bot. siteURL is where a person starts the registration (https://cuevasysimas.es).
func New(api API, people People, siteURL string) *Bot {
	return &Bot{api: api, people: people, siteURL: strings.TrimRight(siteURL, "/"), retry: 5 * time.Second}
}

// Run answers people until ctx is done.
func (b *Bot) Run(ctx context.Context) {
	var offset int64
	for ctx.Err() == nil {
		updates, err := b.api.GetUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("the registration bot could not ask Telegram for news", "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(b.retry):
			}
			continue
		}
		for _, u := range updates {
			offset = max(offset, u.UpdateID+1)
			b.Handle(ctx, u)
		}
	}
}

const startText = "Hola. Este bot sirve para comprobar tu teléfono cuando te registras en Cuevas y simas.\n\n" +
	"Empieza en %s/registro y el enlace que verás te traerá de vuelta aquí."

// Handle answers one update.
func (b *Bot) Handle(ctx context.Context, u telegram.Update) {
	m := u.Message
	// Only a person writing to the bot in a private chat: not a group, not another bot, not a channel.
	if m == nil || m.From == nil || m.From.IsBot || m.Chat.Type != "private" {
		return
	}
	reply := func(text string, markup telegram.Markup) {
		if err := b.api.SendMessage(ctx, m.Chat.ID, text, markup); err != nil {
			slog.Warn("the registration bot could not answer", "error", err)
		}
	}
	switch {
	case m.Contact != nil:
		b.contact(ctx, m, reply)
	case strings.HasPrefix(m.Text, "/start "):
		b.start(ctx, m, strings.TrimSpace(strings.TrimPrefix(m.Text, "/start ")), reply)
	default:
		reply(strings.Replace(startText, "%s", b.siteURL, 1), telegram.RemoveKeyboard())
	}
}

func (b *Bot) start(ctx context.Context, m *telegram.Message, token string, reply func(string, telegram.Markup)) {
	name, err := b.people.BeginPhoneCheck(ctx, token, m.Chat.ID)
	switch {
	case errors.Is(err, people.ErrNotFound):
		reply("Este enlace ya no sirve. Vuelve a empezar en "+b.siteURL+"/registro.", telegram.RemoveKeyboard())
	case err != nil:
		slog.Error("the registration bot could not start a phone check", "error", err)
		reply("Ha habido un problema. Inténtalo de nuevo en unos minutos.", nil)
	default:
		reply("Hola, "+name+". Para comprobar tu teléfono pulsa el botón «Compartir mi teléfono». "+
			"Solo se usa para eso: no se publica ni se enseña a nadie.", telegram.ContactKeyboard("Compartir mi teléfono"))
	}
}

func (b *Bot) contact(ctx context.Context, m *telegram.Message, reply func(string, telegram.Markup)) {
	res, err := b.people.VerifyPhone(ctx, m.Chat.ID, m.From.ID, m.Contact.UserID, m.Contact.PhoneNumber)
	if err != nil {
		slog.Error("the registration bot could not verify a phone", "error", err)
		reply("No he podido enviarte el correo de confirmación. Inténtalo de nuevo en unos minutos.", nil)
		return
	}
	switch res {
	case people.PhoneVerified:
		reply("Teléfono comprobado. Te hemos enviado un correo: abre el enlace que trae para terminar el registro.", telegram.RemoveKeyboard())
	case people.PhoneNotYours:
		reply("Ese contacto no es el tuyo. Pulsa el botón «Compartir mi teléfono» para enviar el tuyo.", nil)
	case people.PhoneMismatch:
		reply("Ese teléfono no coincide con el que escribiste al registrarte. Vuelve a empezar en "+b.siteURL+"/registro con el correcto.", telegram.RemoveKeyboard())
	case people.PhoneTaken:
		reply("Ya hay una cuenta con este teléfono o con esta cuenta de Telegram. Entra en "+b.siteURL+"/entrar.", telegram.RemoveKeyboard())
	default:
		reply("No hay ningún registro esperando tu teléfono. Empieza en "+b.siteURL+"/registro.", telegram.RemoveKeyboard())
	}
}
