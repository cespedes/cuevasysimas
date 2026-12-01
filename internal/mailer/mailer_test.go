package mailer

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"
)

// fakeSMTP is a server that takes one message and keeps it.
func fakeSMTP(t *testing.T) (port string, got chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got = make(chan string, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		say := func(s string) { fmt.Fprintf(conn, "%s\r\n", s) }
		say("220 fake ESMTP")
		var data strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if inData {
				if line == "." {
					inData = false
					got <- data.String()
					say("250 queued")
					continue
				}
				data.WriteString(line + "\r\n")
				continue
			}
			switch cmd := strings.ToUpper(line); {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				say("250 fake")
			case strings.HasPrefix(cmd, "MAIL"), strings.HasPrefix(cmd, "RCPT"):
				say("250 ok")
			case cmd == "DATA":
				inData = true
				say("354 go")
			case cmd == "QUIT":
				say("221 bye")
				return
			default:
				say("500 what")
			}
		}
	}()
	_, port, _ = net.SplitHostPort(l.Addr().String())
	return port, got
}

func TestSendsAnEmail(t *testing.T) {
	port, got := fakeSMTP(t)
	m, err := New(Config{Host: "127.0.0.1", Port: port, From: "Cuevas y simas <hola@cuevasysimas.es>"})
	if err != nil {
		t.Fatal(err)
	}
	body := "Hola, Ana.\n\nEntra en https://cuevasysimas.es/entrar/enlace?token=abc_DEF-123\n\nPérez, ñandú.\n"
	if err := m.Send(context.Background(), "ana@example.com", "Tu enlace — Cuevas y simas", body); err != nil {
		t.Fatal(err)
	}
	var raw string
	select {
	case raw = <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("nothing arrived")
	}
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("To") != "ana@example.com" || !strings.Contains(msg.Header.Get("From"), "hola@cuevasysimas.es") {
		t.Errorf("headers: %v", msg.Header)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subject != "Tu enlace — Cuevas y simas" {
		t.Errorf("subject: %q %v", subject, err)
	}
	text, _ := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if strings.ReplaceAll(string(text), "\r\n", "\n") != body {
		t.Errorf("body: %q", text)
	}
}

func TestRefusesWhatCouldBreakTheHeaders(t *testing.T) {
	port, _ := fakeSMTP(t)
	m, _ := New(Config{Host: "127.0.0.1", Port: port, From: "hola@cuevasysimas.es"})
	for _, to := range []string{"", "ana", "ana@example.com\r\nBcc: x@y.z", "Ana <ana@example.com>", "a@b.c, d@e.f"} {
		if err := m.Send(context.Background(), to, "s", "b"); err == nil {
			t.Errorf("%q accepted", to)
		}
	}
	// A subject with a newline stays one header.
	raw := string(m.message("ana@example.com", "Hola\r\nBcc: x@y.z", "b"))
	head := raw[:strings.Index(raw, "\r\n\r\n")]
	if strings.Contains(head, "\r\nBcc:") {
		t.Errorf("header injection: %q", head)
	}
}

func TestWithNoServerItOnlyLogs(t *testing.T) {
	m, err := New(Config{})
	if err != nil || m.Configured() {
		t.Fatal(err)
	}
	if err := m.Send(context.Background(), "ana@example.com", "s", "b"); err != nil {
		t.Errorf("logging is not failing: %v", err)
	}
	if _, err := New(Config{Host: "smtp.example.com", From: "not an address"}); err == nil {
		t.Error("a server with an unusable From")
	}
}
