package skills

import (
	"encoding/json"

	"gorm.io/gorm"
)

type Reference struct {
	AppID     string `json:"app_id"`
	Name      string `json:"name"`
	Mode      string `json:"mode"`
	Draft     bool   `json:"draft"`
	Published bool   `json:"published"`
	Owned     bool   `json:"owned"`
}

type Usage struct {
	Items     []Reference `json:"items"`
	Truncated bool        `json:"truncated"`
}

// Restrict visibility at the database boundary. Even an administrator cannot
// inspect another author's draft. Released apps use the same source as the
// plaza (the live Harness version or the workflow's inline release).
const usageQuery = `
SELECT id, name, mode, COALESCE(user_id=?,false), published,
       CASE WHEN length(doc)<=1048576 THEN doc ELSE '' END
FROM (
  SELECT a.id,a.name,a.mode,a.user_id,0 AS published,d.config AS doc
  FROM core_apps a JOIN harness_drafts d ON d.app_id=a.id AND d.workspace_id=a.workspace_id
  WHERE a.workspace_id=? AND a.user_id=? AND a.mode='harness'
  UNION ALL
  SELECT a.id,a.name,a.mode,a.user_id,0,CAST(w.graph AS TEXT)
  FROM core_apps a JOIN core_app_workflows w ON w.app_id=a.id AND w.workspace_id=a.workspace_id
  WHERE a.workspace_id=? AND a.user_id=? AND a.mode='workflow'
  UNION ALL
  SELECT a.id,a.name,a.mode,a.user_id,1,
         CASE WHEN a.mode='harness' THEN v.snapshot ELSE CAST(r.override_configs AS TEXT) END
  FROM core_apps a JOIN core_app_releases r ON r.app_id=a.id AND r.workspace_id=a.workspace_id AND r.mode=a.mode
  LEFT JOIN core_app_versions v ON v.id=r.version_id AND v.app_id=a.id AND v.workspace_id=a.workspace_id AND v.mode=a.mode
  WHERE a.workspace_id=? AND r.enabled=true AND a.mode IN ('harness','workflow')
) AS candidates
WHERE doc LIKE ? AND doc LIKE ?
ORDER BY id DESC, published DESC LIMIT 201`

// References returns direct bindings only. The SQL prefilter reduces transfer,
// but only a structural match on a local role or LLM node counts as usage.
func References(db *gorm.DB, workspaceID, userID, id string) (Usage, error) {
	db = private(db)
	manager, err := access(db, workspaceID, userID)
	if err != nil {
		return Usage{}, err
	}
	if !validID(id) {
		return Usage{}, ErrInvalid
	}
	var n int64
	if err := MemberLibrary(db, workspaceID, userID).visible(db, manager).Where("id=? AND scope IN ?", id, []string{Workspace, Builtin}).Count(&n).Error; err != nil {
		return Usage{}, err
	}
	if n != 1 {
		return Usage{}, ErrDenied
	}
	rows, err := db.Raw(usageQuery, userID, workspaceID, userID, workspaceID, userID, workspaceID, "%skill_bindings%", "%\""+id+"\"%").Rows()
	if err != nil {
		return Usage{}, err
	}
	defer rows.Close()
	out := Usage{Items: []Reference{}}
	remaining := 8 << 20
	for scanned := 0; rows.Next(); scanned++ {
		if scanned >= 200 {
			out.Truncated = true
			break
		}
		var item Reference
		var raw []byte
		if err := rows.Scan(&item.AppID, &item.Name, &item.Mode, &item.Owned, &item.Published, &raw); err != nil {
			return Usage{}, err
		}
		remaining -= len(raw)
		if remaining < 0 {
			out.Truncated = true
			break
		}
		match, err := containsBinding(raw, id, item)
		if err != nil {
			out.Truncated = true
			continue
		}
		if !match {
			continue
		}
		item.Draft = !item.Published
		if n := len(out.Items); n > 0 && out.Items[n-1].AppID == item.AppID {
			last := &out.Items[n-1]
			last.Draft = last.Draft || item.Draft
			last.Published = last.Published || item.Published
		} else {
			out.Items = append(out.Items, item)
		}
	}
	return out, rows.Err()
}

func containsBinding(raw []byte, id string, item Reference) (bool, error) {
	type target struct {
		Slug     string    `json:"slug"`
		AppID    string    `json:"app_id"`
		Bindings []Binding `json:"skill_bindings"`
	}
	var payload struct {
		Root     target   `json:"root_role"`
		Roles    []target `json:"roles"`
		Nodes    []target `json:"nodes"`
		Workflow struct {
			Graph struct {
				Nodes []target `json:"nodes"`
			} `json:"graph"`
		} `json:"workflow"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return false, err
	}
	targets := payload.Nodes
	if item.Mode == "harness" {
		targets = append(payload.Roles, payload.Root)
	} else if item.Published {
		targets = payload.Workflow.Graph.Nodes
	}
	for _, t := range targets {
		if item.Mode == "workflow" && t.Slug != "llm" || item.Mode == "harness" && t.AppID != "" {
			continue
		}
		for _, b := range t.Bindings {
			if b.SkillID == id {
				return true, nil
			}
		}
	}
	return false, nil
}
