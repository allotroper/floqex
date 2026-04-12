package helpers

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/h2non/filetype"
	"io"
	"io/ioutil"
	mathrand "math/rand"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/allotroper/floqex/microservice/app/define"
	"github.com/allotroper/floqex/microservice/config"
)

func MicrosecondsStr(elapsed time.Duration) string {
	return fmt.Sprintf("%.3fms", float64(elapsed.Nanoseconds())/1e6)
}

func ToValidJSON(data any) any {
	if data == nil {
		return nil
	}
	t := reflect.TypeOf(data).Kind()
	switch t {
	case reflect.Array:
	case reflect.Slice:
		if arr, ok := data.([]any); ok {
			for i, val := range arr {
				arr[i] = ToValidJSON(val)
			}
			return arr
		}
	case reflect.Map:
		if m, ok := data.(map[any]any); ok {
			ret := map[string]any{}
			for k, v := range m {
				ret[fmt.Sprint(k)] = ToValidJSON(v)
			}
			return ret
		}
	default:
	}
	return data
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

func FileToMd5(object io.Reader) string {
	data, _ := ioutil.ReadAll(object)
	hash := md5.Sum(data)
	return hex.EncodeToString(hash[:])
}

func FileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func Request(path string, method string, params map[string]string, data map[string]interface{}) (response define.Response, err error) {
	var req *http.Request

	// 处理 URL 参数
	if len(params) > 0 {
		queryParams := url.Values{}
		for key, value := range params {
			queryParams.Set(key, value)
		}
		path = path + "?" + queryParams.Encode()
	}

	if method == define.RequestPost {
		jsonBody, _ := json.Marshal(data)
		req, err = http.NewRequest(http.MethodPost, path, strings.NewReader(string(jsonBody)))
	} else if method == define.RequestGet {
		req, err = http.NewRequest(http.MethodGet, path, nil)
	} else {
		fmt.Printf("Unsupported HTTP method: %s\n", method)
		return response, err
	}

	if err != nil {
		fmt.Printf("Failed to create request: %v", err)
		return response, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connection", "close")

	var resp *http.Response
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		fmt.Printf("Request error: %v", err)
		return response, err
	}
	defer resp.Body.Close()

	var body []byte
	body, err = ioutil.ReadAll(resp.Body)
	if err != nil {
		fmt.Println("Failed to read response:", err)
		return response, err
	}
	if config.LoadApp().Env == "debug" {
		fmt.Println("Request params:", params)
		fmt.Println("Request body:", data)
		fmt.Println("Response body:", string(body))
	}

	if resp.StatusCode != http.StatusOK || resp.Body == nil {
		errStr := fmt.Sprintf("Request failed with status code: %v \n", resp.StatusCode)
		err = errors.New(errStr)
		return response, err
	}

	_ = json.Unmarshal(body, &response)

	return response, nil
}

func Retry(maxRetries int, retryInterval time.Duration, totalDuration time.Duration, operation func() error) error {
	startTime := time.Now()
	endTime := startTime.Add(totalDuration)

	var err error

	for retries := 0; retries <= maxRetries; retries++ {
		err = operation()
		if err == nil {
			break
		}

		if time.Now().After(endTime) {
			break
		}

		time.Sleep(retryInterval)
	}

	return err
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

func GetPrefixLastContentMatch(prefix string, str string) (result string) {
	index := strings.LastIndex(str, prefix)

	if index != -1 {
		result = str[index+len(prefix):]

		// Trim leading and trailing spaces
		return strings.TrimSpace(result)
	}
	return ""
}

func ResponseGetLastLine(response string) string {
	lines := strings.Split(response, "\n")
	return lines[len(lines)-1]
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
