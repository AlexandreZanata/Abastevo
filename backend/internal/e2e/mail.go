package e2e

import (
	"bufio"
	"encoding/base64"
	"io"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"regexp"
	"strings"
	"time"
)

// MailUser is the login that the API uses on the simulated mail server.
const MailUser = "e2e-mail"

var mailCode = regexp.MustCompile(`\b[0-9]{6}\b`)

// serveMail is a mail server that keeps the messages in memory. It speaks TLS
// from the first byte, asks for the login and accepts only .invalid addresses,
// which reach nobody.
func (p *Provider) serveMail(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go p.mailSession(conn)
	}
}

func (p *Provider) mailSession(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	in := bufio.NewReader(conn)
	say := func(line string) bool {
		_, err := io.WriteString(conn, line+"\r\n")
		return err == nil
	}
	if !say("220 e2e") {
		return
	}
	signedIn, recipient := false, ""
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb, _, _ := strings.Cut(strings.ToUpper(line), " ")
		answer := "250 ok"
		switch verb {
		case "EHLO", "HELO":
			answer = "250-e2e\r\n250 AUTH PLAIN"
		case "AUTH":
			login := base64.StdEncoding.EncodeToString([]byte("\x00" + MailUser + "\x00" + p.mailPassword))
			if line != "AUTH PLAIN "+login {
				p.refuse("a mail login with other credentials")
				answer = "535 refused"
				break
			}
			signedIn, answer = true, "235 ok"
		case "MAIL":
			if !signedIn {
				answer = "530 login first"
			}
		case "RCPT":
			recipient = strings.ToLower(strings.Trim(line[len("RCPT TO:"):], "<> "))
			if !signedIn || !strings.HasSuffix(recipient, ".invalid") {
				p.refuse("mail to an address outside .invalid")
				answer = "550 refused"
				recipient = ""
			}
		case "DATA":
			if recipient == "" {
				answer = "503 no recipient"
				break
			}
			if !say("354 go") {
				return
			}
			text, err := readMail(in)
			if err != nil {
				return
			}
			p.mu.Lock()
			p.inbox[recipient] = append(p.inbox[recipient], text)
			p.mu.Unlock()
		case "QUIT":
			say("221 bye")
			return
		case "RSET", "NOOP":
		default:
			answer = "502 unknown"
		}
		if !say(answer) {
			return
		}
	}
}

func readMail(in *bufio.Reader) (string, error) {
	var raw strings.Builder
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return "", err
		}
		if strings.TrimRight(line, "\r\n") == "." {
			break
		}
		raw.WriteString(strings.TrimPrefix(line, "."))
	}
	message, err := mail.ReadMessage(strings.NewReader(raw.String()))
	if err != nil {
		return "", err
	}
	text, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	return string(text), err
}

// Mail returns the messages of one address, oldest first.
func (p *Provider) Mail(address string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.inbox[strings.ToLower(address)]...)
}

// Code waits for the n-th message of an address and returns the code in it.
func (p *Provider) Code(t T, address string, n int) string {
	t.Helper()
	Eventually(t, 15*time.Second, "no e-mail with a code arrived", func() bool { return len(p.Mail(address)) >= n })
	code := mailCode.FindString(p.Mail(address)[n-1])
	if code == "" {
		t.Fatalf("the e-mail holds no code")
	}
	return code
}
