package apikey_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/services/apikey"
)

func TestAPIKeyReveal(t *testing.T) {
	db := setup(t)
	view, token := issue(t, db)
	var row model.Key
	if err := db.Take(&row).Error; err != nil || row.SecretCiphertext == "" || strings.Contains(row.SecretCiphertext, token) ||
		!view.HasSecret || !view.CanReveal || view.MaskedKey != token[:12]+"…" || row.MaskedKey != view.MaskedKey {
		t.Fatal("invalid stored credential or issuer view", err)
	}
	check := func(workspace, user, id string, revision int64, want error) {
		t.Helper()
		secret, err := apikey.Reveal(db, workspace, user, id, revision)
		if !errors.Is(err, want) || want == nil && secret != token || want != nil && secret != "" {
			t.Fatalf("unexpected reveal result for user %s: got error %v, want %v", user, err, want)
		}
	}
	check("10", "20", view.ID, 1, nil)
	check("10", "20", view.ID, 0, apikey.ErrInvalid)
	for _, user := range []string{"21", "22", "23"} {
		check("10", user, view.ID, 1, apikey.ErrDenied)
	}
	check("11", "23", view.ID, 1, apikey.ErrNotFound)
	for _, user := range []string{"20", "21"} {
		keys, err := apikey.List(db, "10", user)
		if err != nil || len(keys) != 1 || !keys[0].HasSecret || keys[0].CanReveal != (user == "20") ||
			keys[0].LastUsedAt != nil || keys[0].Revision != 1 {
			t.Fatal("incorrect viewer permissions or reveal changed usage", err)
		}
		raw, err := json.Marshal([]any{row, view, keys})
		if err != nil || strings.Contains(string(raw), token) || strings.Contains(string(raw), row.Digest) ||
			strings.Contains(string(raw), row.SecretCiphertext) {
			t.Fatal("credential material disclosed by serialization")
		}
	}

	t.Run("changed encryption key", func(t *testing.T) {
		t.Setenv("APPENV_API_KEY_ENCRYPTION_KEY", strings.Repeat("y", 32))
		if secret, err := apikey.Reveal(db, "10", "20", view.ID, 1); !errors.Is(err, apikey.ErrSecretStorage) || secret != "" {
			t.Fatal("opening with another encryption key did not fail safely", err)
		}
		if _, err := apikey.Authenticate(db, token, apikey.ScopeRun, "30"); err != nil {
			t.Fatal("digest authentication depended on encryption key", err)
		}
		t.Setenv("APPENV_API_KEY_ENCRYPTION_KEY", "too short")
		in := apikey.Input{Name: "bad config", Scopes: view.Scopes, AppIDs: view.AppIDs}
		if v, secret, err := apikey.Create(db, "10", "20", in); !errors.Is(err, apikey.ErrSecretStorage) || secret != "" || v.ID != "" {
			t.Fatal("failed encryption returned a credential", err)
		}
		if keys, err := apikey.List(db, "10", "20"); err != nil || len(keys) != 1 {
			t.Fatal("failed encryption persisted a key", err)
		}
	})
	check("10", "20", view.ID, 1, nil)

	// Move the credential and digest together. The ciphertext must still be bound to its row.
	exec(t, db, "UPDATE api_keys SET id=42")
	check("10", "20", "42", 1, apikey.ErrSecretStorage)
	if err := db.Exec("UPDATE api_keys SET id=? WHERE id=42", view.ID).Error; err != nil {
		t.Fatal(err)
	}
	corrupt := []byte(row.SecretCiphertext)
	middle := len(corrupt) / 2
	if corrupt[middle] == 'A' {
		corrupt[middle] = 'B'
	} else {
		corrupt[middle] = 'A'
	}
	for _, value := range []string{string(corrupt), "invalid"} {
		if err := db.Exec("UPDATE api_keys SET secret_ciphertext=? WHERE id=?", value, view.ID).Error; err != nil {
			t.Fatal(err)
		}
		check("10", "20", view.ID, 1, apikey.ErrSecretStorage)
		check("10", "21", view.ID, 1, apikey.ErrDenied)
	}
	if err := db.Exec("UPDATE api_keys SET secret_ciphertext=? WHERE id=?", row.SecretCiphertext, view.ID).Error; err != nil {
		t.Fatal(err)
	}

	enabled := false
	updated, err := apikey.Update(db, "10", "21", view.ID, apikey.Input{
		Name: "renamed", AllApps: true, Scopes: []string{apikey.ScopeRead}, Revision: view.Revision, Enabled: &enabled,
	})
	if err != nil || updated.CanReveal || !updated.HasSecret || updated.Enabled || updated.Revision != 2 {
		t.Fatal("edit transferred ownership or removed the stored secret", err)
	}
	check("10", "20", view.ID, 1, apikey.ErrConflict)
	check("10", "20", view.ID, 2, nil)
	check("10", "21", view.ID, 2, apikey.ErrDenied)
	if err := apikey.Revoke(db, "10", "21", view.ID, 2); err != nil {
		t.Fatal(err)
	}
	check("10", "20", view.ID, 2, apikey.ErrNotFound)

	// A workspace owner cannot reveal a key issued by a different administrator.
	managerKey, value, err := apikey.Create(db, "10", "21", apikey.Input{Name: "manager", Scopes: view.Scopes, AppIDs: view.AppIDs})
	if err != nil || !managerKey.CanReveal || value == "" {
		t.Fatal("manager could not issue a recoverable key", err)
	}
	check("10", "20", managerKey.ID, 1, apikey.ErrDenied)
	if secret, err := apikey.Reveal(db, "10", "21", managerKey.ID, 1); err != nil || secret != value {
		t.Fatal("manager could not reveal own key", err)
	}
}

