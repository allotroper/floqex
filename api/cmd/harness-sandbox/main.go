// Command harness-sandbox belongs on a dedicated execution node. It does
// not initialize the Floqex API, storage clients, database or message broker.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"github.com/allotroper/floqex/api/library/deepcore/sandbox/remote"
)

func main() {
	var local sandbox.Config
	var cfg remote.ServerConfig
	addr := flag.String("listen", "127.0.0.1:9443", "HTTPS listen address")
	flag.StringVar(&cfg.ClientCAFile, "client-ca", "", "dedicated worker CA PEM")
	flag.StringVar(&cfg.CertFile, "cert", "", "server certificate PEM")
	flag.StringVar(&cfg.KeyFile, "key", "", "server private key PEM")
	flag.IntVar(&cfg.MaxConcurrent, "max-concurrent", 2, "maximum simultaneous requests (1-32)")
	flag.BoolVar(&local.Enabled, "enable-runsc", false, "enable the dedicated runsc execution node")
	flag.StringVar(&local.DockerPath, "docker", "", "absolute path to the trusted Docker CLI")
	flag.StringVar(&local.Image, "image", "", "local Python image pinned by SHA256 digest")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected positional arguments")
	}
	if err := serve(*addr, local, cfg); err != nil {
		log.Fatal("sandbox service unavailable")
	}
}

func serve(addr string, local sandbox.Config, cfg remote.ServerConfig) error {
	if runtime.GOOS != "linux" || addr == "" {
		return sandbox.ErrUnavailable
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runner, err := sandbox.NewRunsc(local)
	if err != nil {
		return err
	}
	srv, err := remote.NewServer(ctx, runner, cfg)
	if err != nil {
		return err
	}
	srv.Addr = addr
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServeTLS("", "") }()
	select {
	case err = <-done:
		stop()
	case <-ctx.Done():
	}
	// The canceled base context stops active scripts. Allow independent
	// container cleanup to finish before closing any remaining connections.
	grace, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if shutdownErr := srv.Shutdown(grace); shutdownErr != nil {
		_ = srv.Close()
		return shutdownErr
	}
	if err == nil {
		err = <-done
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
