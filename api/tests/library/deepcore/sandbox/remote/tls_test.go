package remote_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"github.com/allotroper/floqex/api/library/deepcore/sandbox/remote"
)

const workerURI = "spiffe://floqex/harness-worker"

type issuer struct {
	root   *x509.Certificate
	key    ed25519.PrivateKey
	caFile string
}

type pair struct{ cert, key string }

func save(t *testing.T, kind string, der []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func template(t *testing.T) *x509.Certificate {
	t.Helper()
	id, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		t.Fatal(err)
	}
	return &x509.Certificate{SerialNumber: id, Subject: pkix.Name{CommonName: "temporary test certificate"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), BasicConstraintsValid: true}
}

func newIssuer(t *testing.T) issuer {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	root := template(t)
	root.IsCA = true
	root.KeyUsage = x509.KeyUsageCertSign
	der, err := x509.CreateCertificate(rand.Reader, root, root, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	root, err = x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return issuer{root: root, key: key, caFile: save(t, "CERTIFICATE", der)}
}

func (ca issuer) issue(t *testing.T, uri string) pair {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := template(t)
	leaf.KeyUsage = x509.KeyUsageDigitalSignature
	if uri == "" {
		leaf.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		leaf.IPAddresses = []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	} else {
		leaf.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		id, err := url.Parse(uri)
		if err != nil {
			t.Fatal(err)
		}
		leaf.URIs = []*url.URL{id}
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca.root, pub, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pair{cert: save(t, "CERTIFICATE", der), key: save(t, "PRIVATE KEY", pk)}
}

type runnerFunc func(context.Context, sandbox.Request) (sandbox.Result, error)

func (f runnerFunc) Run(ctx context.Context, q sandbox.Request) (sandbox.Result, error) {
	return f(ctx, q)
}

type fixture struct {
	url                 string
	serviceCA, workerCA issuer
	worker              pair
}

func start(t *testing.T, runner runnerFunc, custom http.Handler) fixture {
	t.Helper()
	service, worker := newIssuer(t), newIssuer(t)
	cert := service.issue(t, "")
	ctx, cancel := context.WithCancel(t.Context())
	srv, err := remote.NewServer(ctx, runner, remote.ServerConfig{
		CertFile: cert.cert, KeyFile: cert.key, ClientCAFile: worker.caFile, MaxConcurrent: 1,
	})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if custom != nil {
		srv.Handler = custom
	}
	ts := httptest.NewUnstartedServer(nil)
	ts.Config = srv
	ts.TLS = srv.TLSConfig.Clone()
	ts.StartTLS()
	t.Cleanup(func() { cancel(); ts.Close() })
	return fixture{url: ts.URL, serviceCA: service, workerCA: worker, worker: worker.issue(t, workerURI)}
}

func (f fixture) client(t *testing.T) sandbox.Runner {
	t.Helper()
	r, err := remote.NewClient(f.url, f.serviceCA.caFile, f.worker.cert, f.worker.key)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f fixture) raw(t *testing.T, version uint16, authenticate bool) *http.Client {
	t.Helper()
	roots := x509.NewCertPool()
	roots.AddCert(f.serviceCA.root)
	settings := &tls.Config{RootCAs: roots, MaxVersion: version}
	if authenticate {
		cert, err := tls.LoadX509KeyPair(f.worker.cert, f.worker.key)
		if err != nil {
			t.Fatal(err)
		}
		settings.Certificates = []tls.Certificate{cert}
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: settings, DisableKeepAlives: true}, Timeout: 5 * time.Second}
}
