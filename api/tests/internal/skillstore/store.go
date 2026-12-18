// Package skillstore provides an isolated, create-only object store for tests.
package skillstore

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"sync"

	"github.com/allotroper/floqex/api/app/services/skills"
)

type Store struct {
	objects sync.Map
}

func NewContext(parent context.Context) context.Context {
	return skills.WithStore(parent, &Store{})
}

func (s *Store) Put(_ context.Context, key string, data []byte) error {
	if _, loaded := s.objects.LoadOrStore(key, bytes.Clone(data)); loaded {
		return fs.ErrExist
	}
	return nil
}

func (s *Store) Open(_ context.Context, key string) (io.ReadCloser, error) {
	data, ok := s.objects.Load(key)
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(data.([]byte))), nil
}

func (s *Store) Delete(_ context.Context, key string) error {
	s.objects.Delete(key)
	return nil
}
