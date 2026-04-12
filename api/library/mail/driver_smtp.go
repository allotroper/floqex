package mail

import (
	"fmt"
	"net/smtp"
	"crypto/tls"

	"github.com/allotroper/floqex/api/library/logger"

	e "github.com/jordan-wright/email"
)

type SMTP struct{}

func (s *SMTP) Send(email Email, config map[string]string) bool {

	e := e.NewEmail()

	e.From = fmt.Sprintf("%v <%v>", email.From.Name, email.From.Address)
	e.To = email.To
	e.Bcc = email.Bcc
	e.Cc = email.Cc
	e.Subject = email.Subject
	e.Text = email.Text
	e.HTML = email.HTML

	logger.DebugJSON("发送邮件", "发件详情", e)

	addr := fmt.Sprintf("%v:%v", config["host"], config["port"])
	auth := smtp.PlainAuth(
		"",
		config["username"],
		config["password"],
		config["host"],
	)

	var err error
	// 465 通常为隐式 TLS（SMTPS），需要先建立 TLS 再进行 SMTP
	if config["port"] == "465" {
		err = e.SendWithTLS(addr, auth, &tls.Config{
			ServerName: config["host"],
		})
	} else {
		err = e.Send(addr, auth)
	}
	if err != nil {
		logger.ErrorString("发送邮件", "发件出错", err.Error())
		return false
	}

	logger.DebugString("发送邮件", "发件成功", "")
	return true
}
