// Package remote connects authorized workers to the dedicated sandbox service.
// The trust roots and endpoint are operator settings, never task parameters.
package remote

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
)

const (
	runPath        = "/v1/python"
	workerIdentity = "spiffe://floqex/harness-worker"
	// Allow for JSON string escaping in transit. The runner separately
	// limits the unescaped code, arguments and combined process output.
	requestLimit  = 4 << 20
	responseLimit = 2 << 20
)

func credentials(caFile, certFile, keyFile string) (*x509.CertPool, tls.Certificate, error) {
	roots := x509.NewCertPool()
	pem, err := os.ReadFile(caFile)
	if err != nil || !roots.AppendCertsFromPEM(pem) {
		return nil, tls.Certificate{}, sandbox.ErrUnavailable
	}
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, tls.Certificate{}, sandbox.ErrUnavailable
	}
	return roots, pair, nil
}

func encode(value any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decode(data []byte, target any) bool {
	if !utf8.Valid(data) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target) == nil && decoder.Decode(new(any)) == io.EOF
}

// Never transmit error strings or use a peer's response body as an error.
func statusFor(err error) int {
	switch {
	case errors.Is(err, sandbox.ErrCleanup):
		return http.StatusConflict
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout
	case errors.Is(err, sandbox.ErrInvalidRequest):
		return http.StatusBadRequest
	case errors.Is(err, sandbox.ErrExecution):
		return http.StatusUnprocessableEntity
	case errors.Is(err, sandbox.ErrOutputLimit):
		return http.StatusInsufficientStorage
	default:
		return http.StatusServiceUnavailable
	}
}

func errorFor(status int) error {
	switch status {
	case http.StatusConflict:
		return sandbox.ErrCleanup
	case http.StatusGatewayTimeout:
		return context.DeadlineExceeded
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		return sandbox.ErrInvalidRequest
	case http.StatusUnprocessableEntity:
		return sandbox.ErrExecution
	case http.StatusInsufficientStorage:
		return sandbox.ErrOutputLimit
	default:
		return sandbox.ErrUnavailable
	}
}
