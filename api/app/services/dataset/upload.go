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

// PrepareUpload scopes the original to its uploader. Preview and indexing use
// the same derived object, while source_info continues to point at the original.
func PrepareUpload(ctx context.Context, workspaceID, userID, sourceType, sourceID string) (extractor.UploadFile, error) {
	var f upload_storage.UploadStorage
	if sourceType != extractor.StorageUploadStorage || workspaceID == "" || userID == "" || sourceID == "" {
		return extractor.UploadFile{}, exceptions.ErrInvalidArgument
	}
	err := database.DB.WithContext(ctx).Where("id = ? AND workspace_id = ? AND user_id = ? AND type = ?",
		sourceID, workspaceID, userID, "datasets").First(&f).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return extractor.UploadFile{}, exceptions.ErrUnexcepted
	}
	if err != nil || f.Hash == nil || *f.Hash == "" || f.Path == "" || f.FileSize <= 0 || f.FileSize > attach.MaxDatasetFileSize {
		return extractor.UploadFile{}, exceptions.ErrCoreUploadStorageNotReady
	}
	file := f.UploadFile
	file.Extension = strings.ToLower(file.Extension)
	switch file.Extension {
	case "txt", "md", "markdown", "csv", "docx":
		return file, nil
	}

	disk := storage.Disk(config.GetString("deepcore.disk_driver"))
	if disk == nil {
		return extractor.UploadFile{}, exceptions.ErrCoreUploadStorageNotReady
	}
	derived := file.Path + "." + f.ID + ".v1.md"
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
