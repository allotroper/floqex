package attach

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/helpers"
	"github.com/allotroper/floqex/api/library/storage"
	"github.com/minio/minio-go/v7"
	"gorm.io/gorm"
)

func imagesPath(id string) string {
	now := app.TimeNow()

	return filepath.Join(
		config.GetString("constants.images"),
		now.Format("2006")+now.Format("01"),
		now.Format("02"),
		id,
	)
}

func UploadImage(id string, file *multipart.File, ext string) (path string, err error) {
	bytes, _ := io.ReadAll(*file)

	path = filepath.Join(imagesPath(id), helpers.RandomString(10)+ext)

	err = storage.Disk("minio").Put(bytes, path)
	if err != nil {
		return path, err
	}

	return path, nil
}

var errAlreadyCompleted = fmt.Errorf("重复上传: %w", ErrDatasetChunk)

// UploadChunk 仅在对象完整、类型验证通过且记录持久化后返回带 Hash 的上传记录。
func UploadChunk(ctx context.Context, file *upload_storage.UploadStorage, chunk *multipart.FileHeader, index, total int, limits file_policy.Limits) (reused bool, err error) {
	if file == nil || file.Type != "datasets" || file.UserId == nil || *file.UserId == "" || file.WorkspaceId == "" ||
		utf8.RuneCountInString(file.Name) > 255 || chunk == nil || index < 1 || index > total || !limits.Valid() {
		return false, ErrDatasetChunk
	}
	if file.ContentSHA256 != nil && !validDigest(*file.ContentSHA256) {
		return false, ErrUploadDigest
	}
	maxBytes, partBytes := int64(limits.MaxFileSizeMB)<<20, int64(limits.ChunkSizeMB)<<20
	if chunk.Size <= 0 || chunk.Size > maxBytes || int64(total) > (maxBytes+partBytes-1)/partBytes {
		return false, ErrDatasetSize
	}
	if chunk.Size > partBytes || index < total && chunk.Size != partBytes {
		return false, ErrDatasetChunk
	}
	ext, mime, err := DatasetFileType(file.Name)
	if err != nil {
		return false, err
	}

	db := database.DB.WithContext(ctx)
	if err = prepareUpload(db, file, ext, mime, index, total); err != nil {
		return false, err
	}
	part, err := chunk.Open()
	if err != nil {
		return false, err
	}
	defer part.Close()
	core := storage.Disk("minio").GetClient().(*minio.Core)
	bucket := config.GetString("minio.bucket", "floqex")
	if total == 1 {
		digest, err := verifyContent(part, ext, chunk.Size, file.ContentSHA256)
		if err != nil {
			return false, err
		}
		file.ContentSHA256, file.FileSize = &digest, chunk.Size
		// Older clients skip the preflight. Avoid writing a known object.
		existing, err := lookupUpload(ctx, db, core, bucket, file)
		if err != nil {
			return false, err
		}
		if existing != nil {
			*file = *existing
			return true, nil
		}
		if _, err = part.Seek(0, io.SeekStart); err != nil {
			return false, err
		}
	}
	var parts []minio.CompletePart
	size := chunk.Size
	if index == 1 {
		uploadID, err := core.NewMultipartUpload(ctx, bucket, file.Path, minio.PutObjectOptions{ContentType: mime})
		if err != nil {
			return false, err
		}
		file.UploadId = &uploadID
	} else {
		var prior int64
		parts, prior, err = uploadedParts(ctx, core, bucket, file, index, total, partBytes)
		if err != nil {
			return false, err
		}
		size += prior
	}
	originalPath := file.Path
	completed := false
	defer func() {
		if err == nil || file.Path != originalPath || errors.Is(err, errAlreadyCompleted) {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if !completed {
			_ = core.AbortMultipartUpload(cleanup, bucket, originalPath, *file.UploadId)
			return
		}
		// A lost commit acknowledgement must not cause a referenced object
		// to be deleted. Only retire the pending row for this exact upload.
		cleanupDB := db.WithContext(cleanup)
		if file.ID != "" {
			var published int64
			if e := cleanupDB.Model(&upload_storage.UploadStorage{}).
				Where("id = ? AND hash IS NOT NULL", file.ID).Count(&published).Error; e != nil || published != 0 {
				return
			}
		}
		if e := core.RemoveObject(cleanup, bucket, originalPath, minio.RemoveObjectOptions{}); e == nil && file.ID != "" {
			cleanupDB.Where("id = ? AND path = ? AND hash IS NULL AND file_size = 0", file.ID, originalPath).
				Delete(&upload_storage.UploadStorage{})
		}
	}()
	if size > maxBytes || index < total && size >= maxBytes {
		return false, ErrDatasetSize
	}
	p, err := core.PutObjectPart(ctx, bucket, file.Path, *file.UploadId, index, part, chunk.Size, minio.PutObjectPartOptions{})
	if err != nil {
		return false, err
	}
	if index == total {
		parts = append(parts, minio.CompletePart{PartNumber: index, ETag: p.ETag})
		info, err := core.CompleteMultipartUpload(ctx, bucket, file.Path, *file.UploadId, parts, minio.PutObjectOptions{})
		if err != nil {
			return false, err
		}
		completed = true
		if info.ETag == "" {
			return false, errors.New("missing object ETag")
		}
		file.Hash, file.FileSize = &info.ETag, size
		if total > 1 {
			digest, err := verifyStoredFile(ctx, core, bucket, file, size)
			if err != nil {
				return false, err
			}
			file.ContentSHA256 = &digest
		}
		existing, err := publishUpload(ctx, db, core, bucket, file)
		if err != nil {
			return false, err
		}
		if existing != nil {
			// Only the new, unreferenced staging object may be removed.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if existing.Path == file.Path {
				return false, errAlreadyCompleted
			}
			if err := core.RemoveObject(cleanup, bucket, file.Path, minio.RemoveObjectOptions{}); err != nil {
				return false, err
			}
			*file = *existing
			return true, nil
		}
		return false, nil
	}
	if index == 1 {
		return false, db.Create(file).Error
	}
	return false, nil
}

