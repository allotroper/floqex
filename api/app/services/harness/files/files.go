// Package files stores private, immutable versions of a run's virtual files.
package files

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/allotroper/floqex/api/app/models/harnessfile"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// Limits apply to one in-memory object and to the UTF-8 bytes of a virtual path.
const (
	MaxFileBytes = 4 << 20
	MaxPathBytes = 1024
)

var (
	ErrInvalidScope       = errors.New("invalid harness file scope")
	ErrInvalidOperationID = errors.New("invalid harness file operation ID")
	ErrInvalidPath        = errors.New("invalid harness file path")
	ErrTooLarge           = errors.New("harness file size limit exceeded")
	ErrInvalidVersion     = errors.New("invalid harness file version")
	ErrNotFound           = errors.New("harness file not found")
	ErrConflict           = errors.New("harness file version conflict")
	ErrIntegrity          = errors.New("harness file integrity check failed")
	ErrCommitUnknown      = errors.New("harness file commit outcome unknown")
)

// Scope must come from the authorized run, never from tool arguments.
type Scope struct {
	WorkspaceID, UserID, RunID string
}

func validID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func (s Scope) valid() bool {
	return validID(s.WorkspaceID) && validID(s.UserID) && validID(s.RunID)
}

// Virtual names are literal UTF-8 slash paths. Never resolve them on a host.
func validPath(path string) bool {
	return len(path) <= MaxPathBytes && fs.ValidPath(path) && path != "." && !strings.ContainsAny(path, "\\:") &&
		strings.IndexFunc(path, unicode.IsControl) < 0
}

