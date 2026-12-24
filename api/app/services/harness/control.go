package harness

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Command struct {
	CommandID        string `json:"command_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Action           string `json:"action"`
}

// NodeID identifies the configured node. Position distinguishes executions
// of the same node. RoleName and IsMainRole describe the owning role.
type StepSource struct {
	Position   int    `json:"position"`
	Kind       string `json:"kind"`
	NodeID     string `json:"node_id"`
	RoleName   string `json:"role_name"`
	IsMainRole bool   `json:"is_main_role"`
}

// StepContent is the complete allowlist for an API step. In particular,
// assignment, raw input, tool receipts and approval fields stay private.
type StepContent struct {
	StepSource
	Status       string `json:"status"`
	IsRoleResult bool   `json:"is_role_result"`
	Text         string `json:"text,omitempty"`
	Thinking     string `json:"thinking,omitempty"`
}

type StepView struct {
	StepContent
	NodeRoleID string        `json:"node_role_id,omitempty"`
	Workflow   *WorkflowView `json:"workflow,omitempty"`
	*ToolView
	SkillName    string   `json:"skill_name,omitempty"`
	DraftID      string   `json:"draft_id,omitempty"`
	LoadedSkills []string `json:"loaded_skills,omitempty"`
	TaskID       string   `json:"task_id"`
	ParentID     string   `json:"parent_id"`
	Assignment   string   `json:"assignment,omitempty"`
}
type RunView struct {
	Attachments    []attachments.View `json:"attachments,omitempty"`
	IncludeSteps   *bool              `json:"include_steps,omitempty"`
	Stream         bool               `json:"stream"`
	Async          bool               `json:"async,omitempty"`
	previewStep    string
	PreviewsHidden bool       `json:"previews_hidden,omitempty"`
	WorkflowReason string     `json:"workflow_reason,omitempty"`
	Origin         string     `json:"origin"`
	RunID          string     `json:"run_id"`
	ConversationID string     `json:"conversation_id"`
	VersionID      string     `json:"version_id"`
	Status         string     `json:"status"`
	Revision       int64      `json:"revision"`
	LastSeq        int64      `json:"last_seq"`
	Query          string     `json:"query"`
	Answer         string     `json:"answer"`
	ErrorCode      string     `json:"error_code"`
	Steps          []StepView `json:"steps"`
}

func agentRun(tx *gorm.DB, scope model.Scope, id, strength string) (model.Run, error) {
	if !validID(id) || !validID(scope.WorkspaceID) || !validID(scope.AppID) || !validID(scope.UserID) {
		return model.Run{}, ErrDenied
	}
	var r model.Run
	err := tx.Clauses(clause.Locking{Strength: strength}).Where("id=? AND workspace_id=? AND app_id=? AND user_id=? AND origin IN ?", id, scope.WorkspaceID, scope.AppID, scope.UserID, []string{model.OriginDebug, model.OriginPlaza}).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Run{}, ErrDenied
	}
	if err != nil {
		return model.Run{}, err
	}
	return r, authorizeRun(tx, r)
}

// Only explicit public fields are projected. Never serialize internal task
// queries (which may contain conversation history), prompts or raw receipts.
func (s *Service) Snapshot(ctx context.Context, scope model.Scope, id string) (RunView, error) {
	var v RunView
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, err := agentRun(tx, scope, id, "SHARE")
		if err != nil {
			return err
		}
		return v.load(tx, r)
	})
	if err != nil {
		return RunView{}, err
	}
	return v, nil
}

// load runs after the reader has authorized and locked the original run.
// No current draft, release or request flag can change its output policy.
func (v *RunView) load(tx *gorm.DB, r model.Run) error {
	session, state, err := loadState(tx, r.ID)
	if err != nil && !(r.Status == Failed && errors.Is(err, ErrCheckpoint)) {
		return err
	}
	*v = RunView{Origin: r.Origin, Steps: []StepView{}, RunID: r.ID, Status: r.Status, Revision: r.Revision, LastSeq: r.Revision, VersionID: session.VersionID, ErrorCode: r.ErrorCode}
	api := r.Origin == model.OriginAPI
	if !api {
		v.Query = session.Query
	}
	if r.Status == Succeeded {
		v.Answer = session.Answer
	}
	if session.ConversationID != nil {
		v.ConversationID = *session.ConversationID
	}
	if state == nil {
		return nil
	}
	if r.Origin != model.OriginDebug {
		v.IncludeSteps, v.Stream, v.Async = state.Config.IncludeSteps, state.Config.Stream, state.Config.Async
	}
	if !api && (len(state.CurrentImages) > 0 || len(state.CurrentDocuments) > 0) {
		v.Attachments, err = attachments.ForRun(tx, agentImages(r, &session))
		if err != nil {
			return err
		}
	}
	v.PreviewsHidden = state.privateTurns()
	if !api && state.Flows != nil && r.ErrorCode == "workflow_rejected" {
		v.WorkflowReason = state.Flows.Reason
	}
	// An unconfigured release uses the original plaza view and API answer.
	details := !api
	if v.IncludeSteps != nil {
		details = *v.IncludeSteps && (v.Stream || (!v.InFlight() && r.Status != Paused && r.Status != WaitingApproval))
		if !*v.IncludeSteps && v.Stream {
			v.previewStep = state.answerPreviewStep()
		}
	}
	q := tx.Where("run_id=?", r.ID).Order("position")
	if !details {
		// The plaza still needs actionable approvals, never completed steps.
		if api || (r.Status != WaitingApproval && r.Status != Paused) {
			return nil
		}
		q = q.Where("status=?", WaitingApproval)
	}
	var steps []model.Step
	if err := q.Find(&steps).Error; err != nil {
		return err
	}
	var tools map[string]*ToolView
	var workflows map[string]*WorkflowView
	if !api {
		tools, err = stepTools(tx, r, steps)
		if err != nil {
			return err
		}
		workflows, err = state.workflowViews(tx, r, steps)
		if err != nil {
			return err
		}
	}
	// A successful turn can just request tools, and a tolerated failure also
	// marks its task done. Only a committed delivery identifies the result.
	var deliveries []string
	if details && !v.PreviewsHidden && v.IncludeSteps != nil {
		if err := tx.Model(&model.Event{}).Where("run_id = ? AND type IN ?", r.ID, []string{"task.completed", "run.succeeded"}).
			Pluck("step_id", &deliveries).Error; err != nil {
			return err
		}
	}
	temporaryRoles := make(map[string]string)
	for _, step := range steps {
		var input stepInput
		if json.Unmarshal([]byte(step.Input), &input) != nil {
			return ErrCheckpoint
		}
		task := state.Tasks[input.Task]
		if task == nil {
			return ErrCheckpoint
		}
		role, ok := state.role(task.RoleID)
		if !ok {
			return ErrCheckpoint
		}
		source := StepSource{Position: step.Position, Kind: step.Kind, NodeID: role.OutputID(), RoleName: role.Name, IsMainRole: role.ID == "root"}
		if step.Kind == workflowStep {
			source.NodeID, err = state.workflowNodeID(task, role, input.Workflow)
			if err != nil {
				return err
			}
		}
		// A temporary role's internal ID embeds the private task ID. Steps are
		// append-only and ordered by position, so the public alias survives replay.
		if details && v.IncludeSteps != nil && strings.HasPrefix(role.ID, "temp:") {
			if temporaryRoles[role.ID] == "" {
				temporaryRoles[role.ID] = "temp:" + strconv.Itoa(step.Position)
			}
			source.NodeID = temporaryRoles[role.ID]
		}
		content := StepContent{StepSource: source, Status: step.Status}
		if details && !v.PreviewsHidden && step.Kind == turnStep {
			content.Text, content.Thinking = step.PublicText, step.PublicThinking
			content.IsRoleResult = step.Status == Succeeded && content.Text != "" && slices.Contains(deliveries, step.ID)
		}
		row := StepView{StepContent: content, ToolView: tools[step.ID]}
		if r.Origin == model.OriginDebug && source.NodeID != role.ID {
			row.NodeRoleID = role.ID
		}
		if !api {
			row.TaskID, row.ParentID = input.Task, task.Parent
			if details {
				row.Workflow, row.SkillName, row.DraftID, row.LoadedSkills = workflows[step.ID], input.SkillName, input.DraftID, input.LoadedSkills
				if !v.PreviewsHidden {
					row.Assignment = step.Assignment
				}
			}
		}
		v.Steps = append(v.Steps, row)
	}
	return nil
}

func (s *Service) Control(ctx context.Context, scope model.Scope, id string, c Command) (RunView, error) {
	if !validKey(c.CommandID) || c.ExpectedRevision < 1 {
		return RunView{}, ErrInvalid
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, err := agentRun(tx, scope, id, "UPDATE")
		if err != nil {
			return err
		}
		var prior model.Command
		err = tx.Where("run_id=? AND command_id=?", id, c.CommandID).Take(&prior).Error
		if err == nil {
			if prior.ExpectedRevision != c.ExpectedRevision || prior.Action != c.Action {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if r.Revision != c.ExpectedRevision {
			return ErrConflict
		}
		var next string
		switch c.Action {
		case "pause":
			if r.Status != Running && r.Status != Queued && r.Status != WaitingApproval {
				return ErrConflict
			}
			next = Paused
		case "resume":
			if r.Status != Paused {
				return ErrConflict
			}
			next = Queued
		case "cancel":
			if r.Status != Running && r.Status != Queued && r.Status != WaitingApproval && r.Status != Paused {
				return ErrConflict
			}
			next = Canceled
		default:
			return ErrInvalid
		}
		var step model.Step
		if err = tx.Where("run_id=? AND status IN ?", id, []string{Running, Queued, WaitingApproval}).Order("position").Take(&step).Error; err != nil {
			return err
		}
		if next == Queued {
			next, err = activeStatus(tx, id)
			if err != nil {
				return err
			}
		} else {
			uncertain, err := interruptSteps(tx, id, next)
			if err != nil {
				return err
			}
			if uncertain {
				next = NeedsReconciliation
				r.ErrorCode = "write_unconfirmed"
			}
		}
		if err = tx.Create(&model.Command{RunID: id, CommandID: c.CommandID, ExpectedRevision: c.ExpectedRevision, Action: c.Action}).Error; err != nil {
			return err
		}
		return advance(tx, &r, step.ID, next, "run."+c.Action)
	})
	if err != nil {
		return RunView{}, err
	}
	return s.Snapshot(ctx, scope, id)
}

// FindSubmission resolves the caller's own request key after a lost POST response.
func (s *Service) FindSubmission(ctx context.Context, scope model.Scope, key string) (RunView, error) {
	if !validKey(key) || !validID(scope.WorkspaceID) || !validID(scope.AppID) || !validID(scope.UserID) {
		return RunView{}, ErrDenied
	}
	var row model.Run
	err := s.db.WithContext(ctx).Select("id").Where("workspace_id=? AND app_id=? AND user_id=? AND request_id=?", scope.WorkspaceID, scope.AppID, scope.UserID, key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return RunView{}, ErrDenied
	}
	if err != nil {
		return RunView{}, err
	}
	return s.Snapshot(ctx, scope, row.ID)
}
