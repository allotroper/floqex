package local

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/allotroper/floqex/microservice/config"
)

type Disk struct{}

func localBase() string {
	return config.LoadStorage().LocalPath
}

func (d Disk) Get(fileToGet string) ([]byte, error) {
	return os.ReadFile(filepath.Join(localBase(), fileToGet))
}

func (d Disk) Put(data []byte, to string) error {
	to = filepath.Join(localBase(), to)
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
	fileToCheck = filepath.Join(localBase(), fileToCheck)
	if _, err := os.Stat(fileToCheck); os.IsNotExist(err) {
		return false
	}
	return true
}
func (d Disk) Delete(fileToDelete string) error {
	fileToDelete = filepath.Join(localBase(), fileToDelete)
	return os.Remove(fileToDelete)
}

func (d Disk) Url(to string) string {
	// TODO
	return to
}

func (d Disk) Path(in string) string {
	return strings.TrimPrefix(in, localBase())
}
