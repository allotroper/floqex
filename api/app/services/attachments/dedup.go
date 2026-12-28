package attachments

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"mime"
	"regexp"
	"time"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UploadCheck struct {
	Type      string `json:"type,omitempty"`
	Name      string `json:"name"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
	MimeType  string `json:"mime_type"`
}

var validDigest = regexp.MustCompile("^[a-f0-9]{64}$")

// CheckUpload can issue a fresh pending handle for a verified, private object.
// The digest is a lookup hint, never an object key or a grant of access.
func CheckUpload(ctx context.Context, db *gorm.DB, s Scope, input UploadCheck) (*View, error) {
	db = private(db.WithContext(ctx))
	if s.Origin != harness.OriginPlaza && s.Origin != harness.OriginDebug && s.Origin != harness.OriginAPI {
		return nil, ErrInvalid
	}
	if !Enabled(db, s.WorkspaceID) {
		return nil, ErrDenied
	}
	if err := s.check(db); err != nil {
		return nil, err
	}
	if !validDigest.MatchString(input.SHA256) || input.SizeBytes < 1 {
		return nil, ErrInvalid
	}
	if input.Type != "" && input.Type != "image" && input.Type != "file" {
		return nil, ErrInvalid
	}
	f := model.File{Kind: "image", ContentSHA256: input.SHA256, SizeBytes: input.SizeBytes}
	if input.Type == "file" || input.Type == "" && !imageName(input.Name, input.MimeType) {
		if !validFileName(input.Name) || imageName(input.Name, input.MimeType) {
			return nil, ErrInvalid
		}
		limits := LimitsForFiles(db)
		if limits == nil {
			return nil, ErrUnavailable
		}
		if input.SizeBytes > limits.MaxBytes {
			return nil, ErrTooLarge
		}
		f.Kind, f.Name, f.MimeType = "file", input.Name, documentMIME
	} else if input.SizeBytes > MaxBytes {
		return nil, ErrTooLarge
	} else if input.MimeType != "" {
		typ, _, err := mime.ParseMediaType(input.MimeType)
		if err != nil || (typ != "image/png" && typ != "image/jpeg" && typ != "image/webp") {
			return nil, ErrInvalid
		}
		f.MimeType = typ
	}
	found, err := acquire(ctx, db, s, f, false)
	if err != nil || found.ID == "" {
		return nil, err
	}
	v := view(found, db.NowFunc())
	return &v, nil
}

// Serialize the short lookup/reservation transaction across API replicas.
// Do not hold a database connection while accessing private storage.
func lockUpload(tx *gorm.DB, s Scope, digest string) error {
	switch tx.Dialector.Name() {
	case "postgres":
		key := sha256.Sum256([]byte("chat:" + s.WorkspaceID + ":" + s.AppID + ":" + s.Origin + ":" + s.ActorID + ":" + digest))
		return tx.Exec("SELECT pg_advisory_xact_lock(?)", int64(binary.BigEndian.Uint64(key[:8]))).Error
	case "sqlite":
		return tx.Exec("UPDATE chat_attachments SET status=status WHERE 1=0").Error
	default:
		var app struct{ ID string }
		return tx.Table("core_apps").Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").Where("id=? AND workspace_id=?", s.AppID, s.WorkspaceID).Take(&app).Error
	}
}

func matchingFiles(tx *gorm.DB, s Scope, f model.File) *gorm.DB {
	q := s.owned(tx.Model(&model.File{})).Where("size_bytes=? AND deleted_at IS NULL AND expires_at>?", f.SizeBytes, tx.NowFunc().UTC())
	if f.MimeType != "" {
		q = q.Where("mime_type=?", f.MimeType)
	}
	if f.Kind == "file" && s.Origin == harness.OriginPlaza && documentExtension(f.Name) != "" {
		// Old immutable envelopes can back a new file handle. Only the original
		// bytes will be read; no parsed text is inherited by the model.
		return q.Where("(kind='file' AND content_sha256=?) OR (kind='document' AND LOWER(name) LIKE ? AND content_sha256 IN ?)", f.ContentSHA256, "%."+documentExtension(f.Name), []string{f.ContentSHA256, ""}).Order("content_sha256 DESC")
	}
	q = q.Where("kind=?", f.Kind)
	return q.Where("content_sha256=?", f.ContentSHA256)
}

const writeTimeout = 30 * time.Second

func originalDigest(ctx context.Context, db *gorm.DB, source model.File) (string, error) {
	if source.Kind == "image" || source.Kind == "file" && source.TextBytes == 0 {
		if err := verifyObject(ctx, source, nil); err != nil {
			return "", err
		}
		return source.SHA256, nil
	}
	body, err := read(ctx, source)
	if err != nil {
		return "", err
	}
	digest := checksum(body)
	if source.ContentSHA256 == "" {
		// The migration never accesses storage. Populate legacy digests only
		// after verifying the complete immutable envelope and its original.
		if err := db.Model(&source).Where("content_sha256='' AND object_key=?", source.ObjectKey).
			UpdateColumn("content_sha256", digest).Error; err != nil {
			return "", ErrUnavailable
		}
	}
	return digest, nil
}

// A multipart upload can reserve a new object on a miss. A browser check
// may only clone an already verified object, never create a writing row.
func acquire(ctx context.Context, db *gorm.DB, s Scope, f model.File, upload bool) (model.File, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout+5*time.Second)
	defer cancel()
	db = db.WithContext(ctx)
	var verified string
	var unusable []string
	for {
		var source, result model.File
		err := db.Transaction(func(tx *gorm.DB) error {
			if upload {
				if err := lockUpload(tx, s, f.ContentSHA256); err != nil {
					return err
				}
			}
			now := tx.NowFunc().UTC()
			q := matchingFiles(tx, s, f).
				Where("status IN ? OR (status=? AND created_at>?)", []string{model.Pending, model.Bound}, model.Writing, now.Add(-writeTimeout-time.Second))
			if len(unusable) > 0 {
				q = q.Where("object_key NOT IN ?", unusable)
			}
			if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).Order("id DESC").Limit(1).Find(&source).Error; err != nil {
				return err
			}
			if source.ID == "" {
				if !upload {
					return nil
				}
				result = f
				result.ObjectKey, result.Status = "chat-inputs/"+rand.Text(), model.Writing
			} else {
				if source.Status == model.Writing || source.ObjectKey != verified || verified == "" {
					return nil
				}
				// Only immutable object metadata is shared. Conversation, references,
				// retention, document name and cleanup state belong to this handle.
				result = model.File{Kind: f.Kind, MimeType: source.MimeType, Name: f.Name,
					Width: source.Width, Height: source.Height, SizeBytes: source.SizeBytes, TextBytes: source.TextBytes,
					SHA256: source.SHA256, ContentSHA256: source.ContentSHA256, ObjectKey: source.ObjectKey, Status: model.Pending}
			}
			result.ID, result.FileID = snowflake.GetStringID(), "file_"+rand.Text()
			result.WorkspaceID, result.AppID, result.Origin = s.WorkspaceID, s.AppID, s.Origin
			result.ActorKind, result.ActorID = s.actorKind(), s.ActorID
			result.ExpiresAt = now.Add(24 * time.Hour)
			return tx.Create(&result).Error
		})
		if err != nil {
			return model.File{}, ErrUnavailable
		}
		if result.ID != "" || source.ID == "" {
			return result, nil
		}
		if source.Status == model.Writing {
			select {
			case <-ctx.Done():
				return model.File{}, ErrUnavailable
			case <-time.After(100 * time.Millisecond):
				continue
			}
		}
		// Verify outside the transaction. The next pass must still find the
		// same live object under lock before it can grant a new reference.
		digest, err := originalDigest(ctx, db, source)
		if err != nil && !errors.Is(err, errStaleObject) {
			return model.File{}, err
		}
		if digest != f.ContentSHA256 {
			unusable = append(unusable, source.ObjectKey)
			continue
		}
		verified = source.ObjectKey
	}
}
