package harness

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/attachments"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// A running operation with this marker has crossed the dispatch boundary.
// Its final receipt atomically replaces the marker in finish(). Losing a
// lease or interrupting a write in between must never issue it again.
const workflowDispatched = `{"workflow_dispatch":true}`

type workflowAttachments struct {
	run               attachments.Run
	images, nonImages bool
}

func (s *Service) authorizeWorkflow(ctx context.Context, l *lease, b cfg.WorkflowBinding, dispatch bool, pinned map[string]string, files workflowAttachments) (model.Scope, error) {
	var member model.Scope
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var r model.Run
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", l.run.ID).Take(&r).Error; err != nil {
			return err
		}
		var count int64
		if err := l.owned(tx).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 || r.Status != Running || r.Scope != l.run.Scope || r.Origin != l.run.Origin {
			return ErrLeaseLost
		}
		var err error
		member, err = authorizeMember(tx, r)
		if err != nil {
			return err
		}
		spec, err := wf.Inspect(tx, r.WorkspaceID, b.AppID, b.VersionID)
		if err != nil {
			return ErrDenied
		}
		if b.ForwardImages && (!spec.AcceptsImages || wf.CheckVision(tx, r.WorkspaceID, b.AppID, b.VersionID) != nil) {
			return ErrDenied
		}
		if b.ForwardsFiles() && !spec.AcceptsFiles {
			return ErrDenied
		}
		if spec.Writes != (l.step.Effect == ExternalWrite) || spec.VersionID != b.VersionID {
			return ErrCheckpoint
		}
		// A cached result skips Execute, so repeat the live skill permission
		// check here. Do not let a revoked skill leak through reuse.
		if !dispatch {
			versions := maps.Clone(pinned)
			if err := wf.PinSkills(tx, r.WorkspaceID, b.AppID, b.VersionID, member.UserID, versions); err != nil || !maps.Equal(versions, pinned) {
				return ErrDenied
			}
		}
		if dispatch && files.images {
			if err := attachments.Grant(tx, files.run, "workflow:"+l.step.ID); err != nil {
				return errImageRead
			}
		}
		if dispatch && files.nonImages {
			if err := attachments.GrantFiles(tx, files.run, "workflow:"+l.step.ID); err != nil {
				return errFileRead
			}
		}
		if dispatch && spec.Writes {
			return one(tx.Model(&model.Operation{}).Where("id=? AND step_id=? AND status=? AND (receipt='' OR receipt IS NULL)", l.operation.ID, l.step.ID, Running).Update("receipt", workflowDispatched))
		}
		return nil
	})
	return member, err
}

