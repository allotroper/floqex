package verify

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/services/mailsettings"
	"github.com/allotroper/floqex/api/library/mail"
	"github.com/allotroper/floqex/api/library/site"
)

type memoryStore struct {
	key, code string
	ttl       time.Duration
	writes    int
}

func (s *memoryStore) Set(key, value string, ttl time.Duration) bool {
	s.key, s.code, s.ttl = key, value, ttl
	s.writes++
	return true
}

func (s *memoryStore) Verify(key, answer string, clear bool) bool {
	if s.key != key || s.code != answer {
		return false
	}
	if clear {
		s.code = ""
	}
	return true
}

type mailbox struct {
	msg  mail.Email
	fail bool
}

func (m *mailbox) Send(email mail.Email) error {
	if m.fail {
		return errors.New("sensitive SMTP reply")
	}
	m.msg = email
	return nil
}

func TestEmailDelivery(t *testing.T) {
	store := &memoryStore{}
	code := &Code{Store: store}
	signup := EmailChallenge{Email: "signup@testing.com", Purpose: Signup}
	if err := code.SendEmailFor(signup, site.Settings{MailSource: mailsettings.Disabled}); !errors.Is(err, mailsettings.ErrNotConfigured) || store.writes != 0 {
		t.Fatal("missing MAIL must fail before storing a code, including debug addresses")
	}
	box := &mailbox{fail: true}
	sender := mail.Mailer{Driver: box, From: mail.From{Name: "Example", Address: "team@example.org"}}
	if err := code.send(signup, sender); !errors.Is(err, mail.ErrSend) || store.writes != 0 {
		t.Fatal("failed delivery stored a code or exposed raw SMTP errors")
	}
	box.fail = false
	if err := code.send(signup, sender); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9]{6}$`).MatchString(store.code) ||
		!strings.Contains(string(box.msg.HTML), store.code) ||
		!strings.Contains(string(box.msg.HTML), "15 分钟") || store.ttl != 15*time.Minute {
		t.Fatal("delivered code, code storage and expiration must agree")
	}
	if err := code.send(signup, sender); err != nil || store.writes != 2 {
		t.Fatal("resend must replace the code")
	}
	if code.VerifyEmail(EmailChallenge{Email: signup.Email, Purpose: ChangeEmail, UserID: "7"}, store.code) {
		t.Fatal("signup code accepted for change_email")
	}
	correct := store.code
	if !code.VerifyEmail(signup, correct) || code.VerifyEmail(signup, correct) {
		t.Fatal("email code must be single-use")
	}
	reset := EmailChallenge{Email: signup.Email, Purpose: ResetPassword, UserID: "7", SessionVersion: 3}
	store.Set(reset.key(), "000123", time.Minute)
	another := reset
	another.SessionVersion++
	if code.VerifyEmail(another, "000123") || code.VerifyEmail(reset, "123") || !code.VerifyEmail(reset, "000123") {
		t.Fatal("account version and leading zeroes must match")
	}
}
