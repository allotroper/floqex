package dataset

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/library/cache"
	"golang.org/x/sync/singleflight"
)

var conversionCalls singleflight.Group

// Only retry cancellations belonging to the initiating request, never a
// parser timeout or any other dependency failure.
type canceledConversion struct{ error }

func uploadKey(f upload_storage.UploadStorage) string {
	return previewKey(f.WorkspaceId, f.UserId, f.ID, f.Hash, f.Path, f.FileSize, f.Extension)
}

func previewKey(parts ...any) string {
	data, _ := json.Marshal(parts)
	return fmt.Sprintf("dataset:preview:v1:%x", sha256.Sum256(data))
}

func (p previewText) valid() bool {
	return p.Text != "" && len(p.Text) <= previewMaxBytes
}

func (p PreviewResult) valid() bool {
	return p.Total > 0 && p.Total <= previewLimit && p.Total == len(p.Preview)
}

// Cache the parser sample independently of the rule, and the final chunks
// under the normalized rule. A cache outage only costs another preview.
func cachedPreview[T interface{ valid() bool }](ctx context.Context, key string, load func() (T, error)) (T, error) {
	return shareConversion(ctx, key, func() (T, error) {
		var hit T
		if cache.Cache != nil {
			if data := cache.Cache.Store.Get(key); data != "" && json.Unmarshal([]byte(data), &hit) == nil && hit.valid() {
				return hit, nil
			}
		}
		result, err := load()
		if err == nil && ctx.Err() == nil && cache.Cache != nil && result.valid() {
			cache.Set(key, result, 10*time.Minute)
		}
		return result, err
	})
}

// The initiating request owns the conversion. A canceled waiter can leave
// immediately. A live waiter can take over if the first request was canceled.
func shareConversion[T any](ctx context.Context, key string, load func() (T, error)) (T, error) {
	var zero T
	for {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		done := conversionCalls.DoChan(key, func() (any, error) {
			value, err := load()
			if ctx.Err() != nil {
				return nil, canceledConversion{ctx.Err()}
			}
			return value, err
		})
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case result := <-done:
			if _, canceled := result.Err.(canceledConversion); canceled {
				continue
			}
			if result.Err != nil {
				return zero, result.Err
			}
			return result.Val.(T), nil
		}
	}
}
