package apikey

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/secretkey"
	"gorm.io/gorm"
)

const secretKeyFile = "storage/keys/api-key.key"

// Only the first issuance can initialize local storage. Never silently replace
// a lost master key while the database still contains encrypted credentials.
func secretCipher(issuing *gorm.DB) (cipher.AEAD, error) {
	key := strings.TrimSpace(config.GetString("API_KEY_ENCRYPTION_KEY"))
	if key == "" {
		data, err := secretkey.Local(secretKeyFile, false)
		if os.IsNotExist(err) && issuing != nil {
			var count int64
			if err := issuing.Model(&model.Key{}).Where("secret_ciphertext IS NOT NULL AND secret_ciphertext <> ''").Limit(1).Count(&count).Error; err != nil {
				return nil, ErrSecretStorage
			}
			data, err = secretkey.Local(secretKeyFile, count == 0)
		}
		if err != nil {
			return nil, ErrSecretStorage
		}
		key = strings.TrimSpace(string(data))
	}
	if len(key) < 32 {
		return nil, ErrSecretStorage
	}
	sum := sha256.Sum256([]byte("floqex:api-key:v1:" + key))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, ErrSecretStorage
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Names, permissions, enabled state and revisions are intentionally editable.
func secretBinding(key model.Key) []byte {
	return []byte(fmt.Sprintf("api-key:v1:%s:%s:%s:%s:%d:%s",
		key.WorkspaceID, key.ID, key.IssuerID, key.MembershipID, key.SessionVersion, key.Digest))
}

func sealSecret(db *gorm.DB, key model.Key, token string) (string, error) {
	aead, err := secretCipher(db)
	if err != nil {
		return "", ErrSecretStorage
	}
	data := aead.Seal(nil, nil, []byte(token), secretBinding(key))
	return "v1:" + base64.RawStdEncoding.EncodeToString(data), nil
}

func openSecret(key model.Key) (string, error) {
	if key.SecretCiphertext == "" {
		return "", ErrSecretUnavailable
	}
	encoded, ok := strings.CutPrefix(key.SecretCiphertext, "v1:")
	if !ok {
		return "", ErrSecretStorage
	}
	aead, err := secretCipher(nil)
	if err != nil {
		return "", ErrSecretStorage
	}
	size := len(prefix) + base64.RawURLEncoding.EncodedLen(secretBytes)
	if len(encoded) != base64.RawStdEncoding.EncodedLen(size+aead.Overhead()) {
		return "", ErrSecretStorage
	}
	raw, err := base64.RawStdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return "", ErrSecretStorage
	}
	plain, err := aead.Open(nil, nil, raw, secretBinding(key))
	if err != nil || len(plain) != size || digest(string(plain)) != key.Digest {
		return "", ErrSecretStorage
	}
	return string(plain), nil
}