type File struct {
	Path    string `json:"path"`
	Version int64  `json:"version"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}

func metadata(v harnessfile.Version) File {
	return File{Path: v.Path, Version: v.Version, SHA256: v.SHA256, Size: v.Size}
}

// ObjectStore only receives server-generated keys. Put must be create-only.
type ObjectStore interface {
	Put(ctx context.Context, key string, content []byte) error
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

type Service struct {
	db           *gorm.DB
	objects      ObjectStore
	beforeCommit func(*gorm.DB) error
}

// WithCommitGuard returns a scoped copy. The check runs inside the metadata
// transaction after object upload, before any version can become visible.
func (s *Service) WithCommitGuard(check func(*gorm.DB) error) *Service {
	scoped := *s
	scoped.beforeCommit = check
	return &scoped
}

func New(db *gorm.DB, objects ObjectStore) *Service {
	// Inserts contain private path names. Never send these to a SQL logger.
	return &Service{db: db.Session(&gorm.Session{Logger: logger.Discard}), objects: objects}
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func objectKey(v harnessfile.Version) string {
	// The user-supplied path never enters an object key, even on recovery.
	return "harness/v1/" + v.WorkspaceID + "/" + v.UserID + "/" + v.RunID + "/" + v.ObjectID
}

func (s *Service) versions(ctx context.Context, scope Scope) *gorm.DB {
	return s.db.WithContext(ctx).Model(&harnessfile.Version{}).
		Where("workspace_id = ? AND user_id = ? AND run_id = ?", scope.WorkspaceID, scope.UserID, scope.RunID)
}

// Write creates a file at baseVersion 0, or appends to that exact head.
// A fresh object per attempt ensures a losing writer cannot replace or
// delete the winner's bytes. No network I/O runs inside the SQL transaction.
func (s *Service) Write(ctx context.Context, scope Scope, path string, baseVersion int64, content []byte) (File, error) {
	return s.write(ctx, scope, nil, path, baseVersion, content)
}

// WriteOperation atomically records the operation ID with its file version.
// A retry can return that exact version, even after subsequent updates.
func (s *Service) WriteOperation(ctx context.Context, scope Scope, operationID, path string, baseVersion int64, content []byte) (File, error) {
	if !validID(operationID) {
		return File{}, ErrInvalidOperationID
	}
	f, err := s.write(ctx, scope, &operationID, path, baseVersion, content)
	if err != ErrConflict {
		return f, err
	}
	// A stale base alone is never evidence of this operation's success.
	prior, err := s.Receipt(ctx, scope, operationID)
	if errors.Is(err, ErrNotFound) {
		return File{}, ErrConflict
	}
	if err != nil {
		return File{}, err
	}
	if prior.Path != path || prior.Version != baseVersion+1 || prior.Size != int64(len(content)) || prior.SHA256 != digest(content) {
		return File{}, ErrConflict
	}
	return prior, nil
}

// Receipt verifies the object associated with a recorded operation. A missing
// object is an integrity/storage failure, not evidence that the write never ran.
func (s *Service) Receipt(ctx context.Context, scope Scope, operationID string) (File, error) {
	if !scope.valid() {
		return File{}, ErrInvalidScope
	}
	if !validID(operationID) {
		return File{}, ErrInvalidOperationID
	}
	var row harnessfile.Version
	err := s.versions(ctx, scope).Where("operation_id = ?", operationID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return File{}, ErrNotFound
	}
	if err != nil {
		return File{}, fmt.Errorf("find harness file receipt: %w", err)
	}
	if !validPath(row.Path) || digest([]byte(row.Path)) != row.PathHash {
		return File{}, ErrIntegrity
	}
	if _, err := s.readObject(ctx, row); err != nil {
		return File{}, err
	}
	return metadata(row), nil
}

func (s *Service) write(ctx context.Context, scope Scope, operationID *string, path string, baseVersion int64, content []byte) (File, error) {
	if !scope.valid() {
		return File{}, ErrInvalidScope
	}
	if !validPath(path) {
		return File{}, ErrInvalidPath
	}
	if len(content) > MaxFileBytes {
		return File{}, ErrTooLarge
	}
	if baseVersion < 0 || baseVersion == math.MaxInt64 {
		return File{}, ErrInvalidVersion
	}

	pathHash := digest([]byte(path))
	var head int64
	err := s.versions(ctx, scope).Where("path_hash = ?", pathHash).
		Select("COALESCE(MAX(version), 0)").Scan(&head).Error
	if err != nil {
		return File{}, fmt.Errorf("read harness file head: %w", err)
	}
	if head != baseVersion {
		return File{}, ErrConflict
	}

	row := harnessfile.Version{
		WorkspaceID: scope.WorkspaceID, UserID: scope.UserID, RunID: scope.RunID,
		Path: path, PathHash: pathHash, Version: baseVersion + 1, OperationID: operationID,
		ObjectID: rand.Text(), SHA256: digest(content), Size: int64(len(content)),
	}
	key := objectKey(row)
	if err := s.objects.Put(ctx, key, content); err != nil {
		return File{}, fmt.Errorf("create private harness object: %w", err)
	}
	// Only clean up an object whose creation was acknowledged and whose
	// metadata is known not to have been committed.
	discard := func(cause error) (File, error) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.objects.Delete(cleanup, key); err != nil {
			cause = errors.Join(cause, fmt.Errorf("discard unpublished harness object: %w", err))
		}
		return File{}, cause
	}
	if _, err := s.readObject(ctx, row); err != nil {
		return discard(err)
	}
	inserted := false
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if s.beforeCommit != nil {
			if err := s.beforeCommit(tx); err != nil {
				return err
			}
		}
		// Both the next path version and the operation are unique within a run.
		insert := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if insert.Error != nil {
			return fmt.Errorf("record harness file: %w", insert.Error)
		}
		if insert.RowsAffected != 1 {
			return ErrConflict
		}
		inserted = true
		return nil
	})
	if err != nil {
		if inserted {
			return File{}, fmt.Errorf("%w: %w", ErrCommitUnknown, err)
		}
		return discard(err)
	}
	return metadata(row), nil
}

func (s *Service) readObject(ctx context.Context, v harnessfile.Version) ([]byte, error) {
	if v.Size > MaxFileBytes {
		return nil, ErrTooLarge
	}
	if v.Size < 0 || v.ObjectID == "" || strings.ContainsAny(v.ObjectID, "./\\:") {
		return nil, ErrIntegrity
	}
	obj, err := s.objects.Open(ctx, objectKey(v))
	if err != nil {
		return nil, fmt.Errorf("open harness file: %w", err)
	}
	content, err := io.ReadAll(io.LimitReader(obj, v.Size+1))
	if err = errors.Join(err, obj.Close()); err != nil {
		return nil, fmt.Errorf("read harness file: %w", err)
	}
	if int64(len(content)) != v.Size || digest(content) != v.SHA256 {
		return nil, ErrIntegrity
	}
	return content, nil
}

// Read resolves version 0 to the latest committed version.
func (s *Service) Read(ctx context.Context, scope Scope, path string, version int64) (File, []byte, error) {
	if !scope.valid() {
		return File{}, nil, ErrInvalidScope
	}
	if !validPath(path) {
		return File{}, nil, ErrInvalidPath
	}
	if version < 0 {
		return File{}, nil, ErrInvalidVersion
	}
	query := s.versions(ctx, scope).Where("path_hash = ?", digest([]byte(path)))
	if version > 0 {
		query = query.Where("version = ?", version)
	}
	var row harnessfile.Version
	if err := query.Order("version DESC").Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return File{}, nil, ErrNotFound
		}
		return File{}, nil, fmt.Errorf("find harness file: %w", err)
	}
	if row.Path != path {
		return File{}, nil, ErrIntegrity
	}
	content, err := s.readObject(ctx, row)
	if err != nil {
		return File{}, nil, err
	}
	return metadata(row), content, nil
}

// heads captures all current versions in one SQL statement. Rebuilding a
// workspace must not switch to a later head halfway through its projection.
func (s *Service) heads(ctx context.Context, scope Scope) ([]harnessfile.Version, error) {
	if !scope.valid() {
		return nil, ErrInvalidScope
	}
	latest := s.versions(ctx, scope).Select("path_hash, MAX(version)").Group("path_hash")
	var rows []harnessfile.Version
	err := s.versions(ctx, scope).Where("(path_hash, version) IN (?)", latest).Order("path").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("list harness files: %w", err)
	}
	for _, row := range rows {
		if !validPath(row.Path) || row.PathHash != digest([]byte(row.Path)) {
			return nil, ErrIntegrity
		}
	}
	return rows, nil
}

func (s *Service) List(ctx context.Context, scope Scope) ([]File, error) {
	rows, err := s.heads(ctx, scope)
	if err != nil {
		return nil, err
	}
	list := make([]File, len(rows))
	for i, row := range rows {
		list[i] = metadata(row)
	}
	return list, nil
}

// Rebuild verifies each immutable object before handing it to the caller.
// Restore into a fresh sandbox and expose it only after Rebuild succeeds.
func (s *Service) Rebuild(ctx context.Context, scope Scope, restore func(File, []byte) error) error {
	if restore == nil {
		return errors.New("missing harness file restore callback")
	}
	rows, err := s.heads(ctx, scope)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		content, err := s.readObject(ctx, row)
		if err != nil {
			return err
		}
		if err := restore(metadata(row), content); err != nil {
			return fmt.Errorf("restore harness file version %d: %w", row.Version, err)
		}
	}
	return nil
}
