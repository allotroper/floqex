package hash

import (
	"crypto/sha256"
	"encoding/hex"
)

func TextHash(text string) string {
	hashText := text + "END"
	hash := sha256.Sum256([]byte(hashText))
	return hex.EncodeToString(hash[:])
}
