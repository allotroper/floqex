package mailsettings_test

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/allotroper/floqex/api/app/services/mailsettings"
	_ "github.com/allotroper/floqex/api/config"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/mail"
	"github.com/allotroper/floqex/api/library/site"
)

func isolatedMail(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	for _, key := range []string{"MAIL_HOST", "MAIL_PORT", "MAIL_USERNAME", "MAIL_PASSWORD", "MAIL_FROM_ADDRESS", "MAIL_FROM_NAME", "MAIL_ENCRYPTION_KEY"} {
		t.Setenv(key, "")
		t.Setenv("APPENV_"+key, "")
	}
	config.InitConfig("")
}

func TestSourceSwitches(t *testing.T) {
	isolatedMail(t)
	settings := site.Settings{MailSource: mailsettings.Environment, RegistrationEnabled: true}
	if _, err := mailsettings.Resolve(settings); !errors.Is(err, mailsettings.ErrNotConfigured) {
		t.Fatalf("empty environment: %v", err)
	}
	t.Setenv("MAIL_HOST", "old.example.org")
	t.Setenv("MAIL_PORT", "587")
	t.Setenv("MAIL_USERNAME", "env-user")
	t.Setenv("MAIL_PASSWORD", "env-password")
	t.Setenv("MAIL_FROM_ADDRESS", "old@example.org")
	t.Setenv("MAIL_FROM_NAME", "Environment")
	config.InitConfig("")
	check := func(host, password, from string) {
		t.Helper()
		sender, err := mailsettings.Resolve(settings)
		if err != nil {
			t.Fatal(err)
		}
		smtp := sender.Driver.(mail.SMTP)
		if smtp.Host != host || smtp.Password != password || sender.From.Address != from {
			t.Fatal("mixed mail settings from different sources")
		}
		public, err := json.Marshal(mailsettings.Public(settings))
		if err != nil || strings.Contains(string(public), password) ||
			strings.Contains(string(public), `"password":`) ||
			!strings.Contains(string(public), `"password_set":true`) {
			t.Fatal("public settings must expose only the password_set flag")
		}
	}
	check("old.example.org", "env-password", "old@example.org")
	input := mailsettings.Input{Source: mailsettings.Database, Host: "new.example.org", Port: 587, Username: "new-user", FromAddress: "new@example.org"}
	if mailsettings.Apply(&settings, input) == nil {
		t.Fatal("must not reuse environment password")
	}
	input.Password = "database-password"
	if err := mailsettings.Apply(&settings, input); err != nil {
		t.Fatal(err)
	}
	check(input.Host, input.Password, input.FromAddress)
	ciphertext := settings.SMTPPasswordCiphertext
	if ciphertext == "" || strings.Contains(ciphertext, input.Password) {
		t.Fatal("password was not encrypted")
	}
	input.Password, input.FromName = "", "Changed name"
	if err := mailsettings.Apply(&settings, input); err != nil || settings.SMTPPasswordCiphertext != ciphertext {
		t.Fatal("editing sender name should retain the same encrypted password")
	}
	for _, field := range []string{"host", "port", "username"} {
		next := input
		switch field {
		case "host":
			next.Host = "another.example.org"
		case "port":
			next.Port++
		case "username":
			next.Username = "another-user"
		}
		if mailsettings.Apply(&settings, next) == nil {
			t.Fatalf("reused password after changing %s", field)
		}
	}
	check(input.Host, "database-password", input.FromAddress)
	if err := mailsettings.Apply(&settings, mailsettings.Input{Source: mailsettings.Disabled}); err != nil {
		t.Fatal(err)
	}
	if err := mailsettings.Test(settings, "test@example.org"); !errors.Is(err, mailsettings.ErrNotConfigured) ||
		settings.SMTPPasswordCiphertext != "" || settings.SMTPHost != "" || !settings.RegistrationEnabled {
		t.Fatal("clearing mail must disable it and preserve unrelated settings")
	}
	if err := mailsettings.Apply(&settings, mailsettings.Input{Source: mailsettings.Environment}); err != nil {
		t.Fatal(err)
	}
	check("old.example.org", "env-password", "old@example.org")
}

func TestKeyPersistenceAndConcurrentFirstSave(t *testing.T) {
	isolatedMail(t)
	input := mailsettings.Input{Source: mailsettings.Database, Host: "smtp.example.org", Port: 465, Username: "mailer", Password: "private-password", FromAddress: "m@example.org"}
	var results [8]site.Settings
	var group sync.WaitGroup
	for i := range results {
		group.Go(func() {
			if err := mailsettings.Apply(&results[i], input); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	for _, settings := range results {
		if _, err := mailsettings.Resolve(settings); err != nil {
			t.Fatal(err)
		}
	}
	if results[0].SMTPPasswordCiphertext == results[1].SMTPPasswordCiphertext {
		t.Fatal("identical ciphertext across saves")
	}
	const keyFile = "storage/keys/mail.key"
	if info, err := os.Stat(keyFile); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("local key must be private")
	}
	backup, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(keyFile); err != nil {
		t.Fatal(err)
	}
	_, missingKey := mailsettings.Resolve(results[0])
	if missingKey == nil || !strings.Contains(missingKey.Error(), "MAIL_ENCRYPTION_KEY") {
		t.Fatal("missing key must fail without overwriting the encrypted password")
	}
	if _, err := os.Stat(keyFile); !os.IsNotExist(err) {
		t.Fatal("unexpected key regeneration")
	}
	t.Setenv("MAIL_ENCRYPTION_KEY", string(backup))
	if _, err := mailsettings.Resolve(results[0]); err != nil {
		t.Fatal(err)
	}
	results[0].SMTPHost = "other.example.org"
	if _, err := mailsettings.Resolve(results[0]); !errors.Is(err, missingKey) {
		t.Fatal("encrypted credential should be bound to the original SMTP endpoint")
	}
}
