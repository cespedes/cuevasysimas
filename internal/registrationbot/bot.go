// Package registrationbot is the Telegram bot that proves a phone: a person who is registering opens it (the
// site links to it) and shares their own contact. Whatever they write, the bot answers by asking for the contact
// with a button, which stays shown. The phone that Telegram gives for that contact is the proof, so it is
// accepted only if the contact is the sender's (the user of the contact is the user who wrote) and a registration
// is waiting for that phone. The bot answers in Spanish, takes nothing else, and keeps nothing: what it learns
// goes to the people service.
package registrationbot

import (
	"context"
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
	VerifyPhone(ctx context.Context, senderID, contactUserID int64, contactPhone string) (people.PhoneResult, error)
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

const contactButton = "Compartir mi teléfono"

// greeting asks for the contact and, since the button is in the panel of the keyboard of Telegram and not in the
// chat, says how to get to it: the keyboard is asked to be shown open, but a client that does not do it would
// leave the button behind an icon, with no clue that it is there.
const greeting = "¡Hola! Este bot sirve para comprobar tu teléfono cuando te registras en Cuevas y simas.\n\n" +
	"Si ya has empezado el registro en %s/registro, compárteme tu contacto: toca el botón «" + contactButton +
	"» que aparece debajo (si no lo ves, pulsa primero el icono de teclado que hay a la derecha). " +
	"Solo se usa para eso: no se publica ni se enseña a nadie."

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
	if m.Contact != nil {
		b.contact(ctx, m, reply)
		return
	}
	reply(strings.Replace(greeting, "%s", b.siteURL, 1), telegram.ContactKeyboard(contactButton))
}

func (b *Bot) contact(ctx context.Context, m *telegram.Message, reply func(string, telegram.Markup)) {
	res, err := b.people.VerifyPhone(ctx, m.From.ID, m.Contact.UserID, m.Contact.PhoneNumber)
	if err != nil {
		slog.Error("the registration bot could not verify a phone", "error", err)
		reply("No he podido enviarte el correo de confirmación. Inténtalo de nuevo en unos minutos.", nil)
		return
	}
	switch res {
	case people.PhoneVerified:
		reply("Teléfono comprobado. Te hemos enviado un correo: abre el enlace que trae para terminar el registro, o escribe su código en la página del registro.", telegram.RemoveKeyboard())
	case people.PhoneNotYours:
		reply("Ese contacto no es el tuyo. Pulsa el botón «"+contactButton+"» para enviar el tuyo.", nil)
	case people.PhoneTaken:
		reply("Ya hay una cuenta con este teléfono o con esta cuenta de Telegram. Entra en "+b.siteURL+"/entrar.", telegram.RemoveKeyboard())
	default:
		reply("No hay ningún registro esperando ese teléfono. Empieza en "+b.siteURL+"/registro, con el teléfono que vas a compartir.", telegram.RemoveKeyboard())
	}
}
