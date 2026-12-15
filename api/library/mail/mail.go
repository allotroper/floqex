package mail

import "errors"

var ErrSend = errors.New("邮件发送失败，请检查 SMTP 配置")

type From struct {
	Address string
	Name    string
}

type Email struct {
	From    From
	To      []string
	Bcc     []string
	Cc      []string
	Subject string
	Text    []byte
	HTML    []byte
}

// Each sender holds one snapshot. Do not mix SMTP credentials and From fields
// from different sources or carry a previous request's credentials forward.
type Mailer struct {
	From   From
	Driver Driver
}

func (mailer Mailer) Send(email Email) error {
	email.From = mailer.From
	if err := mailer.Driver.Send(email); err != nil {
		// SMTP replies can contain arbitrary text, including echoed input.
		return ErrSend
	}
	return nil
}
