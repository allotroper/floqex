package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/allotroper/floqex/api/library/deepcore/toolargs"
	"gorm.io/gorm"
)

// Keep numeric precision. Object field order and insignificant whitespace
// vary between MCP servers and must not invalidate an unchanged review.
func canonical(schema json.RawMessage) json.RawMessage {
	d := json.NewDecoder(bytes.NewReader(schema))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil
	}
	out, _ := json.Marshal(v)
	return out
}

func definitions(tools []mcpclient.Tool) ([]mcpclient.Tool, error) {
	if len(tools) > 128 {
		return nil, ErrUnavailable
	}
	items := make([]mcpclient.Tool, len(tools))
	copy(items, tools)
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	for i, t := range items {
		if t.Name == "" || (i > 0 && t.Name == items[i-1].Name) || strings.ContainsRune(t.Description, 0) || toolargs.Check(t.InputSchema) != nil {
			return nil, ErrUnavailable
		}
		items[i].InputSchema = canonical(t.InputSchema)
	}
	return items, nil
}

type Preview struct {
	Added     []string `json:"added"`
	Changed   []string `json:"changed"`
	Removed   []string `json:"removed"`
	Unchanged int      `json:"unchanged"`
	PreviewID string   `json:"preview_id"`
}

func previewID(principalWorkspace, userID, fingerprint string, revision int64, tools []mcpclient.Tool) string {
	raw, _ := json.Marshal([]any{principalWorkspace, userID, fingerprint, revision, tools})
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func PreviewSync(ctx context.Context, db *gorm.DB, workspaceID, userID, id string, revision int64) (Preview, error) {
	db = db.WithContext(ctx)
	tools, fingerprint, err := discover(ctx, db, workspaceID, userID, id, revision, true)
	if err != nil {
		return Preview{}, err
	}
	if manager, err := catalogAccess(db, workspaceID, userID); err != nil {
		return Preview{}, err
	} else if !manager {
		return Preview{}, ErrDenied
	}
	previous, err := currentByName(db, id)
	if err != nil {
		return Preview{}, err
	}
	if _, err := get(db, workspaceID, id, revision, false); err != nil {
		return Preview{}, err
	}
	p := Preview{Added: []string{}, Changed: []string{}, Removed: []string{}, PreviewID: previewID(credentialWorkspace(db, workspaceID), userID, fingerprint, revision, tools)}
	for _, t := range tools {
		old, exists := previous[t.Name]
		delete(previous, t.Name)
		switch {
		case !exists:
			p.Added = append(p.Added, t.Name)
		case !old.matches(t):
			p.Changed = append(p.Changed, t.Name)
		default:
			p.Unchanged++
		}
	}
	for name := range previous {
		p.Removed = append(p.Removed, name)
	}
	sort.Strings(p.Removed)
	return p, nil
}

func currentByName(db *gorm.DB, id string) (map[string]toolRow, error) {
	var rows []toolRow
	if err := current(db, []string{id}).Scan(&rows).Error; err != nil {
		return nil, err
	}
	items := make(map[string]toolRow, len(rows))
	for _, row := range rows {
		items[row.Name] = row
	}
	return items, nil
}

func (r toolRow) matches(t mcpclient.Tool) bool {
	return r.Name == t.Name && r.Description == t.Description && bytes.Equal(canonical(json.RawMessage(r.InputSchema)), t.InputSchema)
}
