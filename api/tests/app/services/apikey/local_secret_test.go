package apikey_test

import (
	"errors"
	"os"
	"testing"

	"github.com/allotroper/floqex/api/app/services/apikey"
)

func TestAPIKeyLocalSecret(t *testing.T) {
	db := setup(t)
	t.Chdir(t.TempDir())
	t.Setenv("APPENV_API_KEY_ENCRYPTION_KEY", "")
	t.Setenv("API_KEY_ENCRYPTION_KEY", "")
	const file = "storage/keys/api-key.key"
	v, token := issue(t, db)
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("local key file must be private")
	}
	backup, err := os.ReadFile(file)
	if err != nil || len(backup) < 32 {
		t.Fatal("local master key was not created")
	}
	reveal := func() (string, error) {
		return apikey.Reveal(db, "10", "20", v.ID, v.Revision)
	}
	if got, err := reveal(); err != nil || got != token {
		t.Fatal("local key could not open the issued credential", err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if got, err := reveal(); got != "" || !errors.Is(err, apikey.ErrSecretStorage) {
		t.Fatal("missing master key must fail without returning a value")
	}
	if _, err := apikey.Authenticate(db, token, apikey.ScopeRun, "30"); err != nil {
		t.Fatal("existing external auth must not depend on a local file", err)
	}
	in := apikey.Input{Name: "second", AllApps: true, Scopes: []string{apikey.ScopeRead}}
	if _, issued, err := apikey.Create(db, "10", "20", in); issued != "" || !errors.Is(err, apikey.ErrSecretStorage) {
		t.Fatal("missing master key silently replaced during issuance")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("lost local key was replaced")
	}
	t.Setenv("APPENV_API_KEY_ENCRYPTION_KEY", string(backup))
	if got, err := reveal(); err != nil || got != token {
		t.Fatal("restored master key did not recover the original credential", err)
	}
	if keys, err := apikey.List(db, "10", "20"); err != nil || len(keys) != 1 {
		t.Fatal("failed issuance was not rolled back")
	}
}
