// Package secretkey manages private key files for single-instance deployments.
package secretkey

import (
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
)

// Local reads a key, optionally linking a fully written private file into
// place. Concurrent first saves always read the same winner's key.
func Local(keyFile string, create bool) ([]byte, error) {
	key, err := os.ReadFile(keyFile)
	if !create || !os.IsNotExist(err) {
		return key, err
	}
	dir := filepath.Dir(keyFile)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(dir, ".key-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	var random [32]byte
	rand.Read(random[:])
	_, err = tmp.WriteString(base64.RawStdEncoding.EncodeToString(random[:]))
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if err := os.Link(tmp.Name(), keyFile); err != nil && !os.IsExist(err) {
		return nil, err
	}
	return os.ReadFile(keyFile)
}
