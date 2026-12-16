package dataset

import (
	"context"
	"errors"
	"strings"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/app/services/attach"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/convertor"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/allotroper/floqex/api/library/storage"
	"gorm.io/gorm"
)

// Check the completed upload and its ownership before looking up any cached content.
func readyUpload(ctx context.Context, workspaceID, userID, sourceType, sourceID string) (upload_storage.UploadStorage, error) {
	var f upload_storage.UploadStorage
	if sourceType != extractor.StorageUploadStorage || workspaceID == "" || userID == "" || sourceID == "" {
		return upload_storage.UploadStorage{}, exceptions.ErrInvalidArgument
	}
	err := database.DB.WithContext(ctx).Where("id = ? AND workspace_id = ? AND user_id = ? AND type = ? AND archived_at IS NULL",
		sourceID, workspaceID, userID, "datasets").First(&f).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return upload_storage.UploadStorage{}, exceptions.ErrUnexcepted
	}
	if err != nil || f.Hash == nil || *f.Hash == "" || f.Path == "" || f.FileSize <= 0 || f.FileSize > attach.MaxDatasetFileSize {
		return upload_storage.UploadStorage{}, exceptions.ErrCoreUploadStorageNotReady
	}
	f.Extension = strings.ToLower(f.Extension)
	return f, nil
}

// PrepareUpload is for full indexing. A preview sample can never be dispatched.
func PrepareUpload(ctx context.Context, workspaceID, userID, sourceType, sourceID string) (extractor.UploadFile, error) {
	f, err := readyUpload(ctx, workspaceID, userID, sourceType, sourceID)
	if err != nil {
		return extractor.UploadFile{}, err
	}
	return prepareFullUpload(ctx, f)
}

func convertedPath(f upload_storage.UploadStorage) string {
	return f.Path + "." + f.ID + ".v1.md"
}

func prepareFullUpload(ctx context.Context, f upload_storage.UploadStorage) (extractor.UploadFile, error) {
	file := f.UploadFile
	switch file.Extension {
	case "txt", "md", "markdown", "csv", "docx":
		return file, nil
	}

	return shareConversion(ctx, "full:"+uploadKey(f), func() (extractor.UploadFile, error) {
		return convertFullUpload(ctx, f)
	})
}

func convertFullUpload(ctx context.Context, f upload_storage.UploadStorage) (extractor.UploadFile, error) {
	file := f.UploadFile
	disk := storage.Disk(config.GetString("deepcore.disk_driver"))
	if disk == nil {
		return extractor.UploadFile{}, exceptions.ErrCoreUploadStorageNotReady
	}
	derived := convertedPath(f)
	size := disk.Size(derived)
	if size <= 0 {
		data, err := disk.Get(file.Path)
		if err != nil || int64(len(data)) != file.FileSize {
			return extractor.UploadFile{}, exceptions.ErrCoreUploadStorageNotReady
		}
		if err := attach.ValidateDatasetFile(file.Extension, data); err != nil {
			return extractor.UploadFile{}, err
		}
		content, err := convertor.ConvertForIndex(ctx, file.Extension, data)
		if err != nil {
			return extractor.UploadFile{}, err
		}
		if err := ctx.Err(); err != nil {
			return extractor.UploadFile{}, err
		}
		if err := disk.Put(content, derived); err != nil {
			return extractor.UploadFile{}, exceptions.ErrCoreUploadStorageNotReady
		}
		size = int64(len(content))
	}
	mime := "text/markdown"
	file.Path, file.Extension, file.MimeType, file.FileSize, file.Hash = derived, "md", &mime, size, nil
	return file, nil
}