func (s *Service) executeWorkflow(ctx context.Context, l *lease) (string, json.RawMessage, error) {
	db := s.db.WithContext(ctx)
	session, a, err := loadState(db, l.run.ID)
	if err != nil {
		return Failed, nil, err
	}
	if err = a.checkReferences(db, l.run.Scope); err != nil {
		return Failed, nil, err
	}
	var in stepInput
	if decode([]byte(l.step.Input), &in) != nil {
		return Failed, nil, ErrCheckpoint
	}
	b, args, err := a.workflowBinding(in)
	if err != nil {
		return Failed, nil, err
	}
	t := a.Tasks[in.Task]
	spec, ok := a.Flows.Specs[b.VersionID]
	if !ok || spec.AppID != b.AppID {
		return Failed, nil, ErrCheckpoint
	}
	text, values, err := t.Flow.mapped(b, args, spec)
	if err != nil {
		return Failed, nil, err
	}
	r := l.run
	conversation := r.ID
	if session.ConversationID != nil {
		conversation = *session.ConversationID
	}
	req := wf.Request{WorkspaceID: r.WorkspaceID, AppID: b.AppID, VersionID: b.VersionID, UserID: r.UserID,
		ConversationID: conversation, Text: text, Inputs: values, SkillVersions: a.Flows.SkillVersions,
		MemoryScope: strings.Join([]string{"harness", r.Origin, r.WorkspaceID, r.UserID, r.AppID}, ":")}
	// A cached receipt is reachable only inside this exact task. Include the
	// effective input, user, source, conversation and pinned dependencies.
	files := workflowAttachments{
		images:    b.ForwardImages && len(a.CurrentImages) > 0,
		nonImages: b.ForwardsFiles() && len(a.currentFileIDs()) > 0,
	}
	if files.images && !spec.AcceptsImages || files.nonImages && !(spec.AcceptsFiles || spec.AcceptsDocuments) {
		return Failed, nil, ErrDenied
	}
	if files.images || files.nonImages {
		// A bound workflow receives current files only. Its operation ID
		// must not replace the original entry run in the access check.
		files.run = agentImages(r, &session)
		files.run.RoleID = t.RoleID
		files.run.VersionID = b.VersionID
		task := "workflow:" + l.step.ID
		if files.images {
			req.ImageIDs = a.CurrentImages
			req.ImageAccess = attachments.NewImageAccess(db, files.run, task)
		}
		if files.nonImages {
			// Preserve the request digest of a resumable v5 workflow. Its
			// legacy reference IDs now feed the same explicit file tools.
			if len(a.CurrentFiles) > 0 {
				req.FileIDs = a.CurrentFiles
			} else {
				req.DocumentIDs = a.CurrentDocuments
			}
			req.LoadFiles = wf.FileLoader(db, files.run, task)
		}
	}
	key, err := json.Marshal(req)
	if err != nil {
		return Failed, nil, errWorkflowInput
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(key))
	previous, found := t.Flow.Results[b.ReuseFrom]
	reuse := in.Workflow.Phase == "manual" && b.ReuseFrom != "" && found && previous.Digest == digest
	member, err := s.authorizeWorkflow(ctx, l, b, !reuse, a.Flows.SkillVersions, files)
	if err != nil {
		if errors.Is(err, ErrLeaseLost) {
			return "", nil, err
		}
		if errors.Is(err, ErrDenied) || errors.Is(err, ErrCheckpoint) || errors.Is(err, errImageRead) || errors.Is(err, errFileRead) {
			return Failed, nil, err
		}
		return "", nil, err
	}
	if reuse {
		previous.Reused = true
		raw, _ := json.Marshal(previous)
		return Succeeded, raw, nil
	}
	req.MemberID = member.UserID
	req.RunID = l.operation.ID
	result, err := wf.Execute(ctx, db, req)
	if err != nil {
		// Preparation failed before the graph started.
		if errors.Is(err, wf.ErrConfiguration) {
			return Failed, nil, ErrDenied
		}
		if spec.Writes {
			return NeedsReconciliation, nil, errWorkflow
		}
		return Failed, nil, errWorkflow
	}
	if b.Mode == "review" || b.Mode == "validate" {
		if _, ok := result.Fields[b.PassedField].(bool); !ok {
			return Failed, nil, errWorkflow
		}
	}
	result.Text = PublicText(result.Text, true)
	direct := in.Workflow.Phase == "manual" && a.Flows.Manual.Mode == "direct"
	if strings.ContainsRune(result.Text, 0) || (direct || b.Mode == "replace" || b.Mode == "append") && strings.TrimSpace(result.Text) == "" {
		return Failed, nil, errWorkflow
	}
	raw, err := json.Marshal(workflowReceipt{Digest: digest, Result: result})
	if err != nil || len(raw) > 512<<10 {
		return Failed, nil, errBudget
	}
	return Succeeded, raw, nil
}

type WorkflowView struct {
	Phase      string `json:"phase"`
	Name       string `json:"name"`
	VersionID  string `json:"version_id"`
	BindingID  string `json:"binding_id"`
	DurationMS *int64 `json:"duration_ms,omitempty"`
	Reused     bool   `json:"reused,omitempty"`
	Rejected   bool   `json:"rejected,omitempty"`
}

func (a *agentState) workflowViews(tx *gorm.DB, r model.Run, steps []model.Step) (map[string]*WorkflowView, error) {
	views := make(map[string]*WorkflowView)
	var ids []string
	for _, step := range steps {
		if step.Kind != workflowStep {
			continue
		}
		var in stepInput
		if decode([]byte(step.Input), &in) != nil || in.Workflow == nil || a.Flows == nil {
			return nil, ErrCheckpoint
		}
		ref := in.Workflow
		spec, ok := a.Flows.Specs[ref.VersionID]
		if !ok {
			return nil, ErrCheckpoint
		}
		if ref.Name == "" {
			ref.Name = spec.Name
		}
		views[step.ID] = &WorkflowView{Phase: ref.Phase, Name: ref.Name, BindingID: ref.BindingID, VersionID: ref.VersionID, Reused: a.Flows.Reused == step.ID, Rejected: a.Flows.Rejected == step.ID}
		ids = append(ids, step.ID)
	}
	if len(ids) == 0 {
		return views, nil
	}
	var records []model.Operation
	if err := tx.Select("step_id", "status", "created_at", "updated_at").Where("step_id IN (?)", tx.Model(&model.Step{}).Select("id").Where("run_id=? AND id IN ?", r.ID, ids)).Find(&records).Error; err != nil {
		return nil, err
	}
	for _, op := range records {
		end := op.UpdatedAt
		if op.Status == Running {
			end = time.Now()
		}
		ms := max(int64(0), end.Sub(op.CreatedAt).Milliseconds())
		views[op.StepID].DurationMS = &ms
	}
	return views, nil
}
