package mcpclient

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"strings"
)

func (c *Client) aead() (cipher.AEAD, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(c.key)
	if err != nil || len(key) != 32 || base64.StdEncoding.EncodeToString(key) != c.key {
		return nil, ErrDisabled
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrDisabled
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Seal requires a caller-generated binding for the workspace, connection,
// owner and endpoint. A missing master key never creates a replacement key.
func (c *Client) Seal(plaintext, aad string) (string, error) {
	if aad == "" || !visibleASCII(plaintext, 4096) {
		return "", ErrCredential
	}
	a, err := c.aead()
	if err != nil {
		return "", err
	}
	sealed := a.Seal(nil, nil, []byte(plaintext), []byte("floqex:mcp:v1:"+aad))
	return "v1:" + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (c *Client) Open(ciphertext, aad string) (string, error) {
	encoded, ok := strings.CutPrefix(ciphertext, "v1:")
	if !ok || aad == "" || len(encoded) > 5600 || strings.ContainsAny(encoded, "\r\n") {
		return "", ErrCredential
	}
	a, err := c.aead()
	if err != nil {
		return "", err
	}
	raw, err := base64.RawStdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) < a.Overhead() {
		return "", ErrCredential
	}
	plain, err := a.Open(nil, nil, raw, []byte("floqex:mcp:v1:"+aad))
	if err != nil || !visibleASCII(string(plain), 4096) {
		return "", ErrCredential
	}
	return string(plain), nil
}
