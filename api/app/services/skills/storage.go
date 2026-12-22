package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	model "github.com/allotroper/floqex/api/app/models/skills"
	"github.com/allotroper/floqex/api/app/services/harness/files"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
)

var ErrStorage = errors.New("skills: private content unavailable")

type storeKey struct{}

// WithStore selects a server-owned immutable object store. Clients cannot supply
// object keys, storage settings or an alternative disk driver.
func WithStore(ctx context.Context, store files.ObjectStore) context.Context {
	return context.WithValue(ctx, storeKey{}, store)
}

func objectStore(ctx context.Context) (files.ObjectStore, error) {
	if store, ok := ctx.Value(storeKey{}).(files.ObjectStore); ok {
		return store, nil
	}
	store, err := files.NewMinIOStore()
	if err != nil {
		return nil, ErrStorage
	}
	return store, nil
}

func objectKey(s model.Skill, v model.Version) string {
	return strings.Join([]string{"skills", s.WorkspaceID, s.Scope, s.OwnerID, s.ID, v.ID}, "/")
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func manifest(c *Content) string {
	names, _ := json.Marshal(slices.Sorted(maps.Keys(c.Files)))
	return string(names)
}

// Only a metadata projection is available to the binder. The release body and
// files come from the same immutable object and must match that projection.
func load(ctx context.Context, s model.Skill, v model.Version) (*Content, error) {
	system := s.Scope == Builtin && s.WorkspaceID == systemID && s.OwnerID == systemID
	local := (s.Scope == Workspace || s.Scope == Personal) && validID(s.WorkspaceID) && validOwner(s.Scope, s.OwnerID)
	if v.SkillID != s.ID || !validID(v.ID) || !validID(s.ID) || (!system && !local) || v.Size <= 0 || v.Size > 1<<20 {
		return nil, ErrStorage
	}
	var raw []byte
	if v.SeedContent != nil {
		if !system {
			return nil, ErrStorage
		}
		raw = []byte(*v.SeedContent)
	} else {
		store, err := objectStore(ctx)
		if err != nil {
			return nil, err
		}
		obj, err := store.Open(ctx, objectKey(s, v))
		if err != nil {
			return nil, ErrStorage
		}
		raw, err = io.ReadAll(io.LimitReader(obj, v.Size+1))
		if closeErr := obj.Close(); err != nil || closeErr != nil {
			return nil, ErrStorage
		}
	}
	if int64(len(raw)) != v.Size || digest(raw) != v.SHA256 {
		return nil, ErrStorage
	}
	var c Content
	if json.Unmarshal(raw, &c) != nil || c.Name != v.Name || c.Description != v.Description || manifest(&c) != v.FileNames || toolManifest(c.RequiredToolIDs) != v.RequiredToolIDs {
		return nil, ErrStorage
	}
	if _, err := c.document(); err != nil {
		return nil, ErrStorage
	}
	return &c, nil
}

// Publish uploads and verifies a unique object before acquiring row locks.
// A concurrent editor invalidates the revision and the uncommitted upload.
func (l Library) Publish(id string, revision int64) (Skill, error) {
	db := l.db
	s, err := l.writable(db, id, revision, false)
	if err != nil {
		return Skill{}, err
	}
	c, err := content(s.Draft)
	if err != nil {
		return Skill{}, err
	}
	if err := l.checkTools(db, c.RequiredToolIDs, false); err != nil {
		return Skill{}, err
	}
	ctx := db.Statement.Context
	store, err := objectStore(ctx)
	if err != nil {
		return Skill{}, err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return Skill{}, err
	}
	v := model.Version{ID: snowflake.GetStringID(), SkillID: id, Name: c.Name, Description: c.Description, FileNames: manifest(c), RequiredToolIDs: toolManifest(c.RequiredToolIDs), Size: int64(len(data)), SHA256: digest(data)}
	key := objectKey(s, v)
	if err := store.Put(ctx, key, data); err != nil {
		return Skill{}, ErrStorage
	}
	discard := func(cause error) (Skill, error) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if store.Delete(cleanup, key) != nil {
			return Skill{}, errors.Join(cause, ErrStorage)
		}
		return Skill{}, cause
	}
	if _, err := load(ctx, s, v); err != nil {
		return discard(err)
	}
	out, err := l.edit(id, revision, func(tx *gorm.DB, current *model.Skill) error {
		if current.OwnerID != s.OwnerID || current.Scope != s.Scope || current.Draft != s.Draft {
			return ErrConflict
		}
		if err := l.checkTools(tx, c.RequiredToolIDs, true); err != nil {
			return err
		}
		if err := tx.Create(&v).Error; err != nil {
			return err
		}
		current.VersionID, current.Enabled, current.Draft = &v.ID, true, model.Document{}
		return nil
	})
	// edit returns a populated result only if the transaction reached COMMIT.
	// Never discard a release on an ambiguous COMMIT error.
	if err != nil && out.ID == "" {
		return discard(err)
	}
	return out, err
}
