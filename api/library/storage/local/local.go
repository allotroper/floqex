package local

import (
	"crypto/md5"
	"encoding/hex"
	"os"
	"path/filepath"
	"github.com/allotroper/floqex/api/library/logger"
)

type Disk struct{}

func (d Disk) Get(fileToGet string) ([]byte, error) {
	file, err := os.ReadFile(fileToGet)
	if err != nil {
		logger.ErrorString("Storage", "Local|Get", err.Error())
		return nil, err
	}
	return file, nil
}

func (d Disk) Put(data []byte, to string) error {
	dir := filepath.Dir(to)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		err := os.MkdirAll(dir, 0755)
		if err != nil {
			return err
		}
	}

	err := os.WriteFile(to, data, 0644)
	if err != nil {
		return err
	}

	return nil
}

func (d Disk) Exists(fileToCheck string) bool {
	if _, err := os.Stat(fileToCheck); os.IsNotExist(err) {
		return false
	}
	return true
}

func (d Disk) Url(to string) string {
	// TODO
	return to
}

func (d Disk) Path(in string) string {
	// TODO
	return in
}

func (d Disk) GetClient() interface{} {
	return nil
}

func (d Disk) Size(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func (d Disk) Hash(path string) string {
	file, err := d.Get(path)
	if err != nil {
		return ""
	}
	hash := md5.Sum(file)
	return hex.EncodeToString(hash[:])
}
