// Package chatimages supplies private, in-memory object storage to integration tests.
package chatimages

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"sync"
	"testing"

	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
)

type store struct{ files sync.Map }

func Context(t *testing.T) context.Context {
	t.Helper()
	t.Setenv("CHAT_IMAGES_ENABLED", "true")
	t.Setenv("CHAT_IMAGES_WORKSPACES", "")
	return attachments.WithResources(t.Context(), attachments.Resources{Objects: &store{}})
}

func (s *store) Put(_ context.Context, key string, b []byte) error {
	s.files.Store(key, bytes.Clone(b))
	return nil
}
func (s *store) Open(_ context.Context, key string) (io.ReadCloser, error) {
	b, ok := s.files.Load(key)
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(b.([]byte))), nil
}
func (s *store) Delete(_ context.Context, key string) error { s.files.Delete(key); return nil }

func PNG(t *testing.T, n int) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, n, 2))
	im.Set(0, 0, color.RGBA{R: byte(n), A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func WithNetwork(t *testing.T, network mcpclient.Network) context.Context {
	return attachments.WithResources(Context(t), attachments.Resources{Objects: &store{}, Network: network})
}