func prepareUpload(db *gorm.DB, file *upload_storage.UploadStorage, ext, mime string, index, total int) error {
	keyPrefix := strconv.Itoa(total) + "-"
	if index == 1 {
		if file.UploadId != nil || file.Key != nil {
			return ErrDatasetChunk
		}
		key := keyPrefix + rand.Text()
		file.Key, file.Extension, file.MimeType = &key, ext, &mime
		file.Path = filepath.ToSlash(filepath.Join(config.GetString("constants.storage"), *file.UserId, rand.Text()+"."+ext))
	} else {
		if file.UploadId == nil || file.Key == nil || !strings.HasPrefix(*file.Key, keyPrefix) {
			return ErrDatasetChunk
		}
		var pending upload_storage.UploadStorage
		err := db.Where(map[string]any{
			"workspace_id": file.WorkspaceId, "user_id": *file.UserId, "type": file.Type,
			"key": *file.Key, "upload_id": *file.UploadId, "name": file.Name,
			"file_size": 0, "hash": nil,
		}).First(&pending).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrDatasetChunk
		}
		if err != nil {
			return err
		}
		if (file.ContentSHA256 == nil) != (pending.ContentSHA256 == nil) ||
			(file.ContentSHA256 != nil && *file.ContentSHA256 != *pending.ContentSHA256) {
			return ErrUploadDigest
		}
		*file = pending
	}

	return nil
}

func uploadedParts(ctx context.Context, core *minio.Core, bucket string, file *upload_storage.UploadStorage, index, total int, partBytes int64) ([]minio.CompletePart, int64, error) {
	var parts []minio.CompletePart
	var size int64
	// 直接读取 MinIO 已接收的分片，避免依赖可能丢失或重复的缓存 ETag。
	prev, err := core.ListObjectParts(ctx, bucket, file.Path, *file.UploadId, 0, total)
	if err != nil {
		return nil, 0, err
	}
	if prev.IsTruncated || len(prev.ObjectParts) != index-1 {
		return nil, 0, ErrDatasetChunk
	}
	for i, p := range prev.ObjectParts {
		if p.PartNumber != i+1 || p.Size != partBytes {
			return nil, 0, ErrDatasetChunk
		}
		size += p.Size
		parts = append(parts, minio.CompletePart{PartNumber: p.PartNumber, ETag: p.ETag})
	}
	return parts, size, nil
}

func verifyStoredFile(ctx context.Context, core *minio.Core, bucket string, file *upload_storage.UploadStorage, size int64) (string, error) {
	body, err := core.Client.GetObject(ctx, bucket, file.Path, minio.GetObjectOptions{})
	if err != nil {
		return "", err
	}
	defer body.Close()
	info, err := body.Stat()
	if err != nil {
		return "", err
	}
	if info.Size != size || info.ETag != *file.Hash {
		return "", ErrUploadDigest
	}
	return verifyContent(body, file.Extension, size, file.ContentSHA256)
}
