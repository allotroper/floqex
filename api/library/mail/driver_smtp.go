package mail

import (
	"crypto/tls"
	"net"
	stdmail "net/mail"
	"net/smtp"
	"strconv"
	"time"

	"github.com/jordan-wright/email"
)

type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string `json:"-"`
}

func (s SMTP) Send(msg Email) error {
	m := email.NewEmail()
	m.From = (&stdmail.Address{Name: msg.From.Name, Address: msg.From.Address}).String()
	m.To, m.Cc, m.Bcc = msg.To, msg.Cc, msg.Bcc
	m.Subject, m.Text, m.HTML = msg.Subject, msg.Text, msg.HTML
	body, err := m.Bytes()
	if err != nil {
		return err
	}

	// Bound both the connection and the SMTP exchange, including TLS negotiation.
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)), 5*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return err
	}
	tlsConfig := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	if s.Port == 465 {
		conn = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if s.Port != 465 {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsConfig); err != nil {
				return err
			}
		}
	}
	if s.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			return err
		}
	}
	if err := client.Mail(msg.From.Address); err != nil {
		return err
	}
	for _, group := range [][]string{msg.To, msg.Cc, msg.Bcc} {
		for _, recipient := range group {
			if err := client.Rcpt(recipient); err != nil {
				return err
			}
		}
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err = writer.Write(body); err != nil {
		return err
	}
	if err = writer.Close(); err != nil {
		return err
	}
	// Acknowledgment of DATA confirms acceptance, even if QUIT fails.
	_ = client.Quit()
	return nil
}
