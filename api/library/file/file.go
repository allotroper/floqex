package file

import (
	"path/filepath"
	"strings"
)

func NameWithoutExtension(fileName string) string {
	return strings.TrimSuffix(fileName, filepath.Ext(fileName))
}
