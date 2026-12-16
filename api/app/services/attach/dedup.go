package attach

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/storage"
	"github.com/minio/minio-go/v7"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrUploadCheckPending = errors.New("仍有历史文件待校验，请重试，已完成的校验会保留")
	ErrUploadArchived     = errors.New("已有相同内容的文件被归档，请在文件管理中恢复后使用")
	ErrUploadDigest       = errors.New("文件校验失败，请重新选择文件上传")
)

func validDigest(s string) bool {
	if len(s) != 2*sha256.Size || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// The server always hashes the actual bytes. Streamed formats feed the
// validator and hasher in one pass. Random-access ZIP checks run afterwards.
func verifyContent(source datasetReader, ext string, size int64, expected *string) (string, error) {
	h := sha256.New()
	r := &io.LimitedReader{R: source, N: size}
	switch ext {
	case "txt", "md", "markdown", "csv", "doc":
		if err := validateStream(ext, io.TeeReader(r, h), size); err != nil {
			return "", err
		}
		// A Word stream name may be found before the end of the file.
		if _, err := io.Copy(h, r); err != nil {
			return "", err
		}
	default:
		if _, err := io.CopyN(h, r, size); err != nil {
			return "", err
		}
		if err := validateDatasetReader(ext, source, size); err != nil {
			return "", err
		}
	}
	if r.N != 0 {
		return "", io.ErrUnexpectedEOF
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if expected != nil && digest != *expected {
		return "", ErrUploadDigest
	}
	return digest, nil
}

// Keep parser selection stable. Only different spellings of the same
// format are interchangeable, even when another extension accepts the bytes.
func aliases(ext string) []string {
	switch ext {
	case "jpg", "jpeg":
		return []string{"jpg", "jpeg"}
	case "tif", "tiff":
		return []string{"tif", "tiff"}
	case "md", "markdown":
		return []string{"md", "markdown"}
	}
	return []string{ext}
}

func candidates(db *gorm.DB, f *upload_storage.UploadStorage) *gorm.DB {
	return db.Model(&upload_storage.UploadStorage{}).
		Where("workspace_id = ? AND user_id = ? AND type = ? AND file_size = ?", f.WorkspaceId, *f.UserId, "datasets", f.FileSize).
		Where("hash <> '' AND path <> '' AND LOWER(extension) IN ?", aliases(f.Extension))
}

func missingObject(err error) bool {
	switch minio.ToErrorResponse(err).Code {
	case "NoSuchKey", "NoSuchObject", "NotFound":
		return true
	}
	return false
}

// Match an older upload by reading the exact version recorded in MinIO.
// Missing or replaced objects are not reusable and do not consume the
// legacy hashing budget.
func legacyDigest(ctx context.Context, core *minio.Core, bucket string, old *upload_storage.UploadStorage) (string, error) {
	opts := minio.GetObjectOptions{}
	if err := opts.SetMatchETag(*old.Hash); err != nil {
		return "", err
	}
	reader, info, _, err := core.GetObject(ctx, bucket, old.Path, opts)
	if err != nil {
		if missingObject(err) || minio.ToErrorResponse(err).Code == "PreconditionFailed" {
			return "", nil
		}
		return "", err
	}
	defer reader.Close()
	if info.Size != old.FileSize || info.ETag != *old.Hash {
		return "", nil
	}
	h := sha256.New()
	if _, err := io.CopyN(h, reader, info.Size); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Paginate by ID because each backfill removes rows from this query. Never
// report a miss while candidates remain. Subsequent requests resume using
// the persisted digests without holding a transaction over object reads.
func fillLegacy(ctx context.Context, db *gorm.DB, core *minio.Core, bucket string, f *upload_storage.UploadStorage) (bool, error) {
	const page = 32
	remaining := min(128, MaxDatasetFileSize/f.FileSize)
	seen := make(map[string]bool)
	var cursor string
	for {
		var rows []upload_storage.UploadStorage
		q := candidates(db, f).Where("content_sha256 IS NULL").Order("id ASC").Limit(page)
		if cursor != "" {
			q = q.Where("id > ?", cursor)
		}
		if err := q.Find(&rows).Error; err != nil {
			return false, err
		}
		for _, old := range rows {
			cursor = old.ID
			if seen[old.Path] {
				continue
			}
			if remaining == 0 {
				return false, ErrUploadCheckPending
			}
			digest, err := legacyDigest(ctx, core, bucket, &old)
			if err != nil {
				return false, err
			}
			if digest == "" {
				continue
			}
			seen[old.Path] = true
			if err := db.Model(&upload_storage.UploadStorage{}).
				Where("workspace_id = ? AND user_id = ? AND type = ? AND file_size = ?", f.WorkspaceId, *f.UserId, "datasets", f.FileSize).
				Where("content_sha256 IS NULL AND path = ? AND hash = ?", old.Path, *old.Hash).
				UpdateColumn("content_sha256", digest).Error; err != nil {
				return false, err
			}
			if digest == *f.ContentSHA256 && old.ArchivedAt == nil {
				return true, nil
			}
			remaining--
		}
		if len(rows) < page {
			return len(seen) != 0, nil
		}
	}
}

func findVerified(ctx context.Context, db *gorm.DB, core *minio.Core, bucket string, f *upload_storage.UploadStorage) (*upload_storage.UploadStorage, error) {
	var rows []upload_storage.UploadStorage
	if err := candidates(db, f).Where("content_sha256 = ?", *f.ContentSHA256).Order("archived_at IS NOT NULL, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, stored := range rows {
		// The content digest answers equality, the ETag confirms this exact
		// object version is still available. Never return a stale pointer.
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		info, err := core.StatObject(probe, bucket, stored.Path, minio.StatObjectOptions{})
		cancel()
		if missingObject(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Size != f.FileSize || info.ETag != *stored.Hash {
			continue
		}
		if stored.ArchivedAt != nil {
			return nil, ErrUploadArchived
		}
		return &stored, nil
	}
	return nil, nil
}

// CheckUpload is read-only with respect to file access, names and ownership.
// A claimed digest may only select an existing, completed, own upload.
func CheckUpload(ctx context.Context, workspace, user, name string, size int64, digest string, limits file_policy.Limits) (*upload_storage.UploadStorage, error) {
	if workspace == "" || user == "" || utf8.RuneCountInString(name) > 255 || !limits.Valid() {
		return nil, ErrDatasetChunk
	}
	if size <= 0 || size > int64(limits.MaxFileSizeMB)<<20 {
		return nil, ErrDatasetSize
	}
	if !validDigest(digest) {
		return nil, ErrUploadDigest
	}
	ext, _, err := DatasetFileType(name)
	if err != nil {
		return nil, err
	}
	f := &upload_storage.UploadStorage{WorkspaceId: workspace, UserId: &user, ContentSHA256: &digest}
	f.Extension, f.FileSize = ext, size
	core := storage.Disk("minio").GetClient().(*minio.Core)
	bucket := config.GetString("minio.bucket", "floqex")
	db := database.DB.WithContext(ctx)
	return lookupUpload(ctx, db, core, bucket, f)
}

func lookupUpload(ctx context.Context, db *gorm.DB, core *minio.Core, bucket string, f *upload_storage.UploadStorage) (*upload_storage.UploadStorage, error) {
	found, err := findVerified(ctx, db, core, bucket, f)
	if found != nil || (err != nil && !errors.Is(err, ErrUploadArchived)) {
		return found, err
	}
	// A legacy active file takes precedence over an archived duplicate.
	updated, fillErr := fillLegacy(ctx, db, core, bucket, f)
	if fillErr != nil {
		return nil, fillErr
	}
	if !updated {
		return nil, err
	}
	return findVerified(ctx, db, core, bucket, f)
}

// Serialize only the last check and publication, not hashing or transfers.
// PostgreSQL advisory locks work across API replicas and release on rollback.
func lockContent(tx *gorm.DB, f *upload_storage.UploadStorage) error {
	switch tx.Dialector.Name() {
	case "postgres":
		key := sha256.Sum256([]byte(fmt.Sprintf("upload:%s:%s:%s", strings.TrimLeft(f.WorkspaceId, "0"), *f.UserId, *f.ContentSHA256)))
		return tx.Exec("SELECT pg_advisory_xact_lock(?)", int64(binary.BigEndian.Uint64(key[:8]))).Error
	case "sqlite":
		// Acquire a write lock before the first read in the transaction.
		return tx.Exec("UPDATE upload_storages SET file_size = file_size WHERE 1 = 0").Error
	default:
		var p file_policy.Policy
		return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("scope = ?", file_policy.System).Take(&p).Error
	}
}

func publishUpload(ctx context.Context, db *gorm.DB, core *minio.Core, bucket string, f *upload_storage.UploadStorage) (*upload_storage.UploadStorage, error) {
	// Single-part uploads already checked prior to writing to object storage.
	if f.ID != "" {
		if _, err := fillLegacy(ctx, db, core, bucket, f); err != nil {
			return nil, err
		}
	}
	var existing *upload_storage.UploadStorage
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockContent(tx, f); err != nil {
			return err
		}
		var err error
		existing, err = findVerified(ctx, tx, core, bucket, f)
		if err != nil {
			return err
		}
		if f.ID == "" {
			if existing != nil {
				return nil
			}
			return tx.Create(f).Error
		}
		pending := tx.Where("id = ? AND path = ? AND hash IS NULL AND file_size = 0", f.ID, f.Path)
		var result *gorm.DB
		if existing != nil {
			result = pending.Delete(&upload_storage.UploadStorage{})
		} else {
			result = pending.Model(f).Select("hash", "file_size", "content_sha256").Updates(f)
		}
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errAlreadyCompleted
		}
		return nil
	})
	return existing, err
}
