package remote

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
)

type ServerConfig struct {
	ClientCAFile  string
	CertFile      string
	KeyFile       string
	MaxConcurrent int
}

// NewServer requires a private client CA and a worker URI SAN. Cancel ctx
// before shutdown so that in-flight runners terminate and perform cleanup.
func NewServer(ctx context.Context, runner sandbox.Runner, cfg ServerConfig) (*http.Server, error) {
	if runner == nil || cfg.MaxConcurrent < 1 || cfg.MaxConcurrent > 32 {
		return nil, sandbox.ErrUnavailable
	}
	roots, pair, err := credentials(cfg.ClientCAFile, cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return nil, err
	}
	return &http.Server{
		BaseContext: func(net.Listener) context.Context { return ctx },
		Handler:     &handler{runner: runner, slots: make(chan struct{}, cfg.MaxConcurrent)},
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13,
			Certificates: []tls.Certificate{pair}, ClientCAs: roots, ClientAuth: tls.RequireAndVerifyClientCert,
			VerifyConnection: verifyWorker, SessionTicketsDisabled: true,
		},
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 335 * time.Second,
		IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16 << 10,
		ErrorLog: log.New(io.Discard, "", 0),
	}, nil
}

func verifyWorker(state tls.ConnectionState) error {
	if state.Version != tls.VersionTLS13 || len(state.VerifiedChains) == 0 || len(state.VerifiedChains[0]) == 0 {
		return sandbox.ErrUnavailable
	}
	uris := state.VerifiedChains[0][0].URIs
	if len(uris) != 1 || uris[0].String() != workerIdentity {
		return sandbox.ErrUnavailable
	}
	return nil
}

type handler struct {
	runner   sandbox.Runner
	slots    chan struct{}
	disabled atomic.Bool
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.TLS == nil || verifyWorker(*r.TLS) != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.RequestURI != runPath || r.Method != http.MethodPost {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Content-Encoding") != "" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	if h.disabled.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, requestLimit))
	if err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		return
	}
	var q sandbox.Request
	if !decode(data, &q) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	q, err = q.Validated()
	if err != nil {
		w.WriteHeader(statusFor(err))
		return
	}
	if h.disabled.Load() || r.Context().Err() != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), q.Timeout)
	defer cancel()
	res, err := h.runner.Run(ctx, q)
	if errors.Is(err, sandbox.ErrCleanup) {
		// An operator must investigate the node before restarting it.
		h.disabled.Store(true)
	}
	if err != nil {
		w.WriteHeader(statusFor(err))
		return
	}
	if ctx.Err() != nil {
		w.WriteHeader(statusFor(ctx.Err()))
		return
	}
	out, err := encode(res)
	if err != nil || len(res.ResultJSON) == 0 {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	if len(out) > responseLimit {
		w.WriteHeader(http.StatusInsufficientStorage)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}
