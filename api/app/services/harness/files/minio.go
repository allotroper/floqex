package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/allotroper/floqex/api/library/config"
	storage "github.com/allotroper/floqex/api/library/storage/minio"
	"github.com/minio/minio-go/v7"
	"gorm.io/gorm"
)

type privateMinIO struct {
	client *minio.Client
	bucket string
}

// NewMinIO uses the API's already initialized MinIO client. This service
// never consults the generic disk driver or returns object URLs.
func NewMinIO(db *gorm.DB) (*Service, error) {
	if db == nil {
		return nil, errors.New("harness file database is not initialized")
	}
	objects, err := NewMinIOStore()
	if err != nil {
		return nil, err
	}
	return New(db, objects), nil
}

// NewMinIOStore serves immutable private objects shared by the run file and
// skill repositories. Each repository generates keys in its own namespace.
func NewMinIOStore() (ObjectStore, error) {
	core, ok := (storage.Disk{}).GetClient().(*minio.Core)
	if !ok || core == nil || core.Client == nil {
		return nil, errors.New("harness file storage is not initialized")
	}
	return privateMinIO{client: core.Client, bucket: config.GetString("minio.bucket", "floqex")}, nil
}

// MinIO buckets default to private. Refuse custom policies rather than
// assuming a policy's anonymous grants exclude this prefix.
func (m privateMinIO) requirePrivate(ctx context.Context) error {
	policy, err := m.client.GetBucketPolicy(ctx, m.bucket)
	if err != nil {
		return fmt.Errorf("check private harness bucket: %w", err)
	}
	if policy != "" {
		return errors.New("harness files require a private MinIO bucket without a bucket policy")
	}
	return nil
}

func (m privateMinIO) Put(ctx context.Context, key string, content []byte) error {
	return m.PutStream(ctx, key, bytes.NewReader(content), int64(len(content)))
}

func (m privateMinIO) PutStream(ctx context.Context, key string, source io.Reader, size int64) error {
	if err := m.requirePrivate(ctx); err != nil {
		return err
	}
	opts := minio.PutObjectOptions{ContentType: "application/octet-stream", DisableMultipart: true, SendContentMd5: true}
	opts.SetMatchETagExcept("*")
	_, err := m.client.PutObject(ctx, m.bucket, key, source, size, opts)
	return err
}

func (m privateMinIO) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := m.requirePrivate(ctx); err != nil {
		return nil, err
	}
	return m.client.GetObject(ctx, m.bucket, key, minio.GetObjectOptions{})
}

func (m privateMinIO) Delete(ctx context.Context, key string) error {
	return m.client.RemoveObject(ctx, m.bucket, key, minio.RemoveObjectOptions{})
}
