// Package mailer sends the emails of the site (the links to confirm an address and to sign in) through an SMTP
// server, with the standard library only. With no server configured it logs the message instead of sending
// it, which is right for developing and for a fresh installation, and is how a link is read there.
package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// Config is the SMTP server and who the emails come from. With an empty Host nothing is sent.
type Config struct {
	Host, Port, Username, Password string
	// From is the address (or "Name <address>") that the emails come from.
	From string
}

// Mailer sends emails.
type Mailer struct {
	cfg  Config
	from *mail.Address
	now  func() time.Time
}

// New makes a mailer. A configuration with a host and an unusable From is an error.
func New(cfg Config) (*Mailer, error) {
	m := &Mailer{cfg: cfg, now: time.Now}
	if cfg.Host == "" {
		return m, nil
	}
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("SMTP_FROM is not an address: %w", err)
	}
	m.from = from
	if m.cfg.Port == "" {
		m.cfg.Port = "587"
	}
	return m, nil
}

// Configured says whether emails are sent, and not only logged.
func (m *Mailer) Configured() bool { return m.cfg.Host != "" }

const timeout = 30 * time.Second

// Send sends a plain text email. The address, the subject and the body may not break the headers.
func (m *Mailer) Send(ctx context.Context, to, subject, body string) error {
	addr, err := mail.ParseAddress(to)
	if err != nil || addr.Address != to || strings.ContainsAny(to, "\r\n") {
		return fmt.Errorf("not an address to send to: %q", to)
	}
	if !m.Configured() {
		slog.Info("email not sent: no SMTP_HOST configured, logging instead", "to", to, "subject", subject, "body", body)
		return nil
	}
	msg := m.message(addr.Address, subject, body)
	done := make(chan error, 1)
	go func() { done <- m.deliver(addr.Address, msg) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Mailer) message(to, subject, body string) []byte {
	var b strings.Builder
	h := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	h("From", m.from.String())
	h("To", to)
	h("Subject", mime.QEncoding.Encode("utf-8", strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)))
	h("Date", m.now().UTC().Format(time.RFC1123Z))
	h("MIME-Version", "1.0")
	h("Content-Type", `text/plain; charset="utf-8"`)
	h("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")
	w := quotedprintable.NewWriter(&b)
	_, _ = io.WriteString(w, strings.ReplaceAll(body, "\n", "\r\n"))
	_ = w.Close()
	return []byte(b.String())
}

// deliver talks SMTP: implicit TLS on port 465, STARTTLS where the server offers it, and the credentials if
// there are any (which are never sent over a connection that is not encrypted, unless it is to this machine).
func (m *Mailer) deliver(to string, msg []byte) error {
	address := net.JoinHostPort(m.cfg.Host, m.cfg.Port)
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	var err error
	if m.cfg.Port == "465" {
		conn, err = tls.DialWithDialer(dialer, "tcp", address, &tls.Config{ServerName: m.cfg.Host, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = dialer.Dial("tcp", address)
	}
	if err != nil {
		return fmt.Errorf("connect to the SMTP server: %w", err)
	}
	_ = conn.SetDeadline(m.now().Add(timeout))
	c, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("talk to the SMTP server: %w", err)
	}
	defer c.Close()
	if m.cfg.Port != "465" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: m.cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
				return fmt.Errorf("start TLS: %w", err)
			}
		}
	}
	if m.cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Host)); err != nil {
			return fmt.Errorf("sign in to the SMTP server: %w", err)
		}
	}
	if err := c.Mail(m.from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return errors.Join(c.Quit())
}
