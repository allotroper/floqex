package attachments

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"time"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness/files"
	"github.com/minio/minio-go/v7"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func private(db *gorm.DB) *gorm.DB {
	return db.Session(&gorm.Session{Logger: logger.Discard})
}

func validID(v string) bool {
	n, err := strconv.ParseInt(v, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == v
}

func (s Scope) actorKind() string {
	if s.Origin == harness.OriginAPI {
		return "key"
	}
	return "user"
}

func (s Scope) check(db *gorm.DB) error {
	if !validID(s.WorkspaceID) || !validID(s.AppID) || !validID(s.ActorID) {
		return ErrDenied
	}
	if s.Origin == harness.OriginAPI {
		_, err := apikey.AuthorizeRun(db, s.ActorID, s.WorkspaceID, s.AppID)
		if errors.Is(err, apikey.ErrDenied) || errors.Is(err, apikey.ErrUnauthorized) {
			return ErrDenied
		}
		if err != nil {
			return ErrUnavailable
		}
		return nil
	}
	q := db.Table("core_apps AS a").
		Joins("JOIN workspace_has_users AS m ON m.workspace_id=a.workspace_id AND m.user_id=?", s.ActorID).
		Joins("JOIN users AS u ON u.id=m.user_id").
		Where("a.id=? AND a.workspace_id=? AND a.mode IN ('workflow','harness') AND u.disabled_at IS NULL AND u.must_change_password=?", s.AppID, s.WorkspaceID, false)
	switch s.Origin {
	case harness.OriginDebug:
		q = q.Where("a.mode='workflow' OR a.user_id=?", s.ActorID)
	case harness.OriginPlaza:
		q = q.Joins("JOIN core_app_releases AS r ON r.app_id=a.id AND r.workspace_id=a.workspace_id AND r.enabled=? AND (r.mode=a.mode OR (a.mode='workflow' AND r.mode=''))", true)
	default:
		return ErrDenied
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return ErrUnavailable
	}
	if n != 1 {
		return ErrDenied
	}
	return nil
}

func (s Scope) owned(db *gorm.DB) *gorm.DB {
	return db.Where("chat_attachments.workspace_id=? AND chat_attachments.app_id=? AND chat_attachments.origin=? AND chat_attachments.actor_kind=? AND chat_attachments.actor_id=?", s.WorkspaceID, s.AppID, s.Origin, s.actorKind(), s.ActorID)
}

func objects(ctx context.Context) (files.ObjectStore, error) {
	if o := resources(ctx).Objects; o != nil {
		return o, nil
	}
	o, err := files.NewMinIOStore()
	if err != nil {
		return nil, ErrUnavailable
	}
	return o, nil
}

func view(row model.File, now time.Time) View {
	return View{
		Type: row.Kind, FileID: row.FileID, MimeType: row.MimeType, SizeBytes: row.SizeBytes,
		Name: row.Name, TextBytes: row.TextBytes, Width: row.Width, Height: row.Height,
		ExpiresAt: row.ExpiresAt.UnixMilli(), Expired: !row.ExpiresAt.After(now) || !available(row),
	}
}

func available(row model.File) bool {
	validKind := row.Kind == "image" || (row.Kind == "document" && row.Origin == harness.OriginPlaza && row.ActorKind == "user")
	return validKind && row.DeletedAt == nil && (row.Status == model.Pending || row.Status == model.Bound)
}

func Upload(ctx context.Context, db *gorm.DB, s Scope, body []byte, declared string) (View, error) {
	return UploadNamed(ctx, db, s, "", body, declared)
}

// Only a named upload from Plaza can opt into a document parser. Image
// handling still detects actual content and discards the client filename.
func UploadNamed(ctx context.Context, db *gorm.DB, s Scope, name string, body []byte, declared string) (View, error) {
	db = private(db.WithContext(ctx))
	if !Enabled(db, s.WorkspaceID) {
		return View{}, ErrDenied
	}
	if err := s.check(db); err != nil {
		return View{}, err
	}
	var f model.File
	var err error
	if s.Origin == harness.OriginPlaza && documentExtension(name) != "" {
		f, err = saveDocument(ctx, db, s, name, body, declared)
	} else {
		f, err = saveImage(ctx, db, s, body, declared)
	}
	if err != nil {
		return View{}, err
	}
	return view(f, db.NowFunc()), nil
}

func saveImage(ctx context.Context, db *gorm.DB, s Scope, body []byte, declared string) (model.File, error) {
	info, err := inspect(ctx, body, declared)
	if err != nil {
		return model.File{}, err
	}
	return saveObject(ctx, db, s, model.File{Kind: "image", MimeType: info.mime, Width: info.width, Height: info.height, SizeBytes: int64(len(body))}, body)
}

func saveObject(ctx context.Context, db *gorm.DB, s Scope, f model.File, body []byte) (model.File, error) {
	store, err := objects(ctx)
	if err != nil {
		return model.File{}, err
	}
	f.SHA256 = checksum(body)
	if f.Kind == "image" {
		f.ContentSHA256 = f.SHA256
	}
	f, err = acquire(ctx, db, s, f, true)
	if err != nil || f.Status != model.Writing {
		return f, err
	}
	write, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if err := store.Put(write, f.ObjectKey, body); err != nil {
		// Unblock retries immediately. The worker still owns disposal if the
		// store committed the object before reporting the failed request.
		finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer stop()
		released := db.WithContext(finish).Model(&f).Where("status=?", model.Writing).Update("expires_at", db.NowFunc().UTC())
		if released.Error != nil || released.RowsAffected != 1 {
			return model.File{}, ErrUnavailable
		}
		var storageErr minio.ErrorResponse
		if errors.As(err, &storageErr) && storageErr.Code == "XMinioStorageFull" {
			return model.File{}, ErrStorageFull
		}
		return model.File{}, ErrUnavailable
	}
	res := db.Model(&f).Where("status=?", model.Writing).Update("status", model.Pending)
	if res.Error != nil || res.RowsAffected != 1 {
		return model.File{}, ErrUnavailable
	}
	f.Status = model.Pending
	return f, nil
}

func read(ctx context.Context, f model.File) ([]byte, error) {
	data, err := loadObject(ctx, f)
	if err != nil || f.Kind == "image" {
		return data, err
	}
	body, _, err := unpackDocument(data, f)
	return body, err
}

// A missing or damaged object can be replaced by a new upload. Other read
// errors must not turn an outage into a cache miss. Keep both private.
var errStaleObject = fmt.Errorf("%w", ErrUnavailable)

func objectReadError(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return errStaleObject
	}
	switch minio.ToErrorResponse(err).Code {
	case "NoSuchKey", "NoSuchObject", "NotFound":
		return errStaleObject
	}
	return ErrUnavailable
}

