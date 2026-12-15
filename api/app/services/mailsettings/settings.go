// Package mailsettings resolves site-wide SMTP settings for a single request.
package mailsettings

import (
	"errors"
	"net"
	stdmail "net/mail"
	"strings"
	"unicode"

	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/mail"
	"github.com/allotroper/floqex/api/library/site"
)

const (
	Environment = "environment"
	Database    = "database"
	Disabled    = "disabled"
)

var ErrNotConfigured = errors.New("未配置 MAIL")

type Input struct {
	Source      string `json:"source"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	FromAddress string `json:"from_address"`
	FromName    string `json:"from_name"`
}

func snapshot(s site.Settings) Input {
	switch s.MailSource {
	case Environment:
		return Input{
			Source:      Environment,
			Host:        strings.TrimSpace(config.GetString("mail.smtp.host")),
			Port:        config.GetInt("mail.smtp.port"),
			Username:    strings.TrimSpace(config.GetString("mail.smtp.username")),
			Password:    config.GetString("mail.smtp.password"),
			FromAddress: strings.TrimSpace(config.GetString("mail.from.address")),
			FromName:    strings.TrimSpace(config.GetString("mail.from.name")),
		}
	case Database:
		return Input{
			Source: Database, Host: s.SMTPHost, Port: s.SMTPPort,
			Username: s.SMTPUsername, FromAddress: s.FromAddress, FromName: s.FromName,
		}
	default:
		return Input{Source: Disabled}
	}
}

// Public never needs to decrypt the stored password.
func Public(s site.Settings) any {
	m := snapshot(s)
	return map[string]any{
		"source": m.Source, "host": m.Host, "port": m.Port, "username": m.Username,
		"password_set": m.Password != "" || (s.MailSource == Database && s.SMTPPasswordCiphertext != ""),
		"from_address": m.FromAddress, "from_name": m.FromName,
	}
}

func validAddress(address string) bool {
	parsed, err := stdmail.ParseAddress(address)
	return err == nil && parsed.Address == address && !strings.ContainsAny(address, "\r\n")
}

func (m Input) validate(hasPassword bool) error {
	if m.Host == "" || m.Port == 0 || m.FromAddress == "" {
		return ErrNotConfigured
	}
	if net.ParseIP(m.Host) == nil && strings.ContainsAny(m.Host, ":/@[]\\ \t\r\n") {
		return errors.New("SMTP 主机应为域名或 IP 地址")
	}
	if m.Port < 1 || m.Port > 65535 {
		return errors.New("SMTP 端口应为 1 到 65535")
	}
	if !validAddress(m.FromAddress) || strings.IndexFunc(m.FromName, unicode.IsControl) >= 0 {
		return errors.New("请检查发件人名称和地址")
	}
	if (m.Username != "") != hasPassword {
		return errors.New("请同时填写 SMTP 用户名和密码，或同时留空")
	}
	return nil
}

// Apply updates only the mail fields, after validating the entire replacement.
// An omitted password means keep only for the same database-backed login.
func Apply(s *site.Settings, input Input) error {
	var next site.Settings
	switch input.Source {
	case Environment, Disabled:
		// Switching source also erases the previous database credentials.
	case Database:
		input.Host = strings.TrimSpace(input.Host)
		input.Username = strings.TrimSpace(input.Username)
		input.FromName = strings.TrimSpace(input.FromName)
		input.FromAddress = strings.TrimSpace(input.FromAddress)
		next.SMTPHost, next.SMTPPort, next.SMTPUsername = input.Host, input.Port, input.Username
		next.FromName, next.FromAddress = input.FromName, input.FromAddress
		if input.Password == "" && s.MailSource == Database && input.Host == s.SMTPHost &&
			input.Port == s.SMTPPort && input.Username == s.SMTPUsername {
			next.SMTPPasswordCiphertext = s.SMTPPasswordCiphertext
		}
		if err := input.validate(input.Password != "" || next.SMTPPasswordCiphertext != ""); err != nil {
			return err
		}
		if input.Password != "" {
			encrypted, err := encrypt(next, input.Password)
			if err != nil {
				return err
			}
			next.SMTPPasswordCiphertext = encrypted
		}
	default:
		return errors.New("未知的 MAIL 配置来源")
	}
	s.MailSource = input.Source
	s.SMTPHost, s.SMTPPort, s.SMTPUsername = next.SMTPHost, next.SMTPPort, next.SMTPUsername
	s.SMTPPasswordCiphertext = next.SMTPPasswordCiphertext
	s.FromName, s.FromAddress = next.FromName, next.FromAddress
	return nil
}

// Resolve picks one complete source, without falling back on decryption or send failure.
func Resolve(s site.Settings) (mail.Mailer, error) {
	m := snapshot(s)
	if m.Source == Database && s.SMTPPasswordCiphertext != "" {
		password, err := decrypt(s)
		if err != nil {
			return mail.Mailer{}, err
		}
		m.Password = password
	}
	if err := m.validate(m.Password != ""); err != nil {
		return mail.Mailer{}, err
	}
	return mail.Mailer{
		From:   mail.From{Address: m.FromAddress, Name: m.FromName},
		Driver: mail.SMTP{Host: m.Host, Port: m.Port, Username: m.Username, Password: m.Password},
	}, nil
}

func Test(s site.Settings, to string) error {
	sender, err := Resolve(s)
	if err != nil {
		return err
	}
	to = strings.TrimSpace(to)
	if !validAddress(to) {
		return errors.New("请输入有效的测试收件地址")
	}
	return sender.Send(mail.Email{
		To: []string{to}, Subject: "Floqex 测试邮件",
		Text: []byte("这是一封来自 Floqex 管理后台的测试邮件，您可以通过当前配置接收邮件。"),
	})
}
