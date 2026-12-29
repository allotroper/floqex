package harnessconfig

import (
	"errors"

	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/attachments"
	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
	"gorm.io/gorm"
)

// WorkflowItem includes an old version only when the editor needs it to
// display a pinned draft. Neither graph snapshots nor default values escape.
type WorkflowItem struct {
	wf.Spec
	Current bool `json:"current"`
}

func WorkflowCatalog(db *gorm.DB, s harness.Scope) ([]WorkflowItem, error) {
	db = private(db)
	draft, err := Get(db, s)
	if err != nil {
		return nil, err
	}
	current, err := wf.Catalog(db, s.WorkspaceID)
	if err != nil {
		return nil, err
	}
	items := make([]WorkflowItem, 0, len(current))
	seen := map[[2]string]bool{}
	for _, spec := range current {
		items = append(items, WorkflowItem{Spec: spec, Current: true})
		seen[[2]string{spec.AppID, spec.VersionID}] = true
	}
	add := func(appID, versionID string) error {
		if seen[[2]string{appID, versionID}] {
			return nil
		}
		seen[[2]string{appID, versionID}] = true
		spec, err := wf.Inspect(db, s.WorkspaceID, appID, versionID)
		if errors.Is(err, wf.ErrConfiguration) {
			return nil
		}
		if err != nil {
			return err
		}
		items = append(items, WorkflowItem{Spec: spec})
		return nil
	}
	for _, b := range draft.WorkflowBindings() {
		if b.FollowLatest || b.VersionID == "" {
			continue
		}
		if err := add(b.AppID, b.VersionID); err != nil {
			return nil, err
		}
	}
	return items, nil
}

type ManualWorkflow struct {
	FileLimits       *attachments.FileLimits `json:"file_limits,omitempty"`
	AcceptsFiles     bool                    `json:"accepts_files,omitempty"`
	AcceptsDocuments bool                    `json:"accepts_documents,omitempty"`
	AcceptsImages    bool                    `json:"accepts_images,omitempty"`
	BindingID        string                  `json:"binding_id"`
	Name             string                  `json:"name"`
	Description      string                  `json:"description"`
	Mode             string                  `json:"mode"`
	AllowSwitch      bool                    `json:"allow_switch"`
	Inputs           []wf.Field              `json:"inputs"`
}

// ManualWorkflows projects only the public fields of explicitly opened
// bindings. Owners see the same immutable release as other Plaza callers.
func ManualWorkflows(db *gorm.DB, s harness.Scope) ([]ManualWorkflow, error) {
	db = private(db)
	c, _, err := Published(db, s)
	if err != nil {
		return nil, err
	}
	items := []ManualWorkflow{}
	if len(c.Workflows.Manual) == 0 {
		return items, nil
	}
	v := workflowValidator{db: db, workspace: s.WorkspaceID, phase: workflowRun, specs: make(map[[2]string]wf.Spec), ids: make(map[string]bool)}
	prior := make(map[string]wf.Spec)
	imagesEnabled := attachments.Enabled(db, s.WorkspaceID)
	var limits *attachments.FileLimits
	if imagesEnabled {
		limits = attachments.LimitsForFiles(db)
	}
	preImages, preFiles := false, false
	for _, list := range [][]WorkflowBinding{c.Workflows.Pre, c.RootRole.Workflows.Pre} {
		for _, b := range list {
			preImages = preImages || b.ForwardImages
			preFiles = preFiles || b.ForwardsFiles()
		}
		if err := v.list(list, "pre", prior); err != nil {
			return nil, err
		}
	}
	for _, b := range c.Workflows.Manual {
		spec, err := v.resolve(&b)
		if errors.Is(err, ErrInvalid) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := validateWorkflowBinding(b, "manual", spec, prior); err != nil {
			continue
		}
		if b.Description == "" {
			b.Description = spec.Description
		}
		acceptsFiles := limits != nil && (b.ForwardsFiles() || preFiles || !b.AllowSwitch && b.Mode != "direct" && c.AcceptsFiles())
		acceptsImages := imagesEnabled && (b.ForwardImages || preImages || !b.AllowSwitch && b.Mode != "direct" && c.AcceptsImages())
		var fileLimits *attachments.FileLimits
		if acceptsFiles || acceptsImages {
			fileLimits = limits
		}
		items = append(items, ManualWorkflow{
			FileLimits:       fileLimits,
			AcceptsFiles:     acceptsFiles,
			AcceptsDocuments: acceptsFiles,
			AcceptsImages:    acceptsImages,
			BindingID:        b.ID, Name: b.Name, Description: b.Description, Mode: b.Mode,
			AllowSwitch: b.AllowSwitch, Inputs: WorkflowArguments(b, spec),
		})
	}
	return items, nil
}