func TestAPIKeySecretUpgrade(t *testing.T) {
	const name = "2026_12_21_000004_add_api_key_ciphertext"
	db := setup(t)
	view, token := issue(t, db)
	exec(t, db, "ALTER TABLE api_keys DROP COLUMN secret_ciphertext")
	mask := token[:8] + "••••" + token[len(token)-4:]
	if err := db.Exec("UPDATE api_keys SET masked_key=?, revision=7, last_used_at=CURRENT_TIMESTAMP", mask).Error; err != nil {
		t.Fatal(err)
	}
	var before, after model.Key
	if err := db.Take(&before).Error; err != nil {
		t.Fatal(err)
	}
	replayKeyMigration(t, db, name)
	if err := db.Where("secret_ciphertext IS NULL").Take(&after).Error; err != nil || !reflect.DeepEqual(before, after) ||
		!db.Migrator().HasIndex(&model.Key{}, "ux_api_keys_digest") {
		t.Fatal("migration changed a legacy key, grant, usage or digest index", err)
	}
	keys, err := apikey.List(db, "10", "20")
	if err != nil || len(keys) != 1 || keys[0].HasSecret || keys[0].CanReveal || keys[0].MaskedKey != token[:8]+"…" {
		t.Fatal("invalid legacy key projection", err)
	}
	if secret, err := apikey.Reveal(db, "10", "20", view.ID, 7); !errors.Is(err, apikey.ErrSecretUnavailable) || secret != "" {
		t.Fatal("legacy key should have no retrievable value", err)
	}
	if p, err := apikey.Authenticate(db, token, apikey.ScopeRun, "30"); err != nil || p.KeyID != view.ID {
		t.Fatal("legacy key stopped working", err)
	}
	fresh, value := issue(t, db)
	replayKeyMigration(t, db, name)
	if secret, err := apikey.Reveal(db, "10", "20", fresh.ID, 1); err != nil || secret != value {
		t.Fatal("reapplying migration erased a stored key", err)
	}
}
