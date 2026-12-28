package attachments

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/services/harness/files"
	"gorm.io/gorm"
)

const HardFileLimit = file_policy.MaxFileMB << 20

func imageName(name, declared string) bool {
	typ, _, _ := mime.ParseMediaType(declared)
	switch typ {
	case "image/png", "image/jpeg", "image/webp":
		return true
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return true
	}
	return name == ""
}

// Staged uploads accept multipart fields in any order. Their backing file is
// private, never a model path, and always removed at the end of the HTTP request.
type Staged struct {
	file   *os.File
	size   int64
	digest string
}

func (s *Staged) Close() {
	if s.file != nil {
		s.file.Close()
		os.Remove(s.file.Name())
		s.file = nil
	}
}
func Stage(r io.Reader, maxBytes int64) (*Staged, error) {
	f, err := os.CreateTemp("", "floqex-attachment-*")
	if err != nil {
		return nil, ErrUnavailable
	}
	stage := &Staged{file: f}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(r, maxBytes+1))
	if err != nil || n <= 0 || n > maxBytes {
		stage.Close()
		if n > maxBytes {
			return nil, ErrTooLarge
		}
		if err != nil {
			return nil, err
		}
		return nil, ErrInvalid
	}
	stage.digest, stage.size = hex.EncodeToString(hash.Sum(nil)), n
	return stage, nil
}

func (s *Staged) Upload(ctx context.Context, db *gorm.DB, scope Scope, name, declared string) (View, error) {
	return uploadReader(ctx, db, scope, name, declared, s.file, s.size, s.digest)
}

func UploadNamed(ctx context.Context, db *gorm.DB, s Scope, name string, body []byte, declared string) (View, error) {
	return uploadReader(ctx, db, s, name, declared, bytes.NewReader(body), int64(len(body)), checksum(body))
}

func uploadReader(ctx context.Context, db *gorm.DB, s Scope, name, declared string, r io.ReadSeeker, size int64, digest string) (View, error) {
	db = private(db.WithContext(ctx))
	if !Enabled(db, s.WorkspaceID) {
		return View{}, ErrDenied
	}
	if err := s.check(db); err != nil {
		return View{}, err
	}
	if size <= 0 {
		return View{}, ErrInvalid
	}
	if _, err := r.Seek(0, 0); err != nil {
		return View{}, ErrUnavailable
	}
	head := make([]byte, min(size, 512))
	if _, err := io.ReadFull(r, head); err != nil {
		return View{}, ErrUnavailable
	}
	if _, err := r.Seek(0, 0); err != nil {
		return View{}, ErrUnavailable
	}
	var f model.File
	var err error
	if imageName(name, declared) || imageName("detected", http.DetectContentType(head)) {
		if size > MaxBytes {
			return View{}, ErrTooLarge
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(r, body); err != nil {
			return View{}, ErrUnavailable
		}
		f, err = saveImage(ctx, db, s, body, declared)
	} else {
		if !validFileName(name) {
			return View{}, ErrInvalid
		}
		limits := LimitsForFiles(db)
		if limits == nil {
			return View{}, ErrUnavailable
		}
		if size > limits.MaxBytes {
			return View{}, ErrTooLarge
		}
		f, err = publish(ctx, db, s, model.File{Kind: "file", Name: name, MimeType: documentMIME, SizeBytes: size, SHA256: digest, ContentSHA256: digest}, func(ctx context.Context, store files.ObjectStore, key string) error {
			if stream, ok := store.(interface {
				PutStream(context.Context, string, io.Reader, int64) error
			}); ok {
				return stream.PutStream(ctx, key, r, size)
			}
			body := make([]byte, size)
			if _, err := io.ReadFull(r, body); err != nil {
				return err
			}
			return store.Put(ctx, key, body)
		})
	}
	if err != nil {
		return View{}, err
	}
	return view(f, db.NowFunc()), nil
}
