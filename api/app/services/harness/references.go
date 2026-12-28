package harness

import (
	"errors"
	"slices"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/skills"
	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
	"gorm.io/gorm"
)

// Pin floating references once per run. Namespacing every nested team by its
// alias prevents references from adding edges back into the caller's team.
type applicationRef struct{ AppID, VersionID string }

func (a *agentState) pin(tx *gorm.DB, scope model.Scope, origin string) error {
	workflowVersions := map[string]string{}
	if err := a.pinTeamWorkflows(tx, scope, &a.Config, workflowVersions); err != nil {
		return err
	}
	a.SkillNames = map[string]string{}
	a.References = make(map[string]applicationRef)
	floating := make(map[string]string)
	var expand func(int, []string) error
	expand = func(index int, ancestors []string) error {
		r := a.Config.Roles[index]
		if r.AppID == "" {
			return nil
		}
		// Only a reference from the immutable team config can reach here.
		// Resolving it does not grant the key direct access to another app.
		if slices.Contains(ancestors, r.AppID) || len(ancestors) > a.Config.Limits.MaxDepth || len(a.References) >= 16 {
			return cfg.ErrInvalid
		}
		if pinned := floating[r.AppID]; r.FollowLatest && pinned != "" {
			r.FollowLatest = false
			r.VersionID = pinned
		}
		c, version, err := cfg.Resolve(tx, scope, r)
		if err != nil {
			return err
		}
		if r.FollowLatest {
			floating[r.AppID] = version
		}
		if len(c.Roles)+len(a.Config.Roles) > 128 {
			return cfg.ErrInvalid
		}
		a.References[r.ID] = applicationRef{AppID: r.AppID, VersionID: version}
		// An external team's own grants never expand what the caller shared.
		c.Workflows.Manual = nil
		c.RootRole.ReceiveFiles, c.RootRole.ReceiveDocuments, c.RootRole.AllowFileHistory = r.ReceiveFiles, r.ReceiveDocuments, r.AllowFileHistory
		c.RootRole.ReceiveImages, c.RootRole.AllowImageHistory = r.ReceiveImages, r.AllowImageHistory
		if err := r.ValidateVision(tx, scope.WorkspaceID, c.RootRole.ProviderID, c.RootRole.ModelID); err != nil {
			return err
		}
		for _, b := range c.WorkflowBindings() {
			b.ForwardImages = false
			b.ForwardFiles, b.ForwardDocuments = nil, false
		}
		for i := range c.Roles {
			c.Roles[i].ReceiveImages = false
			c.Roles[i].ReceiveFiles, c.Roles[i].ReceiveDocuments, c.Roles[i].AllowFileHistory = nil, false, false
			c.Roles[i].AllowImageHistory = false
		}
		if err := a.pinTeamWorkflows(tx, scope, &c, workflowVersions); err != nil {
			return err
		}
		// Bindings are unique within one team. Namespace their public IDs
		// before merging, leaving tool grants and input mappings unchanged.
		for _, b := range c.WorkflowBindings() {
			b.PublicID = new(r.OutputID() + "." + b.OutputID())
		}
		root := c.RootRole
		root.Workflows.Pre = append(c.Workflows.Pre, root.Workflows.Pre...)
		root.Workflows.Post = append(root.Workflows.Post, c.Workflows.Post...)
		root.ID, root.PublicID, root.Name, root.Required = r.ID, r.PublicID, r.Name, r.Required
		// An alias may shorten a published role's limit but never relax it.
		if r.TimeoutSeconds > 0 && (root.TimeoutSeconds == 0 || r.TimeoutSeconds < root.TimeoutSeconds) {
			root.TimeoutSeconds = r.TimeoutSeconds
		}
		a.Config.Roles[index] = root
		alias := func(id string) string {
			if id == "root" {
				return r.ID
			}
			return r.ID + "." + id
		}
		for _, e := range c.Delegations {
			e.From, e.To = alias(e.From), alias(e.To)
			a.Config.Delegations = append(a.Config.Delegations, e)
		}
		for _, child := range c.Roles {
			// Namespace public IDs independently, before expanding the graph ID.
			child.PublicID = new(r.OutputID() + "." + child.OutputID())
			child.ID = alias(child.ID)
			a.Config.Roles = append(a.Config.Roles, child)
			if err := expand(len(a.Config.Roles)-1, append(ancestors, r.AppID)); err != nil {
				return err
			}
		}
		return nil
	}
	for i := range a.Config.Roles {
		if err := expand(i, []string{scope.AppID}); err != nil {
			return err
		}
	}
	// Compute this once after expanding all referenced teams. Even a
	// workflow-free sequence needs a cursor to collect its child results.
	schema, private := delegationSchema(a.Config.Delegations)
	a.Schema = schema
	if private {
		if a.Flows == nil {
			a.Flows = &workflowPlan{}
		}
		a.Flows.Private = true
	}
	// Freeze tool references on this run copy only, including expanded roles.
	versions := make(map[string]string)
	for i := -1; i < len(a.Config.Roles); i++ {
		role := &a.Config.RootRole
		if i >= 0 {
			role = &a.Config.Roles[i]
		}
		if origin == model.OriginAPI && role.AllowSkillDrafts {
			return ErrAPISkillDrafts
		}
		if len(role.SkillBindings) > 0 {
			for j, b := range role.SkillBindings {
				if version := versions[b.SkillID]; b.FollowLatest && version != "" {
					role.SkillBindings[j].VersionID = version
					role.SkillBindings[j].FollowLatest = false
				}
			}
			items, err := skills.Inspect(tx, scope.WorkspaceID, scope.UserID, role.SkillBindings, false)
			if err != nil {
				return cfg.ErrInvalid
			}
			if err := role.CheckSkillTools(items); err != nil {
				return err
			}
			for j, item := range items {
				if origin == model.OriginAPI {
					for path := range item.Files {
						if strings.HasPrefix(path, "scripts/") {
							return ErrAPISkillScript
						}
					}
				}
				if role.SkillBindings[j].FollowLatest {
					versions[item.Binding.SkillID] = item.Binding.VersionID
				}
				role.SkillBindings[j] = item.Binding
				a.SkillNames[item.Binding.VersionID] = item.Name
			}
		}
		catalog, err := role.ResolveMCPTools(tx, scope)
		if err != nil {
			return err
		}
		for j, t := range catalog {
			if origin == model.OriginAPI && t.AuthMode != "service" {
				return ErrAPIPersonalMCP
			}
			role.MCPBindings[j] = t.Binding
		}
	}
	return nil
}

// Recheck that every pinned target is still available. A later release may
// change the current version but must never switch the active run's snapshot.
func (a *agentState) checkReferences(tx *gorm.DB, scope model.Scope) error {
	if a.Flows != nil {
		err := wf.CheckVersions(tx, scope.WorkspaceID, a.Flows.Specs)
		if errors.Is(err, wf.ErrConfiguration) {
			return ErrDenied
		}
		if err != nil {
			return err
		}
	}
	for _, ref := range a.References {
		var n int64
		err := tx.Table("core_app_versions AS v").
			Joins("JOIN core_apps AS a ON a.id=v.app_id AND a.workspace_id=v.workspace_id AND a.mode=v.mode").
			Joins("JOIN core_app_releases AS rel ON rel.app_id=a.id AND rel.workspace_id=a.workspace_id AND rel.mode=v.mode AND rel.enabled=?", true).
			Where("v.id=? AND v.workspace_id=? AND v.app_id=? AND v.mode=?", ref.VersionID, scope.WorkspaceID, ref.AppID, "harness").Count(&n).Error
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrDenied
		}
	}
	return nil
}

type temporary struct {
	Name   string `json:"name"`
	Prompt string `json:"prompt"`
	Task   string `json:"task"`
}
