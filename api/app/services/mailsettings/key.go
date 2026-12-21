package mailsettings

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/secretkey"
	"github.com/allotroper/floqex/api/library/site"
)

const keyFile = "storage/keys/mail.key"

var errKey = errors.New("无法读取邮件密钥，请检查 MAIL_ENCRYPTION_KEY 或 storage/keys/mail.key")

func mailCipher(create bool) (cipher.AEAD, error) {
	key := strings.TrimSpace(config.GetString("MAIL_ENCRYPTION_KEY"))
	if key == "" {
		data, err := secretkey.Local(keyFile, create)
		if err != nil {
			return nil, errKey
		}
		key = strings.TrimSpace(string(data))
	}
	if len(key) < 32 {
		return nil, errors.New("邮件密钥至少需要 32 字节")
	}
	sum := sha256.Sum256([]byte(key))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, errKey
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Bind each encrypted password to the SMTP endpoint and login it was saved for.
func account(s site.Settings) []byte {
	return []byte(fmt.Sprintf("mail:v1:%q:%d:%q", s.SMTPHost, s.SMTPPort, s.SMTPUsername))
}

func encrypt(s site.Settings, password string) (string, error) {
	aead, err := mailCipher(true)
	if err != nil {
		return "", err
	}
	return base64.RawStdEncoding.EncodeToString(aead.Seal(nil, nil, []byte(password), account(s))), nil
}

func decrypt(s site.Settings) (string, error) {
	aead, err := mailCipher(false)
	if err != nil {
		return "", err
	}
	raw, err := base64.RawStdEncoding.DecodeString(s.SMTPPasswordCiphertext)
	if err != nil {
		return "", errKey
	}
	password, err := aead.Open(nil, nil, raw, account(s))
	if err != nil {
		return "", errKey
	}
	return string(password), nil
}
