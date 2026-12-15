package verify_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/services/mailsettings"
	"github.com/allotroper/floqex/api/library/mail"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/allotroper/floqex/api/library/verify"
	"github.com/allotroper/floqex/api/tests/internal/smtptest"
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

func TestEmailDelivery(t *testing.T) {
	store := &memoryStore{}
	code := &verify.Code{Store: store}
	signup := verify.EmailChallenge{Email: "signup@testing.com", Purpose: verify.Signup}
	if err := code.SendEmailFor(signup, site.Settings{MailSource: mailsettings.Disabled}); !errors.Is(err, mailsettings.ErrNotConfigured) || store.writes != 0 {
		t.Fatal("missing MAIL must fail before storing a code, including debug addresses")
	}
	settings := site.Settings{
		MailSource: mailsettings.Database, SMTPHost: "127.0.0.1", SMTPPort: smtptest.Reject(t),
		FromAddress: "team@example.org", FromName: "Example",
	}
	if err := code.SendEmailFor(signup, settings); !errors.Is(err, mail.ErrSend) || strings.Contains(err.Error(), "sensitive SMTP reply") || store.writes != 0 {
		t.Fatal("failed delivery stored a code or exposed raw SMTP errors")
	}
	smtp := smtptest.Capture(t)
	settings.SMTPPort = smtp.Port
	send := func(challenge verify.EmailChallenge) {
		t.Helper()
		if err := code.SendEmailFor(challenge, settings); err != nil {
			t.Fatal(err)
		}
		_, body := smtp.Receive(t)
		if !regexp.MustCompile(`^[0-9]{6}$`).MatchString(store.code) ||
			!strings.Contains(string(body), store.code) ||
			!strings.Contains(string(body), "15 分钟") || store.ttl != 15*time.Minute {
			t.Fatal("delivered code, code storage and expiration must agree")
		}
	}
	send(signup)
	send(signup)
	if store.writes != 2 {
		t.Fatal("resend must replace the code")
	}
	if code.VerifyEmail(verify.EmailChallenge{Email: signup.Email, Purpose: verify.ChangeEmail, UserID: "7"}, store.code) {
		t.Fatal("signup code accepted for change_email")
	}
	correct := store.code
	if !code.VerifyEmail(signup, correct) || code.VerifyEmail(signup, correct) {
		t.Fatal("email code must be single-use")
	}
	reset := verify.EmailChallenge{Email: signup.Email, Purpose: verify.ResetPassword, UserID: "7", SessionVersion: 3}
	send(reset)
	store.code = "000123" // Keep the real reset key but force leading zeroes.
	another := reset
	another.SessionVersion++
	if code.VerifyEmail(another, "000123") || code.VerifyEmail(reset, "123") || !code.VerifyEmail(reset, "000123") {
		t.Fatal("account version and leading zeroes must match")
	}
}
