package helpers

import (
	"crypto/rand"
	"fmt"
	"github.com/h2non/filetype"
	"io"
	mathrand "math/rand"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"
)

func Empty(val interface{}) bool {
	if val == nil {
		return true
	}
	v := reflect.ValueOf(val)
	switch v.Kind() {
	case reflect.String, reflect.Array:
		return v.Len() == 0
	case reflect.Map, reflect.Slice:
		return v.Len() == 0 || v.IsNil()
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Interface, reflect.Ptr:
		return v.IsNil()
	}
	return reflect.DeepEqual(val, reflect.Zero(v.Type()).Interface())
}

// MicrosecondsStr 将 time.Duration 类型（nano seconds 为单位）
// 输出为小数点后 3 位的 ms （microsecond 毫秒，千分之一秒）
func MicrosecondsStr(elapsed time.Duration) string {
	return fmt.Sprintf("%.3fms", float64(elapsed.Nanoseconds())/1e6)
}

func RandomNumber(length int) string {
	table := [...]byte{'1', '2', '3', '4', '5', '6', '7', '8', '9', '0'}
	b := make([]byte, length)
	n, err := io.ReadAtLeast(rand.Reader, b, length)
	if n != length {
		panic(err)
	}
	for i := 0; i < len(b); i++ {
		b[i] = table[int(b[i])%len(table)]
	}
	return string(b)
}

func FirstElement(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return ""
}

func RandomString(length int) string {
	mathrand.Seed(time.Now().UnixNano())
	chars := []rune("ABCDEFGHIJKLMNOPQRSTUVWXYZ" +
		"abcdefghijklmnopqrstuvwxyz" +
		"0123456789")
	var b strings.Builder
	for i := 0; i < length; i++ {
		b.WriteRune(chars[mathrand.Intn(len(chars))])
	}
	return b.String()
}

func GetFileContentType(file interface {
	io.Reader
	Seek(offset int64, whence int) (int64, error)
}) (string, string, error) {
	_, err := file.Seek(0, io.SeekStart)
	if err != nil {
		return "", "", err
	}

	buffer := make([]byte, 5120)
	_, err = file.Read(buffer)
	if err != nil {
		return "", "", err
	}

	kind, err := filetype.Get(buffer)

	if err != nil || kind.MIME.Value == "" {
		m := http.DetectContentType(buffer)

		if m != "" {
			if m == "application/octet-stream" {
				return "text/plain", "txt", nil
			}

			exts, err := mime.ExtensionsByType(m)
			if err != nil {
				return "", "", err
			}

			if len(exts) == 0 {
				return m, "", nil
			}
			return m, exts[0], nil
		}

		return "", "", err
	}

	return kind.MIME.Value, kind.Extension, nil
}

func Pluck(data interface{}, fieldName string) ([]string, error) {
	var results []string
	v := reflect.ValueOf(data)

	f := func(value reflect.Value) {
		if value.Kind() == reflect.Struct {
			field := value.FieldByName(fieldName)
			if field.IsValid() && field.Kind() == reflect.String {
				results = append(results, field.String())
			}
		}
	}

	switch v.Kind() {
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			item := v.Index(i)
			f(item)
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			value := v.MapIndex(key)
			f(value)
		}
	default:
		return nil, fmt.Errorf("unsupported type: %s", v.Kind())
	}

	return results, nil
}

func FlatMap[In any, Out any](arr []In, fn func(In) []Out) []Out {
	var out []Out
	for _, elem := range arr {
		out = append(out, fn(elem)...)
	}
	return out
}

func MergeMaps(m1, m2 map[string][]string) {
	for key, values := range m2 {
		if existing, ok := m1[key]; ok {
			m1[key] = append(existing, values...)
		} else {
			m1[key] = values
		}
	}
}

func StringArraysEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}

	sort.Strings(a)
	sort.Strings(b)

	for i, v := range a {
		if v != b[i] {
			return false
		}
	}
	return true
}

func InArray(array []string, value interface{}) bool {
	for _, item := range array {
		if item == value {
			return true
		}
	}
	return false
}

func PathExpandUser(filePath string) (string, error) {
	if strings.HasPrefix(filePath, "~") {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(homeDir, filePath[1:]), nil
	}
	return filePath, nil
}