func loadObject(ctx context.Context, f model.File) ([]byte, error) {
	if !available(f) || f.SizeBytes < 1 || f.SizeBytes > MaxBytes {
		return nil, ErrDenied
	}
	size := f.SizeBytes
	if f.Kind == "document" {
		if f.TextBytes < 1 || f.TextBytes > MaxDocumentText {
			return nil, ErrUnavailable
		}
		size += int64(documentHeaderSize + f.TextBytes)
	}
	store, err := objects(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	reader, err := store.Open(ctx, f.ObjectKey)
	if err != nil {
		return nil, objectReadError(err)
	}
	defer reader.Close()
	body, err := io.ReadAll(io.LimitReader(reader, size+1))
	if err != nil {
		return nil, objectReadError(err)
	}
	if int64(len(body)) != size || checksum(body) != f.SHA256 {
		return nil, errStaleObject
	}
	return body, nil
}

func Preview(ctx context.Context, db *gorm.DB, s Scope, fileID string) ([]byte, string, error) {
	body, v, err := Content(ctx, db, s, fileID)
	return body, v.MimeType, err
}

// Content authenticates a web user. The original entry point is read from
// storage, never selected by a client-supplied origin or object path.
func Content(ctx context.Context, db *gorm.DB, s Scope, fileID string) ([]byte, View, error) {
	if !validFileID.MatchString(fileID) || !validID(s.WorkspaceID) || !validID(s.AppID) || !validID(s.ActorID) || s.Origin == harness.OriginAPI {
		return nil, View{}, ErrDenied
	}
	db = private(db.WithContext(ctx))
	var f model.File
	err := db.Where("workspace_id=? AND app_id=? AND actor_id=? AND actor_kind='user' AND file_id=?", s.WorkspaceID, s.AppID, s.ActorID, fileID).Take(&f).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, View{}, ErrDenied
	}
	if err != nil {
		return nil, View{}, ErrUnavailable
	}
	if f.Origin != harness.OriginDebug && f.Origin != harness.OriginPlaza {
		return nil, View{}, ErrDenied
	}
	s.Origin = f.Origin
	if err := s.check(db); err != nil {
		return nil, View{}, err
	}
	if !available(f) || !f.ExpiresAt.After(db.NowFunc()) {
		return nil, View{}, ErrExpired
	}
	data, err := read(ctx, f)
	return data, view(f, db.NowFunc()), err
}
