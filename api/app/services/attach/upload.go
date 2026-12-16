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

const minPart = 5 << 20 // S3 非末片最小长度

var errAlreadyCompleted = fmt.Errorf("重复上传: %w", ErrDatasetChunk)

// UploadChunk 仅在对象完整、类型验证通过且记录持久化后返回带 Hash 的上传记录。
func UploadChunk(ctx context.Context, file *upload_storage.UploadStorage, chunk *multipart.FileHeader, index, total int) (err error) {
	if file == nil || file.Type != "datasets" || file.UserId == nil || *file.UserId == "" || file.WorkspaceId == "" ||
		utf8.RuneCountInString(file.Name) > 255 || chunk == nil || index < 1 || index > total || total > MaxDatasetFileSize/minPart {
		return ErrDatasetChunk
	}
	if chunk.Size <= 0 || chunk.Size > MaxDatasetFileSize {
		return ErrDatasetSize
	}
	if index < total && chunk.Size < minPart {
		return ErrDatasetChunk
	}
	ext, mime, err := DatasetFileType(file.Name)
	if err != nil {
		return err
	}

	db := database.DB.WithContext(ctx)
	if err = prepareUpload(db, file, ext, mime, index, total); err != nil {
		return err
	}
	part, err := chunk.Open()
	if err != nil {
		return err
	}
	defer part.Close()
	if total == 1 {
		// ReadAt 不改变上传流的起点，避免探测文件类型时吞掉文件头。
		data := make([]byte, chunk.Size)
		if _, err = part.ReadAt(data, 0); err != nil {
			return err
		}
		if err = ValidateDatasetFile(ext, data); err != nil {
			return err
		}
	}

	core := storage.Disk("minio").GetClient().(*minio.Core)
	bucket := config.GetString("minio.bucket", "floqex")
	var parts []minio.CompletePart
	size := chunk.Size
	if index == 1 {
		uploadID, err := core.NewMultipartUpload(ctx, bucket, file.Path, minio.PutObjectOptions{ContentType: mime})
		if err != nil {
			return err
		}
		file.UploadId = &uploadID
	} else {
		var prior int64
		parts, prior, err = uploadedParts(ctx, core, bucket, file, index, total)
		if err != nil {
			return err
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
		if completed {
			_ = core.RemoveObject(cleanup, bucket, file.Path, minio.RemoveObjectOptions{})
		} else {
			_ = core.AbortMultipartUpload(cleanup, bucket, file.Path, *file.UploadId)
		}
	}()
	if size > MaxDatasetFileSize || index < total && size >= MaxDatasetFileSize {
		return ErrDatasetSize
	}
	p, err := core.PutObjectPart(ctx, bucket, file.Path, *file.UploadId, index, part, chunk.Size, minio.PutObjectPartOptions{})
	if err != nil {
		return err
	}
	if index == total {
		parts = append(parts, minio.CompletePart{PartNumber: index, ETag: p.ETag})
		info, err := core.CompleteMultipartUpload(ctx, bucket, file.Path, *file.UploadId, parts, minio.PutObjectOptions{})
		if err != nil {
			return err
		}
		completed = true
		if info.ETag == "" {
			return errors.New("missing object ETag")
		}
		if total > 1 {
			if err = verifyStoredFile(ctx, core, bucket, file, size); err != nil {
				return err
			}
		}
		file.Hash, file.FileSize = &info.ETag, size
		if err = reuseUpload(ctx, core, bucket, db, file); err != nil {
			return err
		}
	}
	if index == 1 {
		return db.Create(file).Error
	}
	if index == total {
		result := db.Model(file).Where("hash IS NULL").Select("path", "hash", "file_size").Updates(file)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			// 另一个请求可能已完成入库，不能删除其使用的对象。
			return errAlreadyCompleted
		}
	}
	return nil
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
		*file = pending
	}

	return nil
}

func uploadedParts(ctx context.Context, core *minio.Core, bucket string, file *upload_storage.UploadStorage, index, total int) ([]minio.CompletePart, int64, error) {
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
		if p.PartNumber != i+1 || p.Size < minPart {
			return nil, 0, ErrDatasetChunk
		}
		size += p.Size
		parts = append(parts, minio.CompletePart{PartNumber: p.PartNumber, ETag: p.ETag})
	}
	return parts, size, nil
}

func verifyStoredFile(ctx context.Context, core *minio.Core, bucket string, file *upload_storage.UploadStorage, size int64) error {
	body, info, _, err := core.GetObject(ctx, bucket, file.Path, minio.GetObjectOptions{})
	if err != nil {
		return err
	}
	defer body.Close()
	if info.Size != size {
		return ErrDatasetSize
	}
	data := make([]byte, size)
	if _, err = io.ReadFull(body, data); err != nil {
		return err
	}
	return ValidateDatasetFile(file.Extension, data)
}

// 去重不跨空间或用户，保持私有文件路径的归属边界。
func reuseUpload(ctx context.Context, core *minio.Core, bucket string, db *gorm.DB, file *upload_storage.UploadStorage) error {
	var existing upload_storage.UploadStorage
	err := db.Where("workspace_id = ? AND user_id = ? AND hash = ? AND extension = ? AND file_size = ?",
		file.WorkspaceId, *file.UserId, *file.Hash, file.Extension, file.FileSize).First(&existing).Error
	if err == nil && existing.Path != "" && existing.Path != file.Path {
		info, err := core.StatObject(ctx, bucket, existing.Path, minio.StatObjectOptions{})
		if err != nil || info.ETag != *file.Hash || info.Size != file.FileSize {
			return nil
		}
		if err = core.RemoveObject(ctx, bucket, file.Path, minio.RemoveObjectOptions{}); err != nil {
			return err
		}

		file.Path = existing.Path
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return nil
}
